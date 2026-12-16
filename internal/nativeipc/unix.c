#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1
#else
#define _POSIX_C_SOURCE 200809L
#endif
#include "unix.h"
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/un.h>
#include <unistd.h>
#include <time.h>

typedef struct {
    struct sockaddr_un addr;
    struct stat file;
} endpoint;

struct zc_unix {
    zc_service *service;
    zc_ipc_server *server;
    endpoint endpoints[2];
    struct pollfd *fds;
    zc_ipc_client **clients;
    size_t listeners, count, capacity;
    bool api; // 私有連線固定放在 listeners 之後，交接存檔失敗時保留
};

static bool address(struct sockaddr_un *addr, const char *path) {
    if (!path || !*path || strlen(path)>=sizeof(addr->sun_path)) return false;
    *addr=(struct sockaddr_un){.sun_family=AF_UNIX};
    strcpy(addr->sun_path,path);
    return true;
}

static bool configure(int fd) {
    int flags=fcntl(fd,F_GETFL);
    if (flags<0 || fcntl(fd,F_SETFD,FD_CLOEXEC)<0 || fcntl(fd,F_SETFL,flags|O_NONBLOCK)<0) return false;
#ifdef SO_NOSIGPIPE
    int on=1;
    if (setsockopt(fd,SOL_SOCKET,SO_NOSIGPIPE,&on,sizeof(on))) return false;
#endif
    return true;
}

static int probe(const struct sockaddr_un *addr) {
    int fd=socket(AF_UNIX,SOCK_STREAM,0);
    if (fd<0) return errno;
    int err=0;
    if (!configure(fd) || connect(fd,(const struct sockaddr *)addr,sizeof(*addr))) err=errno;
    close(fd);
    return err;
}

bool zc_unix_serving(const char *path) {
    struct sockaddr_un addr;
    if (!address(&addr,path)) return false;
    int err=probe(&addr);
    return !err || err==EAGAIN || err==EINPROGRESS;
}

static bool current(const endpoint *ep) {
    struct stat st;
    if (lstat(ep->addr.sun_path,&st)) return false;
    return st.st_dev==ep->file.st_dev && st.st_ino==ep->file.st_ino;
}

static bool lost(const zc_unix *u) {
    for (size_t i=0; i<u->listeners; ++i)
        if (!current(&u->endpoints[i])) return true;
    return false;
}

static bool reserve(zc_unix *u) {
    if (u->capacity>u->count) return true;
    if (u->capacity>SIZE_MAX/2/sizeof(struct pollfd)) return false;
    size_t n=u->capacity ? u->capacity*2 : 8;
    struct pollfd *fds=realloc(u->fds,n*sizeof(*fds));
    if (!fds) return false;
    u->fds=fds;
    zc_ipc_client **clients=realloc(u->clients,n*sizeof(*clients));
    if (!clients) return false;
    u->clients=clients;
    u->capacity=n;
    return true;
}

static bool start(zc_unix *u, const char *path) {
    endpoint *ep=&u->endpoints[u->listeners];
    if (!address(&ep->addr,path)) return false;
    if (!lstat(path,&ep->file)) {
        // 只回收已停止服務、屬於自己的舊 socket，避免刪掉其他檔案或剛換上的端點。
        if (!S_ISSOCK(ep->file.st_mode) || ep->file.st_uid!=geteuid() ||
            probe(&ep->addr)!=ECONNREFUSED || !current(ep) || unlink(path)) return false;
    } else if (errno!=ENOENT) return false;
    int fd=socket(AF_UNIX,SOCK_STREAM,0);
    if (fd<0) return false;
    if (!configure(fd) || bind(fd,(struct sockaddr *)&ep->addr,sizeof(ep->addr)) || lstat(path,&ep->file)) {
        close(fd);
        return false;
    }
    u->fds[u->count++]=(struct pollfd){.fd=fd,.events=POLLIN};
    ++u->listeners;
    return chmod(path,0600)==0 && listen(fd,SOMAXCONN)==0;
}

zc_unix *zc_unix_open(zc_service *s, const char *path, const char *legacy) {
    if (!s) return NULL;
    zc_unix *u=calloc(1,sizeof(*u));
    if (!u) return NULL;
    u->service=s;
    u->server=zc_service_server(s);
    if (!reserve(u) || !start(u,path) || (legacy && *legacy && !start(u,legacy))) {
        zc_unix_close(u);
        return NULL;
    }
    return u;
}

static void drop(zc_unix *u, size_t i) {
    if (i==u->listeners) u->api=false;
    close(u->fds[i].fd);
    zc_ipc_disconnect(u->clients[i]);
    --u->count;
    u->fds[i]=u->fds[u->count];
    u->clients[i]=u->clients[u->count];
}

