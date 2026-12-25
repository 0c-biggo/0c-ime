// 發行版由套件管理員更新，沒有更新器主動要求交接。與 install_watch.go 觀察同一組檔案。
#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1
#else
#define _XOPEN_SOURCE 700
#endif
#include "install_watch.h"
#include "files.h"
#include "product.h"
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

#ifndef ZC_SYSTEM_LIBEXECDIR
#define ZC_SYSTEM_LIBEXECDIR "/usr/libexec/0c"
#endif
extern char **environ;

enum { files=6 };
typedef struct {
    struct stat st[files];
    bool exists[files];
} stamp;

struct zc_install_watch {
    const char *exe, *data;
    char *paths[files];
    stamp base, seen, rejected;
    bool observing, passed, refused;
    uint64_t interval, quiet, next, started;
    unsigned failures;
    pid_t pid;
};

static char *parent(const char *file) {
    size_t n=strlen(file);
    while (n>1 && file[n-1]=='/') --n;
    while (n && file[n-1]!='/') --n;
    if (!n) return strdup(".");
    while (n>1 && file[n-1]=='/') --n;
    return strndup(file,n);
}

#ifdef __linux__
static bool automatic(const char *exe, const char *bin, const char *share) {
    const char *home=getenv("HOME");
    char *link=zc_pack_path(home,".local/bin"), *base=zc_pack_path(home,ZC_PRODUCT_LINUX_DATA);
    char *local=link ? realpath(link,NULL) : NULL, *user=base ? realpath(base,NULL) : NULL;
    bool personal=(local && !strcmp(local,bin)) ||
        (user && !strncmp(user,exe,strlen(user)) && exe[strlen(user)]=='/');
    free(link);
    free(base);
    free(local);
    free(user);
    if (personal) return false;
    char *system_bin=realpath(ZC_SYSTEM_LIBEXECDIR,NULL);
    char *marker=zc_pack_path(share,"distribution.json");
    struct stat st;
    bool enabled=(system_bin && !strcmp(system_bin,bin)) || (marker && !stat(marker,&st));
    free(system_bin);
    free(marker);
    return enabled;
}
#endif

static void observe(const zc_install_watch *w, stamp *out) {
    for (size_t i=0; i<files; ++i) out->exists[i]=!stat(w->paths[i],&out->st[i]);
}

static bool same(const stamp *a, const stamp *b) {
    for (size_t i=0; i<files; ++i) {
        if (a->exists[i]!=b->exists[i]) return false;
        if (!a->exists[i]) continue;
        const struct stat *x=&a->st[i], *y=&b->st[i];
        if (x->st_dev!=y->st_dev || x->st_ino!=y->st_ino || x->st_size!=y->st_size ||
            x->st_mtime!=y->st_mtime) return false;
#ifdef __APPLE__
        if (x->st_mtimespec.tv_nsec!=y->st_mtimespec.tv_nsec) return false;
#else
        if (x->st_mtim.tv_nsec!=y->st_mtim.tv_nsec) return false;
#endif
    }
    return true;
}

static void cancel(zc_install_watch *w) {
    if (w->pid<=0) return;
    kill(w->pid,SIGKILL);
    while (waitpid(w->pid,NULL,0)<0 && errno==EINTR) {}
    w->pid=0;
}

void zc_watch_close(zc_install_watch *w) {
    if (!w) return;
    cancel(w);
    for (size_t i=0; i<files; ++i) free(w->paths[i]);
    free(w);
}

zc_install_watch *zc_watch_open(const char *mode, const char *exe, const char *data,
                                uint64_t interval, uint64_t quiet, uint64_t now) {
    if (!exe || !strcmp(mode,"off")) return NULL;
    bool enabled=!strcmp(mode,"on");
    char *bin=parent(exe), *share=parent(data);
#ifdef __linux__
    if (!enabled && bin && share) enabled=automatic(exe,bin,share);
#endif
    zc_install_watch *w=enabled && bin && share ? calloc(1,sizeof(*w)) : NULL;
    if (w) {
        w->exe=exe;
        w->data=data;
        w->interval=interval;
        w->quiet=quiet;
        w->next=now+interval;
        w->paths[0]=strdup(exe);
        w->paths[1]=zc_pack_path(data,"manifest.json");
        w->paths[2]=zc_pack_path(share,"neural/0c-neural");
        w->paths[3]=zc_pack_path(bin,"0c-neural");
        w->paths[4]=zc_pack_path(share,"neural/select/manifest.json");
        w->paths[5]=zc_pack_path(share,"neural/punct/manifest.json");
    }
    free(bin);
    free(share);
    if (!w) return NULL;
    for (size_t i=0; i<files; ++i) if (!w->paths[i]) { zc_watch_close(w); return NULL; }
    observe(w,&w->base);
#ifdef __linux__
    struct stat running;
    if (!stat("/proc/self/exe",&running)) {
        w->base.st[0]=running;
        w->base.exists[0]=true;
    }
#endif
    return w;
}

