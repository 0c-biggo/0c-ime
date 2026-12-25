#ifndef ZC_WINDOWS_E2E_H
#define ZC_WINDOWS_E2E_H

// 僅 --e2etest 建置引入。沿用 internal/e2esync 的單次控制檔、就緒證據和 5 秒上限。
#include "api_config.h"
#include "files.h"
#include "win_path.h"
#include "product.h"
#include <string.h>

static bool zc_e2e_pause(const char *user, const char *point) {
    char *base=zc_api_parent(user);
    char *dir=zc_pack_path(base,"e2e-sync");
    free(base);
    if (!dir) return false;
    char name[128];
    snprintf(name,sizeof(name),"%s.json",point);
    char *path=zc_pack_path(dir,name);
    wchar_t *control=path ? zc_wide(path) : NULL;
    free(path);
    yyjson_doc *doc=NULL;
    bool ok=false;
    if (!control) goto done;
    if (GetFileAttributesW(control)==INVALID_FILE_ATTRIBUTES) {
        DWORD err=GetLastError();
        ok=err==ERROR_FILE_NOT_FOUND || err==ERROR_PATH_NOT_FOUND;
        goto done;
    }
    size_t size=0;
    char *data=zc_pack_read(dir,name,65536,true,&size);
    if (!data) goto done;
    doc=yyjson_read(data,size,0);
    free(data);
    yyjson_val *obj=yyjson_doc_get_root(doc), *id=yyjson_obj_get(obj,"run");
    const char *run=yyjson_get_str(id);
    size_t len=yyjson_get_len(id);
    uint64_t ms=yyjson_get_uint(yyjson_obj_get(obj,"timeout_ms"));
    if (!run || !len || len>64 || strspn(run,"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-")!=len ||
        !ms || ms>5000 || !DeleteFileW(control)) goto done;

    snprintf(name,sizeof(name),"%s.%s.ready.json",point,run);
    path=zc_pack_path(dir,name);
    wchar_t *ready=path ? zc_wide(path) : NULL;
    free(path);
    if (!ready) goto done;
    HANDLE out=CreateFileW(ready,GENERIC_WRITE,0,NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
    free(ready);
    if (out==INVALID_HANDLE_VALUE) goto done;
    SYSTEMTIME utc;
    GetSystemTime(&utc);
    char row[256];
    int n=snprintf(row,sizeof(row),"{\"run\":\"%s\",\"point\":\"%s\",\"pid\":%lu,"
        "\"utc\":\"%04d-%02d-%02dT%02d:%02d:%02d.%03dZ\"}\n",run,point,GetCurrentProcessId(),
        utc.wYear,utc.wMonth,utc.wDay,utc.wHour,utc.wMinute,utc.wSecond,utc.wMilliseconds);
    DWORD wrote=0;
    bool sent=n>0 && n<(int)sizeof(row) && WriteFile(out,row,(DWORD)n,&wrote,NULL) && wrote==(DWORD)n;
    if (!CloseHandle(out) || !sent) goto done;

    snprintf(name,sizeof(name),"%s.%s.release",point,run);
    ULONGLONG start=GetTickCount64();
    while (GetTickCount64()-start<ms) {
        char *release=zc_pack_read(dir,name,64,true,&size);
        ok=release && size==len && !memcmp(release,run,len);
        free(release);
        if (ok) break;
        Sleep(2);
    }
done:
    if (!ok) fprintf(stderr,ZC_PRODUCT_ID "-server: E2E %s 同步失敗\n",point);
    yyjson_doc_free(doc);
    free(control);
    free(dir);
    return ok;
}

#endif
