#define _POSIX_C_SOURCE 200809L
#ifdef __APPLE__
#define _DARWIN_C_SOURCE
#endif
#include "user_file.h"
#include "custom.h"

#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include "win_path.h"
#include <wchar.h>
#else
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

struct zc_user_file {
    zc_personal *model;
    bool exists, writable, vocab;
    zc_custom *initial;
#ifdef _WIN32
    BY_HANDLE_FILE_INFORMATION stamp;
    wchar_t *path;
#else
    struct stat stamp;
    const char *path;
#endif
};

static zc_store_status decode(zc_user_file *file, const char *data, size_t size) {
    if (!file->vocab) return zc_personal_load(file->model,data ? data : "{}",data ? size : 2);
    if (data) {
        zc_store_status status=zc_custom_load(data,size,&file->initial);
        if (status!=ZC_STORE_OK) return status;
    }
    zc_personal_set_custom(file->model,file->initial);
    return ZC_STORE_OK;
}

void zc_user_close(zc_user_file *file) {
    if (!file) return;
    if (file->initial) {
        if (zc_personal_custom(file->model)==file->initial) zc_personal_set_custom(file->model,NULL);
        zc_custom_free(file->initial);
    }
#ifdef _WIN32
    free(file->path);
#endif
    free(file);
}

#ifndef _WIN32

// 已被別的程序替換或修改時，等宿主重新讀入，避免覆寫其他版本的檔案。
static bool unchanged(const zc_user_file *file) {
    struct stat st;
    if (lstat(file->path,&st)) return !file->exists && errno == ENOENT;
    const struct stat *old = &file->stamp;
#ifdef __APPLE__
    struct timespec a = old->st_mtimespec, b = st.st_mtimespec;
#else
    struct timespec a = old->st_mtim, b = st.st_mtim;
#endif
    return file->exists && old->st_dev == st.st_dev && old->st_ino == st.st_ino &&
           old->st_size == st.st_size && a.tv_sec == b.tv_sec && a.tv_nsec == b.tv_nsec;
}

static zc_store_status load(zc_user_file *file) {
    int fd = open(file->path,O_RDONLY|O_CLOEXEC|O_NOFOLLOW|O_NONBLOCK);
    if (fd < 0) return errno == ENOENT ? decode(file,NULL,0) : ZC_STORE_IO;
    file->exists = true;
    struct stat *st = &file->stamp;
    zc_store_status result = ZC_STORE_IO;
    char *buf = NULL;
    if (fstat(fd,st) || !S_ISREG(st->st_mode) || (uintmax_t)st->st_size > SIZE_MAX) goto done;
    size_t size = (size_t)st->st_size;
    buf = malloc(size ? size : 1);
    if (!buf) { result = ZC_STORE_NOMEM; goto done; }
    for (size_t i = 0; i < size;) {
        ssize_t n = read(fd,buf+i,size-i);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) goto done;
        i += (size_t)n;
    }
    if (unchanged(file)) result = decode(file,buf,size);
done:
    free(buf);
    close(fd);
    return result;
}

static bool write_all(int fd, const char *data, size_t size) {
    for (size_t i = 0; i < size;) {
        ssize_t n = write(fd,data+i,size-i);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) return false;
        i += (size_t)n;
    }
    return fsync(fd) == 0;
}

static zc_store_status replace(zc_user_file *file, const char *data, size_t size) {
    char *tmp = malloc(strlen(file->path)+sizeof(".XXXXXX"));
    if (!tmp) return ZC_STORE_NOMEM;
    strcpy(tmp,file->path);
    char *slash = strrchr(tmp,'/');
    if (slash) slash[1] = 0;
    int dir = open(slash ? tmp : ".",O_RDONLY|O_DIRECTORY|O_CLOEXEC);
    zc_store_status result = ZC_STORE_IO;
    if (dir >= 0) {
        strcpy(tmp,file->path);
        strcat(tmp,".XXXXXX");
        int fd = mkstemp(tmp);
        if (fd >= 0) {
            struct stat stamp;
            bool ok = write_all(fd,data,size) && !fstat(fd,&stamp);
            if (close(fd) || !ok || !unchanged(file) || rename(tmp,file->path)) unlink(tmp);
            else {
                file->stamp = stamp;
                file->exists = true;
                // 與 Go 宿主相同，部分檔案系統不支援同步目錄，取代成功後仍算已存。
                fsync(dir);
                result = ZC_STORE_OK;
            }
        }
        close(dir);
    }
    free(tmp);
    return result;
}
#else
typedef BY_HANDLE_FILE_INFORMATION file_info;

