// POSIX 端的 0c-neural 用戶端。協定見 platforms/neural/qsel/worker.c。
#define _POSIX_C_SOURCE 200809L
#ifdef __APPLE__
#define _DARWIN_C_SOURCE
#endif
#include "transport.h"

#ifndef _WIN32
#include <string.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <math.h>
#include <poll.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

extern char **environ;
struct zc_process { pid_t pid; int fd; };

int64_t zc_monotonic_ns(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC,&t);
    return (int64_t)t.tv_sec*1000000000+t.tv_nsec;
}

void zc_process_close(zc_process *p) {
    close(p->fd);
    kill(p->pid,SIGKILL);
    while (waitpid(p->pid,NULL,0)<0 && errno==EINTR) {}
    free(p);
}

bool zc_executable_missing(const char *exe) {
    struct stat st;
    return stat(exe,&st)<0 && errno==ENOENT;
}

bool zc_process_dead(const zc_process *p) {
    struct pollfd fd={p->fd,POLLIN,0};
    return poll(&fd,1,0)>0 && (fd.revents&(POLLHUP|POLLERR|POLLNVAL));
}

static bool spawn_worker(zc_process *w, const zc_worker_config *c, bool *missing) {
    int pair[2];
#ifdef SOCK_CLOEXEC
    if (socketpair(AF_UNIX,SOCK_STREAM|SOCK_CLOEXEC,0,pair)) return false;
#else
    if (socketpair(AF_UNIX,SOCK_STREAM,0,pair)) return false;
#endif
    bool ok=false;
    for (int i=0; i<2; ++i) {
        if (pair[i]<=STDERR_FILENO) {
            int fd=fcntl(pair[i],F_DUPFD_CLOEXEC,3);
            if (fd<0) goto done;
            close(pair[i]);
            pair[i]=fd;
        }
        if (fcntl(pair[i],F_SETFD,FD_CLOEXEC)) goto done;
    }
    if (fcntl(pair[0],F_SETFL,O_NONBLOCK)) goto done;
#ifdef SO_NOSIGPIPE
    int on=1;
    if (setsockopt(pair[0],SOL_SOCKET,SO_NOSIGPIPE,&on,sizeof(on))) goto done;
#endif
    posix_spawn_file_actions_t actions;
    if (posix_spawn_file_actions_init(&actions)) goto done;
    char threads[]={(char)('0'+c->threads),0};
    char *args[]={(char *)c->exe,"--model",(char *)c->model,"--threads",threads,
                  "--prefix-rows",c->punctuation ? "0" : "160",NULL};
    if (!posix_spawn_file_actions_adddup2(&actions,pair[1],STDIN_FILENO) &&
        !posix_spawn_file_actions_adddup2(&actions,pair[1],STDOUT_FILENO) &&
        !posix_spawn_file_actions_addopen(&actions,STDERR_FILENO,"/dev/null",O_WRONLY,0)) {
        int rc=posix_spawn(&w->pid,c->exe,&actions,NULL,args,environ);
        *missing=rc==ENOENT;
        if (!rc) {
            w->fd=pair[0];
            ok=true;
        }
    }
    posix_spawn_file_actions_destroy(&actions);
done:
    close(pair[1]);
    if (!ok) close(pair[0]);
    return ok;
}

zc_process *zc_process_start(const zc_worker_config *cfg, bool *missing) {
    zc_process *p=malloc(sizeof(*p));
    if (p && spawn_worker(p,cfg,missing)) return p;
    free(p);
    return NULL;
}

int zc_process_io(zc_process *p, uint8_t *in, size_t need, size_t *received,
                  const uint8_t *out, size_t size, size_t *written, int ms) {
    ssize_t n=recv(p->fd,in+*received,need-*received,0);
    if (n>0) { *received+=(size_t)n; return 1; }
    if (!n) return -1;
    if (errno==EINTR) return 1;
    if (errno!=EAGAIN && errno!=EWOULDBLOCK) return -1;
    if (*written<size) {
        int flags=0;
#ifdef MSG_NOSIGNAL
        flags=MSG_NOSIGNAL;
#endif
        n=send(p->fd,out+*written,size-*written,flags);
        if (n>0) { *written+=(size_t)n; return 1; }
        if (n<0 && errno==EINTR) return 1;
        if (!n || (errno!=EAGAIN && errno!=EWOULDBLOCK)) return -1;
    }
    if (!ms) return 0;
    struct pollfd fd={p->fd,POLLIN | (*written<size ? POLLOUT : 0),0};
    int ready=poll(&fd,1,ms);
    return ready<0 && errno==EINTR ? 1 : ready;
}
#endif
