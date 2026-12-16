#ifndef ZC_WIN_PATH_H
#define ZC_WIN_PATH_H
#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#include <windows.h>
#include <stdlib.h>

static inline char *zc_utf8(const wchar_t *s) {
    if (!s) return NULL;
    int n=WideCharToMultiByte(CP_UTF8,WC_ERR_INVALID_CHARS,s,-1,NULL,0,NULL,NULL);
    char *out=n>0 ? malloc((size_t)n) : NULL;
    if (!out || !WideCharToMultiByte(CP_UTF8,WC_ERR_INVALID_CHARS,s,-1,out,n,NULL,NULL)) {
        free(out);
        return NULL;
    }
    return out;
}

static inline wchar_t *zc_wide(const char *path) {
    int n=MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,path,-1,NULL,0);
    if (n<=0) return NULL;
    wchar_t *w=malloc((size_t)n*sizeof(*w));
    if (!w || !MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,path,-1,w,n)) {
        free(w);
        return NULL;
    }
    return w;
}
#endif
#endif
