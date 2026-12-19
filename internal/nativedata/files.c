#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1 // 讓 Darwin 的 fcntl.h 宣告 O_NOFOLLOW
#else
#define _DEFAULT_SOURCE 1
#define _POSIX_C_SOURCE 200809L
#endif
#include "files.h"
#include "unseal.h"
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
#include <sys/mman.h>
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

static FILE *open_regular(const char *path, uint64_t *size, bool no_links, bool dictionary) {
    if (!path) return NULL;
#ifdef _WIN32
    wchar_t *name=zc_wide(path);
    if (!name) return NULL;
    if (no_links && (GetFileAttributesW(name)&FILE_ATTRIBUTE_REPARSE_POINT)) { free(name); return NULL; }
    FILE *f=_wfopen(name,dictionary ? L"rbNS" : L"rbN");
    free(name);
    if (!f) return NULL;
    struct _stat64 st;
    if (!_fstat64(_fileno(f),&st) && (st.st_mode&_S_IFMT)==_S_IFREG && st.st_size>0) {
        *size=(uint64_t)st.st_size;
        return f;
    }
    fclose(f);
#else
    (void)dictionary;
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

FILE *zc_pack_regular(const char *path, uint64_t *size, bool no_links) {
    return open_regular(path,size,no_links,false);
}

static void *read_stream(FILE *f, size_t size, bool dictionary) {
    char *buf=malloc(size);
    // 舊版封裝或無法映射時才需常駐副本。不要逐出唯讀映射使用的檔案頁。
#ifdef __APPLE__
    if (dictionary && buf) (void)fcntl(fileno(f),F_NOCACHE,1);
#endif
    if (buf && (fread(buf,1,size,f)!=size || fgetc(f)!=EOF || ferror(f))) {
        free(buf);
        buf=NULL;
    }
#if defined(__linux__) && defined(POSIX_FADV_DONTNEED)
    if (dictionary && buf) (void)posix_fadvise(fileno(f),0,0,POSIX_FADV_DONTNEED);
#endif
    (void)dictionary;
    return buf;
}

void *zc_pack_read(const char *dir, const char *name, size_t limit, bool no_links, size_t *bytes) {
    char *path=zc_pack_path(dir,name);
    uint64_t size;
    FILE *f=zc_pack_regular(path,&size,no_links);
    free(path);
    if (!f) return NULL;
    void *buf=size<=limit ? read_stream(f,(size_t)size,false) : NULL;
    fclose(f);
    *bytes=(size_t)size;
    return buf;
}

static const uint8_t *map_dictionary(FILE *f, size_t size) {
#ifdef _WIN32
    HANDLE file=(HANDLE)_get_osfhandle(_fileno(f));
    HANDLE section=CreateFileMappingW(file,NULL,PAGE_READONLY,0,0,NULL);
    if (!section) return NULL;
    const uint8_t *p=MapViewOfFile(section,FILE_MAP_READ,0,0,size);
    CloseHandle(section);
    return p;
#else
    void *p=mmap(NULL,size,PROT_READ,MAP_PRIVATE,fileno(f),0);
    return p==MAP_FAILED ? NULL : p;
#endif
}

void zc_dictionary_close(zc_dictionary *d) {
    if (d->mapping) {
#ifdef _WIN32
        UnmapViewOfFile(d->mapping);
#else
        munmap((void *)d->mapping,d->bytes);
#endif
    }
    free(d->heap);
    *d=(zc_dictionary){0};
}

bool zc_dictionary_open(zc_dictionary *d, const char *dir, const char *name, size_t limit, bool no_links) {
    char *path=zc_pack_path(dir,name);
    uint64_t size;
    FILE *f=open_regular(path,&size,no_links,true);
    free(path);
    if (!f) return false;
    if (size<=limit) {
        d->mapping=map_dictionary(f,(size_t)size);
        d->bytes=(size_t)size;
        // 映射不移動檔案位置。沿用同一個已檢查的檔案，舊包不對映射寫入。
        if (!d->mapping || zc_is_sealed(d->mapping,d->bytes)) {
            zc_dictionary_close(d);
            d->bytes=(size_t)size;
            d->heap=read_stream(f,d->bytes,true);
        }
    }
    fclose(f);
    return d->mapping || d->heap;
}

#ifdef _WIN32
// 環境變數 ZC_DATA_TRIM=0 關閉驗證後與閒置時的釋放；預設開啟。
bool zc_data_trim_enabled(void) {
    const char *v=getenv("ZC_DATA_TRIM");
    return !(v && !strcmp(v,"0"));
}

// 把映射頁移出本程序工作集。檔案內容與系統檔案快取不受影響，之後再讀只是輕量頁錯誤。
// 對沒有鎖定的頁呼叫 VirtualUnlock 有這個效果，其他記憶體不動；
// 回傳失敗（ERROR_NOT_LOCKED）是預期結果。
void zc_dictionary_trim(const zc_dictionary *d) {
    if (d->mapping) (void)VirtualUnlock((LPVOID)d->mapping,d->bytes);
}
#endif

void zc_dictionary_ready(const zc_dictionary *d) {
#ifdef __linux__
    // 雜湊、CRC 與欄位檢查掃過整份字典。只卸掉本程序的映射頁，保留檔案快取。
    if (d->mapping) (void)madvise((void *)d->mapping,d->bytes,MADV_DONTNEED);
#elif defined(_WIN32)
    // Windows 上驗證掃完後，同樣把已掃過的頁移出工作集。
    if (zc_data_trim_enabled()) zc_dictionary_trim(d);
#else
    (void)d;
#endif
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
