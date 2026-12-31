// Unix 常駐服務。輸入、個人資料與交接只在事件迴圈內處理，訊號不碰引擎。
#ifdef __APPLE__
#define _DARWIN_C_SOURCE 1
#else
#define _XOPEN_SOURCE 700
#endif
#include "host.h"
#include "redirect.h"
#include <stdio.h>
#include "files.h"
#include <signal.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>
#if defined(__linux__) && !defined(ZC_PRODUCT_ZIGEN)
#include "x11_caps.h"
#endif
#ifdef __APPLE__
#include <mach-o/dyld.h>
#endif

#ifndef ZC_SYSTEM_DATADIR
#define ZC_SYSTEM_DATADIR "/usr/share/0c"
#endif

static volatile sig_atomic_t stop;
static void stopping(int signo) { (void)signo; stop=1; }

static uint64_t now(void *ctx) {
    (void)ctx;
    struct timespec t;
    if (clock_gettime(CLOCK_MONOTONIC,&t)) abort();
    return (uint64_t)t.tv_sec*1000000000+t.tv_nsec;
}

static bool serving(void *ctx) {
    host *h=ctx;
    return zc_unix_serving(h->socket) || zc_unix_serving(h->legacy);
}

static char *executable_path(void) {
#ifdef __APPLE__
    uint32_t len=0;
    _NSGetExecutablePath(NULL,&len);
    char *path=malloc(len);
    if (!path || _NSGetExecutablePath(path,&len)) { free(path); return NULL; }
    char *self=realpath(path,NULL);
    free(path);
    return self;
#else
    return realpath("/proc/self/exe",NULL);
#endif
}

static int serve(host *h) {
    const char *error=NULL;
    if (h->check) return zc_host_check(h);
    if (serving(h)) return 0;
    if (!zc_make_parents(h->user) || !zc_make_parents(h->socket) || (*h->legacy && !zc_make_parents(h->legacy))) {
        fputs(ZC_PRODUCT_ID "-server: 無法建立個人資料或連線目錄\n",stderr);
        return 1;
    }
    struct sigaction action={0};
    action.sa_handler=stopping;
    sigemptyset(&action.sa_mask);
    if (sigaction(SIGINT,&action,NULL) || sigaction(SIGTERM,&action,NULL) || sigaction(SIGHUP,&action,NULL))
        return 1;
    h->watch=zc_watch_open(h->watch_mode,h->executable,h->data,h->interval,h->quiet,now(h));
    zc_service *s=zc_host_open(h,(uint64_t)getpid(),now,serving,&error);
    if (!s) {
        if (!error) return 0;
        fprintf(stderr,ZC_PRODUCT_ID "-server: 載入失敗 %s\n",error);
        return 1;
    }
#ifdef ZC_E2E_TEST
    // #378 僅測試版本在讀完設定、尚未監聽時等待測試端放行。
    if (puts("settings_loaded")<0 || fflush(stdout) || getchar()!='1') {
        zc_service_free(s);
        return 1;
    }
#endif
    zc_unix *u=zc_unix_open(s,h->socket,h->legacy);
    if (!u) {
        zc_service_free(s);
        if (serving(h)) return 0;
        fputs(ZC_PRODUCT_ID "-server: 無法建立輸入法連線\n",stderr);
        return 1;
    }
    if (zc_ipc_api_enabled(zc_service_server(s)))
        zc_api_start(&h->api,u,h->user,h->executable,ZC_BUILD_VERSION);
    uint64_t last=now(h);
#ifdef __linux__
    if (h->models.bundled_selection) h->remind_home=NULL;
    if (h->remind_home) {
        h->reminder.last=last;
        zc_remind_launch(h->remind_home,h->models.dictionary,false);
    }
#endif
    zc_unix_state state=ZC_UNIX_RUNNING;
    zc_store_status saved=ZC_STORE_OK;
    while (!stop && state==ZC_UNIX_RUNNING) {
        state=zc_unix_step(u,100,time(NULL),&saved);
        zc_api_reap(&h->api);
        if (state!=ZC_UNIX_RUNNING || stop) break;
#ifdef __linux__
        zc_ipc_server *ipc=zc_service_server(s);
        if (h->remind_home && h->reminder.committed && !zc_ipc_draining(ipc) &&
            zc_remind_due(&h->reminder,now(h),zc_ipc_quiet(ipc)))
            zc_remind_launch(h->remind_home,h->models.dictionary,true);
#endif
        if (h->idle_ns) {
            if (zc_ipc_connections(zc_service_server(s))) last=now(h);
            else if (now(h)-last>=h->idle_ns) break;
        }
        if (zc_watch_step(h->watch,zc_service_server(s),now(h)) && zc_unix_handover(u,time(NULL))) {
            state=ZC_UNIX_DRAINED;
            saved=ZC_STORE_OK;
            h->restart=true;
        }
    }
    zc_unix_close(u);
    zc_api_stop(&h->api);
    if (state==ZC_UNIX_RUNNING) saved=zc_service_flush(s,time(NULL),true);
    zc_service_free(s);
    if (saved!=ZC_STORE_OK) fputs(ZC_PRODUCT_ID "-server: 個人資料存檔失敗\n",stderr);
    return saved!=ZC_STORE_OK || state==ZC_UNIX_ERROR;
}