// 不改動多執行緒宿主的環境，也不讓核對程序持有外層的標準輸出管線。
static bool check(zc_install_watch *w) {
    size_t count=0, n=0;
    while (environ[count]) ++count;
    char **env=calloc(count+2,sizeof(*env));
    if (!env) return false;
    const char key[]="ZC_ENGINE_REDIRECTED=";
    for (size_t i=0; i<count; ++i)
        if (strncmp(environ[i],key,sizeof(key)-1)) env[n++]=environ[i];
    env[n]="ZC_ENGINE_REDIRECTED=1";
    char *args[]={(char *)w->exe,"-check-data","-data",(char *)w->data,NULL};
    posix_spawn_file_actions_t a;
    bool ok=false;
    if (!posix_spawn_file_actions_init(&a)) {
        pid_t pid;
        if (!posix_spawn_file_actions_addopen(&a,STDIN_FILENO,"/dev/null",O_RDONLY,0) &&
            !posix_spawn_file_actions_addopen(&a,STDOUT_FILENO,"/dev/null",O_WRONLY,0) &&
            !posix_spawn_file_actions_adddup2(&a,STDOUT_FILENO,STDERR_FILENO) &&
            !posix_spawn(&pid,w->exe,&a,NULL,args,env)) {
            w->pid=pid;
            ok=true;
        }
        posix_spawn_file_actions_destroy(&a);
    }
    free(env);
    return ok;
}

static void failed(zc_install_watch *w, bool transient, uint64_t now) {
    if (transient && ++w->failures<3) {
        uint64_t scale=UINT64_C(1)<<w->failures;
        w->next=w->interval>(UINT64_MAX-now)/scale ? UINT64_MAX : now+w->interval*scale;
        return;
    }
    w->rejected=w->seen;
    w->refused=true;
    w->observing=false;
    fputs(ZC_PRODUCT_ID "-server: 新版無法核對字典，等待安裝檔案變更\n",stderr);
}

bool zc_watch_verified(const zc_install_watch *w) {
    if (!w || !w->passed) return false;
    stamp current={0};
    observe(w,&current);
    return same(&current,&w->seen);
}

bool zc_watch_step(zc_install_watch *w, zc_ipc_server *server, uint64_t now) {
    if (!w) return false;
    // 核對期間凍結 seen。即使使用者恢復輸入，仍須回收子程序。
    if (w->pid>0) {
        int status=0;
        pid_t rc=waitpid(w->pid,&status,WNOHANG);
        if (rc<0 && errno==EINTR) return false;
        if (rc==0) {
            if (now-w->started<UINT64_C(120000000000)) return false;
            cancel(w);
        }
        w->pid=0;
        if (rc<=0 || !WIFEXITED(status) || WEXITSTATUS(status)) {
            failed(w,rc<=0 || !WIFEXITED(status),now);
            return false;
        }
        w->passed=true;
        w->next=now;
    }
    if (now<w->next || now-zc_ipc_last_key(server)<w->quiet || zc_ipc_draining(server) ||
        !zc_ipc_quiet(server)) return false;
    w->next=now+w->interval;
    stamp current={0};
    observe(w,&current);
    if (same(&current,&w->base) || (w->refused && same(&current,&w->rejected))) {
        w->observing=w->passed=false;
        return false;
    }
    if (!w->observing || !same(&current,&w->seen)) {
        w->seen=current;
        w->observing=true;
        w->passed=false;
        w->failures=0;
        return false;
    }
    if (w->passed) return true;
    w->started=now;
    if (!check(w)) failed(w,true,now);
    return false;
}
