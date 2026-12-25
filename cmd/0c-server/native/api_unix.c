#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1
#else
#define _POSIX_C_SOURCE 200809L
#endif
#include "api_unix.h"
#include "api_config.h"
#include "files.h"
#include "product.h"
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

// 開發版只安裝 API 助手，不覆寫正式安裝的更新工具。
#ifndef ZC_API_HELPER
#define ZC_API_HELPER ZC_PRODUCT_ID "-update"
#endif

extern char **environ;

static int spawn_api(zc_api_process *p, char *exe, char *dir, const char *version) {
    int pair[2];
#ifdef SOCK_CLOEXEC
    if (socketpair(AF_UNIX,SOCK_STREAM|SOCK_CLOEXEC,0,pair)) return -1;
#else
    if (socketpair(AF_UNIX,SOCK_STREAM,0,pair)) return -1;
#endif
    bool ok=false;
    for (size_t i=0; i<2; ++i) {
        if (pair[i]<=STDERR_FILENO) {
            int fd=fcntl(pair[i],F_DUPFD_CLOEXEC,3);
            if (fd<0) goto done;
            close(pair[i]);
            pair[i]=fd;
        }
        if (fcntl(pair[i],F_SETFD,FD_CLOEXEC)) goto done;
    }
    posix_spawn_file_actions_t actions;
    if (posix_spawn_file_actions_init(&actions)) goto done;
    char *args[]={exe,"serve-vocab-api",dir,(char *)version,NULL};
    pid_t pid;
    if (!posix_spawn_file_actions_adddup2(&actions,pair[1],STDIN_FILENO) &&
        !posix_spawn_file_actions_adddup2(&actions,pair[1],STDOUT_FILENO) &&
        !posix_spawn(&pid,exe,&actions,NULL,args,environ)) {
        p->pid=pid;
        ok=true;
    }
    posix_spawn_file_actions_destroy(&actions);
done:
    close(pair[1]);
    if (!ok) close(pair[0]);
    return ok ? pair[0] : -1;
}

void zc_api_start(zc_api_process *p, zc_unix *u, const char *user, const char *executable, const char *version) {
    char *dir=zc_api_parent(user);
    if (!zc_api_config(dir,&p->status)) { free(dir); return; }
    char *bin=executable ? zc_api_parent(executable) : NULL;
    char *exe=zc_pack_path(bin,ZC_API_HELPER);
    int fd=exe ? spawn_api(p,exe,dir,version) : -1;
    free(bin);
    free(exe);
    free(dir);
    if (fd<0 || !zc_unix_attach_api(u,fd,&p->status)) {
        if (fd>=0) close(fd);
        p->status=(zc_api_status){.state="listen_error"};
        zc_api_stop(p);
    }
}

void zc_api_reap(zc_api_process *p) {
    if (p->pid<=0) return;
    pid_t rc=waitpid(p->pid,NULL,WNOHANG);
    if (rc==p->pid || (rc<0 && errno==ECHILD)) p->pid=0;
}

// 關閉私有連線後回收監聽程序，讓下一個寫入者在取得鎖時能沿用原埠。
void zc_api_stop(zc_api_process *p) {
    for (unsigned i=0; i<50; ++i) {
        zc_api_reap(p);
        if (p->pid<=0) return;
        nanosleep(&(struct timespec){.tv_nsec=10000000},NULL);
    }
    kill(p->pid,SIGKILL);
    while (waitpid(p->pid,NULL,0)<0 && errno==EINTR) {}
    p->pid=0;
}