static HANDLE open_read(const wchar_t *path) {
    return CreateFileW(path,GENERIC_READ,FILE_SHARE_READ|FILE_SHARE_DELETE,NULL,
                       OPEN_EXISTING,FILE_FLAG_OPEN_REPARSE_POINT,NULL);
}

static bool regular(HANDLE h, file_info *st) {
    return GetFileType(h)==FILE_TYPE_DISK && GetFileInformationByHandle(h,st) &&
           !(st->dwFileAttributes&(FILE_ATTRIBUTE_DIRECTORY|FILE_ATTRIBUTE_REPARSE_POINT));
}

static bool same_file(const file_info *a, const file_info *b) {
    return a->dwVolumeSerialNumber==b->dwVolumeSerialNumber &&
           a->nFileIndexHigh==b->nFileIndexHigh && a->nFileIndexLow==b->nFileIndexLow;
}

static bool unchanged(const zc_user_file *file) {
    HANDLE h=open_read(file->path);
    if (h==INVALID_HANDLE_VALUE) return !file->exists && GetLastError()==ERROR_FILE_NOT_FOUND;
    file_info st;
    const file_info *old=&file->stamp;
    bool ok=file->exists && regular(h,&st) && same_file(&st,old) &&
            st.nFileSizeHigh==old->nFileSizeHigh && st.nFileSizeLow==old->nFileSizeLow &&
            CompareFileTime(&st.ftLastWriteTime,&old->ftLastWriteTime)==0;
    CloseHandle(h);
    return ok;
}

static bool transfer(HANDLE h, char *dst, const char *src, size_t size) {
    for (size_t at=0; at<size;) {
        DWORD count=size-at>1048576 ? 1048576 : (DWORD)(size-at), done;
        BOOL ok=dst ? ReadFile(h,dst+at,count,&done,NULL) : WriteFile(h,src+at,count,&done,NULL);
        if (!ok || !done) return false;
        at+=done;
    }
    return true;
}

static zc_store_status load(zc_user_file *file) {
    HANDLE h=open_read(file->path);
    if (h==INVALID_HANDLE_VALUE)
        return GetLastError()==ERROR_FILE_NOT_FOUND ? decode(file,NULL,0) : ZC_STORE_IO;
    file_info *st=&file->stamp;
    zc_store_status result=ZC_STORE_IO;
    if (regular(h,st)) {
        file->exists=true;
        uint64_t size=((uint64_t)st->nFileSizeHigh<<32)|st->nFileSizeLow;
        char *data=size<=SIZE_MAX ? malloc(size ? (size_t)size : 1) : NULL;
        if (!data) result=ZC_STORE_NOMEM;
        else if (transfer(h,data,NULL,(size_t)size) && unchanged(file))
            result=decode(file,data,(size_t)size);
        free(data);
    }
    CloseHandle(h);
    return result;
}

