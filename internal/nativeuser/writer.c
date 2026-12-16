#define _POSIX_C_SOURCE 200809L
#ifdef __APPLE__
#define _DARWIN_C_SOURCE
#endif
#include "writer.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifdef _WIN32
#include "win_path.h"
typedef HANDLE lock_handle;
#define NO_LOCK INVALID_HANDLE_VALUE
#else
#include <errno.h>
#include <fcntl.h>
#include <strings.h>
#include <sys/file.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>
typedef int lock_handle;
#define NO_LOCK (-1)
#endif

struct zc_writer {
    lock_handle handle;
    zc_writer_state state;
    char *vocab;
    char path[];
};

#ifdef _WIN32
// 對齊 internal/userlock 的位移。鎖檔開頭仍可讀取持有者 pid。
static OVERLAPPED region(void) {
    OVERLAPPED ol={0};
    ol.OffsetHigh=0x7fffffff;
    return ol;
}

static zc_writer_state acquire(const char *path, lock_handle *out) {
    wchar_t *name=zc_wide(path);
    if (!name) return ZC_WRITER_ERROR;
    HANDLE h=CreateFileW(name,GENERIC_READ|GENERIC_WRITE,FILE_SHARE_READ|FILE_SHARE_WRITE,
                         NULL,OPEN_ALWAYS,FILE_FLAG_OPEN_REPARSE_POINT,NULL);
    free(name);
    if (h==INVALID_HANDLE_VALUE) return ZC_WRITER_UNAVAILABLE;
    BY_HANDLE_FILE_INFORMATION info;
    if (!GetFileInformationByHandle(h,&info) || (info.dwFileAttributes&FILE_ATTRIBUTE_REPARSE_POINT) ||
        info.nNumberOfLinks!=1) {
        CloseHandle(h);
        return ZC_WRITER_ERROR;
    }
    OVERLAPPED ol=region();
    if (!LockFileEx(h,LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY,0,1,0,&ol)) {
        DWORD err=GetLastError();
        CloseHandle(h);
        return err==ERROR_LOCK_VIOLATION ? ZC_WRITER_BUSY : ZC_WRITER_UNAVAILABLE;
    }
    *out=h;
    char buf[32];
    int n=snprintf(buf,sizeof(buf),"%lu\n",(unsigned long)GetCurrentProcessId());
    DWORD wrote;
    if (SetEndOfFile(h)) WriteFile(h,buf,(DWORD)n,&wrote,NULL);
    return ZC_WRITER_HELD;
}

static void release(lock_handle h) {
    OVERLAPPED ol=region();
    UnlockFileEx(h,0,1,0,&ol);
    CloseHandle(h);
}

static uint64_t now_ms(void) { return GetTickCount64(); }
static void pause_poll(void) { Sleep(50); }
#else
static zc_writer_state acquire(const char *path, lock_handle *out) {
    int fd=open(path,O_CREAT|O_RDWR|O_CLOEXEC|O_NOFOLLOW|O_NONBLOCK,0600);
    if (fd<0) return errno==ELOOP ? ZC_WRITER_ERROR : ZC_WRITER_UNAVAILABLE;
    struct stat info;
    if (fstat(fd,&info) || !S_ISREG(info.st_mode) || info.st_nlink!=1) {
        close(fd);
        return ZC_WRITER_ERROR;
    }
    while (flock(fd,LOCK_EX|LOCK_NB)) {
        if (errno==EINTR) continue;
        int err=errno;
        close(fd);
        return err==EWOULDBLOCK || err==EAGAIN ? ZC_WRITER_BUSY : ZC_WRITER_UNAVAILABLE;
    }
    *out=fd;
    if (!ftruncate(fd,0)) dprintf(fd,"%ld\n",(long)getpid());
    return ZC_WRITER_HELD;
}

static void release(lock_handle fd) {
    flock(fd,LOCK_UN);
    close(fd);
}

static uint64_t now_ms(void) {
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC,&ts)) return UINT64_MAX;
    return (uint64_t)ts.tv_sec*1000+(uint64_t)ts.tv_nsec/1000000;
}
static void pause_poll(void) {
    struct timespec left={0,50000000};
    while (nanosleep(&left,&left) && errno==EINTR) {}
}
#endif

zc_writer_state zc_writer_claim(const char *path, uint64_t wait_ms, bool (*serving)(void *), void *host, zc_writer **out) {
    if (!out) return ZC_WRITER_ERROR;
    *out=NULL;
    if (!path || !*path) return ZC_WRITER_ERROR;
    const char *base=path;
    for (const char *p=path; *p; ++p) {
        if (*p=='/') base=p+1;
#ifdef _WIN32
        if (*p=='\\') base=p+1;
#endif
    }
    if (!*base) return ZC_WRITER_ERROR;
    // 自訂個人檔名不能與同目錄的鎖或自訂詞彙檔重疊。
#ifdef _WIN32
    if (!_stricmp(base,"engine.lock") || !_stricmp(base,"vocab.json")) return ZC_WRITER_ERROR;
#else
    if (!strcasecmp(base,"engine.lock") || !strcasecmp(base,"vocab.json")) return ZC_WRITER_ERROR;
#endif
    size_t len=strlen(path), dir=(size_t)(base-path);
    zc_writer *w=malloc(sizeof(*w)+len+1+dir+sizeof("engine.lock"));
    if (!w) return ZC_WRITER_ERROR;
    w->handle=NO_LOCK;
    strcpy(w->path,path);
    w->vocab=w->path+len+1;
    memcpy(w->vocab,path,dir);
    strcpy(w->vocab+dir,"engine.lock");
    uint64_t start=now_ms();
    for (;;) {
        w->state=acquire(w->vocab,&w->handle);
        if (w->state!=ZC_WRITER_BUSY) break;
        if (serving && serving(host)) { free(w); return ZC_WRITER_YIELD; }
        uint64_t now=now_ms();
        if (start==UINT64_MAX || now==UINT64_MAX || now-start>=wait_ms) break;
        pause_poll();
    }
    if (w->state==ZC_WRITER_ERROR) { free(w); return ZC_WRITER_ERROR; }
    strcpy(w->vocab+dir,"vocab.json");
    *out=w;
    return w->state;
}

const char *zc_writer_path(const zc_writer *w) { return w ? w->path : NULL; }

const char *zc_writer_vocab_path(const zc_writer *w) { return w ? w->vocab : NULL; }

bool zc_writer_writable(const zc_writer *w) {
    return w && (w->state==ZC_WRITER_HELD || w->state==ZC_WRITER_UNAVAILABLE);
}

void zc_writer_release(zc_writer **writer) {
    if (!writer || !*writer) return;
    zc_writer *w=*writer;
    *writer=NULL;
    if (w->handle!=NO_LOCK) release(w->handle);
    free(w);
}
