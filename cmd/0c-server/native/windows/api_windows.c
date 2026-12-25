#include "api_windows.h"
#include "api_config.h"
#include "child_windows.h"
#include "files.h"
#include "product.h"
#include <wchar.h>

void zc_windows_api_stop(host *h) {
    HANDLE child=h->api.process;
    if (!child) return;
    if (WaitForSingleObject(child,500)==WAIT_TIMEOUT) {
        TerminateProcess(child,1);
        WaitForSingleObject(child,INFINITE);
    }
    CloseHandle(child);
    h->api.process=NULL;
}

void zc_windows_api_start(host *h, zc_pipes *p) {
    char *dir=zc_api_parent(h->user);
    if (!zc_api_config(dir,&h->api.status)) { free(dir); return; }
    char *bin=h->executable ? zc_api_parent(h->executable) : NULL;
    char *file=zc_pack_path(bin,ZC_PRODUCT_ID "-update.exe");
    wchar_t *exe=file ? zc_wide(file) : NULL, *base=zc_wide(dir), *version=zc_wide(ZC_BUILD_VERSION);
    wchar_t *cmd=malloc(32768*sizeof(*cmd));
    HANDLE reader,writer;
    bool missing=false;
    // 不經 shell。版本是建置時的固定字串，路徑末尾的反斜線不能吃掉引號。
    if (!exe || !base || !*base || !version || !cmd ||
        wcschr(base,L'"') || wcschr(version,L'"') || wcschr(version,L'\\') ||
        swprintf(cmd,32768,L"\"%ls\" serve-vocab-api \"%ls%ls\" \"%ls\"",exe,base,
                 base[wcslen(base)-1]==L'\\' ? L"." : L"",version)<=0 ||
        !zc_spawn_stdio(exe,cmd,&h->api.process,&reader,&writer,&missing) ||
        !zc_pipes_attach_api(p,reader,writer,&h->api.status)) {
        h->api.status=(zc_api_status){.state="listen_error"};
        zc_windows_api_stop(h);
    }
    free(cmd);
    free(version);
    free(base);
    free(exe);
    free(file);
    free(bin);
    free(dir);
}
