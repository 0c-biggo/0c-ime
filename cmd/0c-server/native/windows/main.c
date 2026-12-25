#include "host.h"
#include "api_windows.h"
#include "pipes.h"
#include "files.h"
#include "win_path.h"
#include <stdio.h>
#include <string.h>
#include <time.h>
#ifdef ZC_E2E_TEST
#include "e2e.h"
#endif

static HANDLE stopping, finished;

// 控制事件在另一條執行緒上送達。只有主迴圈能動引擎，登出時等它存完檔。
static BOOL WINAPI control(DWORD event) {
    if (event!=CTRL_C_EVENT && event!=CTRL_BREAK_EVENT && event!=CTRL_CLOSE_EVENT &&
        event!=CTRL_LOGOFF_EVENT && event!=CTRL_SHUTDOWN_EVENT) return FALSE;
    SetEvent(stopping);
    WaitForSingleObject(finished,5000);
    return TRUE;
}

static uint64_t now(void *ctx) {
    (void)ctx;
    return GetTickCount64()*UINT64_C(1000000);
}

static bool serving(void *ctx) {
    host *h=ctx;
    return zc_pipes_serving(h->socket) || zc_pipes_serving(h->legacy);
}

static int serve(host *h) {
    if (serving(h)) return 0;
    if (!zc_make_parents(h->user)) return 1;
    const char *error=NULL;
    zc_service *s=zc_host_open(h,GetCurrentProcessId(),now,serving,&error);
    if (!s) {
        if (!error) return 0;
        fprintf(stderr,ZC_PRODUCT_ID "-server: 載入失敗 %s\n",error);
        return 1;
    }
#ifdef ZC_E2E_TEST
    if (!zc_e2e_pause(h->user,"settings_loaded")) { zc_service_free(s); return 1; }
#endif
    zc_pipes *p=zc_pipes_open(s,h->socket,h->legacy);
    if (!p) {
        zc_service_free(s);
        if (serving(h)) return 0;
        fputs(ZC_PRODUCT_ID "-server: 無法建立輸入法管道\n",stderr);
        return 1;
    }
    if (zc_ipc_api_enabled(zc_service_server(s))) zc_windows_api_start(h,p);
#ifdef ZC_E2E_TEST
    if (!zc_e2e_pause(h->user,"writer_ready")) {
        zc_pipes_close(p);
        zc_windows_api_stop(h);
        zc_service_free(s);
        return 1;
    }
#endif
    uint64_t last=now(h);
    zc_store_status saved=ZC_STORE_OK;
    zc_pipes_state state=ZC_PIPES_RUNNING;
    while (WaitForSingleObject(stopping,0)==WAIT_TIMEOUT) {
        state=zc_pipes_step(p,100,time(NULL),&saved);
        zc_service_trim_idle(s);
#ifdef ZC_E2E_TEST
        if (state==ZC_PIPES_DRAINED && !zc_e2e_pause(h->user,"writer_saved")) {
            zc_ipc_resume(zc_service_server(s));
            state=ZC_PIPES_RUNNING;
        }
#endif
        if (state!=ZC_PIPES_RUNNING) break;
        if (h->idle_ns) {
            if (zc_ipc_connections(zc_service_server(s))) last=now(h);
            else if (now(h)-last>=h->idle_ns) break;
        }
    }
    zc_pipes_close(p);
    zc_windows_api_stop(h);
    if (state==ZC_PIPES_RUNNING) saved=zc_service_flush(s,time(NULL),true);
    zc_service_free(s);
    if (saved!=ZC_STORE_OK) fputs(ZC_PRODUCT_ID "-server: 個人資料存檔失敗\n",stderr);
    return saved!=ZC_STORE_OK || state==ZC_PIPES_ERROR;
}

static char *local_path(void) {
    char *dir=zc_utf8(_wgetenv(L"LOCALAPPDATA"));
    if (dir && *dir) return dir;
    free(dir);
    char *home=zc_utf8(_wgetenv(L"USERPROFILE"));
    dir=zc_pack_path(home,"AppData/Local");
    free(home);
    return dir;
}

static int run(int argc, char **argv) {
    if (argc>1 && !strcmp(argv[1],"-stdio")) return zc_host_stdio(argc,argv);
    if (argc>1 && !strcmp(argv[1],"-vocab-offline")) return zc_host_vocab(argc,argv);
    char *root=local_path(), *data=zc_pack_path(root,ZC_PRODUCT_WINDOWS_DATA "/data"), *user=zc_pack_path(root,ZC_PRODUCT_WINDOWS_DATA "/user.json");
    char *pipe=zc_pipe_name(false), *old=zc_pipe_name(true);
    wchar_t path[32768];
    DWORD n=GetModuleFileNameW(NULL,path,32768);
    host h={.socket=pipe,.legacy=old,.data=data,.user=user,.executable=n && n<32768 ? zc_utf8(path) : NULL};
    int status=2;
    if (zc_host_parse(&h,argc,argv,GetActiveProcessorCount(ALL_PROCESSOR_GROUPS))) {
        if (h.check) status=zc_host_check(&h);
        else {
            stopping=CreateEventW(NULL,TRUE,FALSE,NULL);
            finished=CreateEventW(NULL,TRUE,FALSE,NULL);
            if (stopping && finished && SetConsoleCtrlHandler(control,TRUE)) {
                status=serve(&h);
                SetEvent(finished);
                SetConsoleCtrlHandler(control,FALSE);
            }
            // 控制執行緒可能仍在等待，兩個事件由程序結束時一併回收。
        }
    } else {
        if (h.help) status=0;
        fputs("用法：" ZC_PRODUCT_ID "-server [-data 目錄] [-user 檔案] [-socket 管道] [-check-data]\n",stderr);
    }
    zc_models_close(&h.models);
    free(h.executable);
    free(pipe);
    free(old);
    free(root);
    free(data);
    free(user);
    return status;
}

int wmain(int argc, wchar_t **args) {
    char **argv=calloc((size_t)argc+1,sizeof(*argv));
    if (!argv) return 1;
    int count=0;
    while (count<argc && (argv[count]=zc_utf8(args[count]))) ++count;
    int status=count==argc ? run(argc,argv) : 1;
    for (int i=0; i<count; ++i) free(argv[i]);
    free(argv);
    return status;
}
