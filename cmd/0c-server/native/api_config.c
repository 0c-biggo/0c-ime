#define _POSIX_C_SOURCE 200809L
#include "api_config.h"
#include "files.h"
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include "win_path.h"
#define strcasecmp _stricmp
#else
#include <strings.h>
#include <errno.h>
#include <sys/stat.h>
#endif

char *zc_api_parent(const char *file) {
    const char *end=file ? strrchr(file,'/') : NULL;
#ifdef _WIN32
    const char *slash=file ? strrchr(file,'\\') : NULL;
    if (slash && (!end || end<slash)) end=slash;
    if (!end) return _strdup(".");
    size_t n=end==file ? 1 : (size_t)(end-file);
    char *out=malloc(n+1);
    if (out) { memcpy(out,file,n); out[n]=0; }
    return out;
#else
    if (!end) return strdup(".");
    return strndup(file,end==file ? 1 : (size_t)(end-file));
#endif
}

// 通常沒有 api.json。只在開啟時啟動網路程序，由它重新讀取設定並處理 token。
bool zc_api_config(const char *dir, zc_api_status *status) {
    char *path=zc_pack_path(dir,"api.json");
#ifdef _WIN32
    wchar_t *wide=path ? zc_wide(path) : NULL;
    DWORD attr=wide ? GetFileAttributesW(wide) : INVALID_FILE_ATTRIBUTES;
    DWORD err=GetLastError();
    free(wide);
    if (attr==INVALID_FILE_ATTRIBUTES) {
        if (!path || (err!=ERROR_FILE_NOT_FOUND && err!=ERROR_PATH_NOT_FOUND)) status->state="config_error";
        free(path);
        return false;
    }
#else
    struct stat st;
    if (!path || stat(path,&st)) {
        if (!path || errno!=ENOENT) status->state="config_error";
        free(path);
        return false;
    }
#endif
    free(path);
    size_t n;
    void *raw=zc_pack_read(dir,"api.json",SIZE_MAX,false,&n);
    yyjson_doc *d=raw ? yyjson_read(raw,n,0) : NULL;
    free(raw);
    yyjson_val *obj=yyjson_doc_get_root(d), *key,*val;
    bool valid=yyjson_is_obj(obj) || yyjson_is_null(obj), on=false;
    size_t i,count;
    yyjson_obj_foreach(obj,i,count,key,val) {
        if (yyjson_is_null(val) || yyjson_get_len(key)!=strlen(yyjson_get_str(key))) continue;
        if (!strcasecmp(yyjson_get_str(key),"enabled")) {
            if (!yyjson_is_bool(val)) valid=false;
            on=yyjson_get_bool(val);
        } else if (!strcasecmp(yyjson_get_str(key),"port") &&
                   (!yyjson_is_int(val) || (yyjson_is_uint(val) && yyjson_get_uint(val)>INT64_MAX))) valid=false;
    }
    yyjson_doc_free(d);
    if (!valid) status->state="config_error";
    return valid && on;
}
