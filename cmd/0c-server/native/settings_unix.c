#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1
#else
#define _POSIX_C_SOURCE 200809L
#endif
#include "settings_file.h"
#include "settings.h"
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

bool zc_make_parents(const char *file) {
    char *path=strdup(file);
    if (!path) return false;
    bool ok=true;
    for (char *p=path+1; *p; ++p) if (*p=='/') {
        *p=0;
        if (mkdir(path,0700)) {
            struct stat st;
            if (errno!=EEXIST || stat(path,&st) || !S_ISDIR(st.st_mode)) { ok=false; break; }
        }
        *p='/';
    }
    free(path);
    return ok;
}

static char *sibling(const char *path, const char *name) {
    const char *slash=strrchr(path,'/');
    size_t n=slash ? (size_t)(slash-path)+1 : 0;
    if (n>SIZE_MAX-strlen(name)-1) return NULL;
    char *file=malloc(n+strlen(name)+1);
    if (file) {
        memcpy(file,path,n);
        strcpy(file+n,name);
    }
    return file;
}

static bool write_all(int fd, const char *p, size_t n) {
    while (n) {
        ssize_t wrote=write(fd,p,n);
        if (wrote<0 && errno==EINTR) continue;
        if (wrote<=0) return false;
        p+=wrote;
        n-=(size_t)wrote;
    }
    return true;
}

static bool replace(const char *path, const char *data, size_t n) {
    if (!zc_make_parents(path)) return false;
    char *tmp=sibling(path,".settings-XXXXXX");
    if (!tmp) return false;
    int fd=mkstemp(tmp);
    bool ok=false;
    if (fd>=0) {
        ok=write_all(fd,data,n) && !fsync(fd);
        if (close(fd) || !ok || rename(tmp,path)) { unlink(tmp); ok=false; }
    }
    free(tmp);
    return ok;
}

static void remove_same(const char *name, const struct stat *file) {
    struct stat current;
    if (!lstat(name,&current) && file->st_dev==current.st_dev && file->st_ino==current.st_ino)
        unlink(name);
}

// 與 internal/filelock 共用 O_EXCL 和 PID 協定。由自己持有的鎖也要等，不能重入。
static void expire(const char *name) {
    int fd=open(name,O_RDONLY|O_NOFOLLOW|O_NONBLOCK|O_CLOEXEC);
    if (fd<0) return;
    struct stat st;
    if (!fstat(fd,&st) && S_ISREG(st.st_mode)) {
        char text[64]={0};
        ssize_t n=read(fd,text,sizeof(text)-1);
        long pid=n>0 ? strtol(text,NULL,10) : 0;
        if (n>=0 && (difftime(time(NULL),st.st_mtime)>3600 ||
            (pid>0 && pid<=INT_MAX && pid!=getpid() && kill((pid_t)pid,0)<0 && errno==ESRCH)))
            remove_same(name,&st);
    }
    close(fd);
}

static bool change(const char *lock, const char *user, bool enabled) {
    struct timespec start,now;
    if (clock_gettime(CLOCK_MONOTONIC,&start)) return false;
    for (;;) {
        int fd=open(lock,O_CREAT|O_WRONLY|O_EXCL|O_CLOEXEC,0600);
        if (fd>=0) {
            struct stat st;
            if (fstat(fd,&st)) { close(fd); return false; }
            char text[32];
            int n=snprintf(text,sizeof(text),"%ld\n",(long)getpid());
            bool ok=n>0 && n<(int)sizeof(text) && write_all(fd,text,(size_t)n);
            if (ok) ok=zc_settings_change(user,enabled,replace);
            remove_same(lock,&st);
            close(fd);
            return ok;
        }
        if (errno!=EEXIST || clock_gettime(CLOCK_MONOTONIC,&now)) return false;
        if (now.tv_sec-start.tv_sec>2 || (now.tv_sec-start.tv_sec==2 && now.tv_nsec>=start.tv_nsec)) return false;
        expire(lock);
        nanosleep(&(struct timespec){.tv_nsec=10000000},NULL);
    }
}

bool zc_save_simplified(const char *user, bool enabled) {
    char *lock=sibling(user,"update/settings-write.lock");
    bool ok=lock && zc_make_parents(lock) && change(lock,user,enabled);
    free(lock);
    return ok;
}