void zc_unix_close(zc_unix *u) {
    if (!u) return;
    for (size_t i=0; i<u->listeners; ++i) {
        endpoint *ep=&u->endpoints[i];
        if (current(ep)) unlink(ep->addr.sun_path);
        close(u->fds[i].fd);
    }
    while (u->count>u->listeners) drop(u,u->count-1);
    free(u->clients);
    free(u->fds);
    free(u);
}

static bool transient(void) {
    return errno==EINTR || errno==EAGAIN || errno==EWOULDBLOCK;
}

static bool transfer(struct pollfd *fd, zc_ipc_client *c) {
    zc_ipc_io io=zc_ipc_buffer(c);
    int flags=0;
#ifdef MSG_NOSIGNAL
    flags=MSG_NOSIGNAL;
#endif
    ssize_t n=io.writing ? send(fd->fd,io.data,io.size,flags) : recv(fd->fd,io.data,io.size,0);
    if (n<0) return transient();
    if (!zc_ipc_advance(c,(size_t)n)) return false;
    fd->events=zc_ipc_buffer(c).writing ? POLLOUT : POLLIN;
    return true;
}

bool zc_unix_attach_api(zc_unix *u, int fd, zc_api_status *status) {
    if (u->count!=u->listeners || !reserve(u) || !configure(fd)) return false;
    zc_ipc_client *c=zc_ipc_connect_api(u->server,status);
    if (!c) return false;
    struct pollfd p={.fd=fd,.events=POLLIN};
    // 第一個 health 就要反映監聽結果。只等啟動回覆，失敗仍能輸入。
    struct timespec start,now;
    if (clock_gettime(CLOCK_MONOTONIC,&start)) goto fail;
    while (!status->state || zc_ipc_buffer(c).writing) {
        if (clock_gettime(CLOCK_MONOTONIC,&now)) goto fail;
        int64_t ms=3000-(now.tv_sec-start.tv_sec)*1000-(now.tv_nsec-start.tv_nsec)/1000000;
        if (ms<=0) goto fail;
        int rc=poll(&p,1,(int)ms);
        if (rc<0 && errno==EINTR) continue;
        if (rc<=0 || !(p.revents&p.events) || !transfer(&p,c)) goto fail;
    }
    u->api=true;
    u->fds[u->count]=p;
    u->clients[u->count++]=c;
    return true;
fail:
    zc_ipc_disconnect(c);
    return false;
}

static bool poll_clients(zc_unix *u, int timeout_ms) {
    int rc=poll(u->fds,(nfds_t)u->count,timeout_ms);
    if (rc<=0) return !rc || errno==EINTR;
    // 每個就緒連線只推進一段，慢速寫入或只送半個訊框不會卡住其他輸入框。
    for (size_t i=u->count; i-->u->listeners;) {
        struct pollfd *fd=&u->fds[i];
        if (fd->revents && (!(fd->revents&fd->events) || !transfer(fd,u->clients[i]))) drop(u,i);
    }
    for (size_t i=0; i<u->listeners; ++i) {
        if (!u->fds[i].revents) continue;
        if (!(u->fds[i].revents&POLLIN) || !reserve(u)) return false;
        int fd=accept(u->fds[i].fd,NULL,NULL);
        if (fd<0) {
            if (transient() || errno==ECONNABORTED) continue;
            return false;
        }
        if (!configure(fd) || !(u->clients[u->count]=zc_ipc_connect(u->server))) {
            close(fd);
            continue;
        }
        u->fds[u->count++]=(struct pollfd){.fd=fd,.events=POLLIN};
    }
    return true;
}

bool zc_unix_handover(zc_unix *u, int64_t unix_seconds) {
    // 自動交接時先存檔，失敗保留原連線。成功後由宿主立即關閉端點，
    // 讓外殼收到 EOF 時不會連回即將退出的舊程序。
    return !zc_ipc_draining(u->server) && zc_ipc_quiet(u->server) && !lost(u) &&
           zc_service_flush(u->service,unix_seconds,true)==ZC_STORE_OK;
}

zc_unix_state zc_unix_step(zc_unix *u, int timeout_ms, int64_t unix_seconds, zc_store_status *saved) {
    zc_unix_state state=ZC_UNIX_RUNNING;
    if (!poll_clients(u,timeout_ms)) state=ZC_UNIX_ERROR;
    else if (lost(u)) state=ZC_UNIX_LOST;
    else if (zc_ipc_ready(u->server)) state=ZC_UNIX_DRAINED;
    if (state!=ZC_UNIX_RUNNING)
        while (u->count>u->listeners+u->api) drop(u,u->count-1);
    zc_store_status result=zc_service_flush(u->service,unix_seconds,state!=ZC_UNIX_RUNNING);
    if (saved) *saved=result;
    if (state==ZC_UNIX_DRAINED && result!=ZC_STORE_OK) {
        zc_ipc_resume(u->server);
        return ZC_UNIX_RUNNING;
    }
    return state;
}
