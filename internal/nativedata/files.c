#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1 // 讓 Darwin 的 fcntl.h 宣告 O_NOFOLLOW
#else
#define _POSIX_C_SOURCE 200809L
#endif
#include "files.h"
#include <string.h>
#include <stdlib.h>
#include <sys/stat.h>
#ifdef _WIN32
#include "win_path.h"
#include <io.h>
#else
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <unistd.h>
#ifdef __linux__
_Static_assert(sizeof(off_t) >= 8, "32-bit file offsets can cause EOVERFLOW in readdir");
#endif
#endif

char *zc_pack_path(const char *dir, const char *name) {
    if (!dir || !*dir || strlen(dir)>SIZE_MAX-strlen(name)-2) return NULL;
    size_t bytes=strlen(dir)+strlen(name)+2;
    char *path=malloc(bytes);
    if (path) snprintf(path,bytes,"%s/%s",dir,name);
    return path;
}

FILE *zc_pack_regular(const char *path, uint64_t *size, bool no_links) {
    if (!path) return NULL;
#ifdef _WIN32
    wchar_t *name=zc_wide(path);
    if (!name) return NULL;
    if (no_links && (GetFileAttributesW(name)&FILE_ATTRIBUTE_REPARSE_POINT)) { free(name); return NULL; }
    FILE *f=_wfopen(name,L"rbN");
    free(name);
    if (!f) return NULL;
    struct _stat64 st;
    if (!_fstat64(_fileno(f),&st) && (st.st_mode&_S_IFMT)==_S_IFREG && st.st_size>0) {
        *size=(uint64_t)st.st_size;
        return f;
    }
    fclose(f);
#else
    int fd=open(path,O_RDONLY|O_NONBLOCK|O_CLOEXEC|(no_links ? O_NOFOLLOW : 0));
    if (fd<0) return NULL;
    struct stat st;
    if (!fstat(fd,&st) && S_ISREG(st.st_mode) && st.st_size>0) {
        *size=(uint64_t)st.st_size;
        FILE *f=fdopen(fd,"rb");
        if (f) return f;
    }
    close(fd);
#endif
    return NULL;
}

void *zc_pack_read(const char *dir, const char *name, size_t limit, bool no_links, size_t *bytes) {
    char *path=zc_pack_path(dir,name);
    uint64_t size;
    FILE *f=zc_pack_regular(path,&size,no_links);
    free(path);
    if (!f) return NULL;
    char *buf=size<=limit ? malloc((size_t)size) : NULL;
    if (buf && (fread(buf,1,(size_t)size,f)!=size || fgetc(f)!=EOF || ferror(f))) {
        free(buf);
        buf=NULL;
    }
    fclose(f);
    *bytes=(size_t)size;
    return buf;
}

bool zc_pack_matches(yyjson_val *field, const uint8_t digest[32]) {
    static const char hex[]="0123456789abcdef";
    const char *s=yyjson_get_str(field);
    if (!s || yyjson_get_len(field)!=64) return false;
    for (size_t i=0; i<32; ++i)
        if (s[2*i]!=hex[digest[i]>>4] || s[2*i+1]!=hex[digest[i]&15]) return false;
    return true;
}

zc_dir_status zc_pack_optional_dir(const char *path) {
    if (!path) return ZC_DIR_ERROR;
#ifdef _WIN32
    wchar_t *wide=zc_wide(path);
    if (!wide) return ZC_DIR_ERROR;
    DWORD attr=GetFileAttributesW(wide);
    DWORD err=GetLastError();
    free(wide);
    if (attr==INVALID_FILE_ATTRIBUTES) return err==ERROR_FILE_NOT_FOUND ? ZC_DIR_ABSENT : ZC_DIR_ERROR;
    if (!(attr&FILE_ATTRIBUTE_DIRECTORY) || (attr&FILE_ATTRIBUTE_REPARSE_POINT)) return ZC_DIR_ERROR;
    char *pattern=zc_pack_path(path,"*");
    if (!pattern) return ZC_DIR_ERROR;
    wide=zc_wide(pattern);
    free(pattern);
    if (!wide) return ZC_DIR_ERROR;
    WIN32_FIND_DATAW item;
    HANDLE h=FindFirstFileW(wide,&item);
    err=GetLastError();
    free(wide);
    if (h==INVALID_HANDLE_VALUE) return err==ERROR_FILE_NOT_FOUND ? ZC_DIR_ABSENT : ZC_DIR_ERROR;
    zc_dir_status status=ZC_DIR_PRESENT;
    while (!wcscmp(item.cFileName,L".") || !wcscmp(item.cFileName,L"..")) {
        if (!FindNextFileW(h,&item)) {
            status=GetLastError()==ERROR_NO_MORE_FILES ? ZC_DIR_ABSENT : ZC_DIR_ERROR;
            break;
        }
    }
    FindClose(h);
#else
    int fd=open(path,O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC|O_RDONLY);
    if (fd<0) return errno==ENOENT ? ZC_DIR_ABSENT : ZC_DIR_ERROR;
    DIR *dir=fdopendir(fd);
    if (!dir) { close(fd); return ZC_DIR_ERROR; }
    zc_dir_status status=ZC_DIR_PRESENT;
    for (;;) {
        errno=0;
        struct dirent *entry=readdir(dir);
        if (!entry) { status=errno ? ZC_DIR_ERROR : ZC_DIR_ABSENT; break; }
        if (strcmp(entry->d_name,".") && strcmp(entry->d_name,"..")) break;
    }
    closedir(dir);
#endif
    return status;
}