int main(int argc, char **argv) {
#if defined(__linux__) && !defined(ZC_PRODUCT_ZIGEN)
    // IBus 外殼是靜態 Go 程式。這個入口只處理 XKB，不開引擎、不讀設定或個人資料。
    if (argc==2 && !strcmp(argv[1],"--x11-caps-off")) return zc_x11_caps_off() ? 0 : 1;
#endif
    if (argc>1 && !strcmp(argv[1],"-stdio")) return zc_host_stdio(argc,argv);
    if (argc>1 && !strcmp(argv[1],"-vocab-offline")) return zc_host_vocab(argc,argv);
    const char *home=getenv("HOME"), *runtime=getenv("XDG_RUNTIME_DIR");
    if (!runtime || !*runtime) runtime=getenv("TMPDIR");
    if (!runtime || !*runtime) runtime="/tmp";
    char *data=zc_pack_path(home,ZC_PRODUCT_LINUX_DATA "/data"), *user=zc_pack_path(home,ZC_PRODUCT_LINUX_DATA "/user.json");
    char *sock=zc_pack_path(runtime,ZC_PRODUCT_LINUX_RUNTIME), *old=zc_pack_path(runtime,"zuin/zuin.sock");
    host h={.socket=sock,.legacy=old,.data=data,.user=user};
    h.executable=executable_path();
    zc_redirect_engine(home,h.executable,argc,argv);
    long cpus=sysconf(_SC_NPROCESSORS_ONLN);
    int status=2;
    if (zc_host_parse(&h,argc,argv,cpus>0 ? (unsigned)cpus : 1)) {
#if defined(__linux__) && !defined(ZC_PRODUCT_ZIGEN)
        // 明確指定個人檔、連線或模型時，不呼叫安裝在使用者目錄的更新器。靈犀字根沒有模型，更新器也沒有這個命令。
        if (home && h.user==user && h.socket==sock && !h.models.selection.path &&
            ((data && !strcmp(h.data,data)) || !strcmp(h.data,ZC_SYSTEM_DATADIR "/data")))
            h.remind_home=home;
#endif
        status=serve(&h);
    } else {
        if (h.help) status=0;
        fputs("用法：" ZC_PRODUCT_ID "-server [-data 目錄] [-user 檔案] [-socket 路徑] [-legacy-socket 路徑] [-idle-exit 時間] [-lock-wait 時間] [-install-watch auto|on|off] [-check-data]\n",stderr);
    }
    zc_models_close(&h.models);
    if (h.restart && zc_watch_verified(h.watch)) {
        // 登出訊號若在存檔或關閉推論程序時到達，不可被 exec 吞掉。
        if (signal(SIGTERM,SIG_DFL)!=SIG_ERR && signal(SIGHUP,SIG_DFL)!=SIG_ERR &&
            signal(SIGINT,SIG_DFL)!=SIG_ERR && !stop) {
            execv(h.executable,argv);
            perror(ZC_PRODUCT_ID "-server: 無法交接到新版");
            status=1;
        }
    }
    zc_watch_close(h.watch);
    free(h.executable);
    free(data);
    free(user);
    free(sock);
    free(old);
    return status;
}