static zc_store_status replace(zc_user_file *file, const char *data, size_t size) {
    size_t cap=wcslen(file->path)+32;
    wchar_t *tmp=malloc(cap*sizeof(*tmp));
    if (!tmp) return ZC_STORE_NOMEM;
    HANDLE h=INVALID_HANDLE_VALUE;
    // 同目錄獨占建立。前次中斷留下的暫存檔不能拿來重用或刪除。
    for (unsigned i=0; i<100; ++i) {
        swprintf(tmp,cap,L"%ls.%lu.%u.tmp",file->path,(unsigned long)GetCurrentProcessId(),i);
        h=CreateFileW(tmp,GENERIC_WRITE|FILE_READ_ATTRIBUTES,0,NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
        if (h!=INVALID_HANDLE_VALUE || GetLastError()!=ERROR_FILE_EXISTS) break;
    }
    zc_store_status result=ZC_STORE_IO;
    if (h!=INVALID_HANDLE_VALUE) {
        file_info original, stamp;
        bool ok=transfer(h,NULL,data,size) && FlushFileBuffers(h) && regular(h,&original);
        if (!CloseHandle(h)) ok=false;
        // Windows 在最後一個寫入 handle 關閉時才確定修改時間，取代前重讀。
        if (ok) {
            h=open_read(tmp);
            ok=h!=INVALID_HANDLE_VALUE && regular(h,&stamp) && same_file(&stamp,&original);
            if (h!=INVALID_HANDLE_VALUE) CloseHandle(h);
        }
        DWORD flags=MOVEFILE_WRITE_THROUGH|(file->exists ? MOVEFILE_REPLACE_EXISTING : 0);
        if (ok && unchanged(file) && MoveFileExW(tmp,file->path,flags)) {
            file->exists=true;
            file->stamp=stamp;
            result=ZC_STORE_OK;
        } else DeleteFileW(tmp);
    }
    free(tmp);
    return result;
}

#endif

bool zc_user_remove_legacy_temp(zc_user_file *file) {
    if (!file || file->vocab || !file->writable) return false;
    // 只移除舊版 SaveUser 使用的確切路徑。不要掃描同目錄的其他暫存檔。
#ifdef _WIN32
    size_t n=wcslen(file->path);
    wchar_t *tmp=malloc(n*sizeof(*tmp)+sizeof(L".tmp"));
    if (!tmp) return false;
    memcpy(tmp,file->path,n*sizeof(*tmp));
    memcpy(tmp+n,L".tmp",sizeof(L".tmp"));
    bool ok=DeleteFileW(tmp) || GetLastError()==ERROR_FILE_NOT_FOUND;
#else
    size_t n=strlen(file->path);
    char *tmp=malloc(n+sizeof(".tmp"));
    if (!tmp) return false;
    memcpy(tmp,file->path,n);
    memcpy(tmp+n,".tmp",sizeof(".tmp"));
    bool ok=!unlink(tmp) || errno==ENOENT;
#endif
    free(tmp);
    return ok;
}

static zc_store_status open_file(zc_personal *model, const char *path, bool writable, bool vocab, zc_user_file **out) {
    if (!out) return ZC_STORE_INVALID;
    *out = NULL;
    if (!model || !path) return ZC_STORE_INVALID;
    zc_user_file *file = calloc(1,sizeof(*file));
    if (!file) return ZC_STORE_NOMEM;
    file->model = model;
    file->writable=writable;
    file->vocab=vocab;
#ifdef _WIN32
    file->path=zc_wide(path);
    if (!file->path) { free(file); return ZC_STORE_INVALID; }
#else
    file->path=path;
#endif
    zc_store_status result = load(file);
    if (result == ZC_STORE_OK) *out = file;
    else zc_user_close(file);
    return result;
}

zc_store_status zc_user_read(zc_personal *model, const char *path) {
    zc_user_file *file=NULL;
    zc_store_status status=open_file(model,path,false,false,&file);
    zc_user_close(file);
    return status;
}

zc_store_status zc_user_open(zc_personal *model, const zc_writer *writer, zc_user_file **out) {
    return open_file(model,zc_writer_path(writer),zc_writer_writable(writer),false,out);
}

zc_store_status zc_user_open_vocab(zc_personal *model, const zc_writer *writer, zc_user_file **out) {
    return open_file(model,zc_writer_vocab_path(writer),zc_writer_writable(writer),true,out);
}

zc_store_status zc_user_flush(zc_user_file *file, const zc_lm *lm, zc_prune_stats *stats) {
    if (!file || file->vocab || !lm) return ZC_STORE_INVALID;
    if (!file->writable) return ZC_STORE_IO;
    if (!zc_personal_prune(file->model,lm,NULL,true,stats)) return ZC_STORE_NOMEM;
    return zc_user_save(file);
}

zc_store_status zc_user_flush_pending(zc_user_file *file, const zc_lm *lm, zc_save_schedule *schedule, zc_prune_stats *stats) {
    if (!file || file->vocab || !lm || !schedule) return ZC_STORE_INVALID;
    zc_save_schedule before=zc_save_take(schedule);
    if (!before.dirty) {
        if (stats) *stats=(zc_prune_stats){0};
        return ZC_STORE_OK;
    }
    zc_store_status result=zc_user_flush(file,lm,stats);
    if (result!=ZC_STORE_OK) zc_save_restore(schedule,before);
    return result;
}

zc_store_status zc_user_save(zc_user_file *file) {
    if (!file) return ZC_STORE_INVALID;
    if (!file->writable) return ZC_STORE_IO;
    char *data;
    size_t size;
    zc_store_status result;
    if (file->vocab) {
        const zc_custom *v=zc_personal_custom(file->model);
        if (!v) return ZC_STORE_OK;
        result=zc_custom_save_snapshot(v,&data,&size);
    } else result=zc_personal_save(file->model,&data,&size);
    if (result!=ZC_STORE_OK) return result;
    result=replace(file,data,size);
    free(data);
    return result;
}
