#include "host.h"
#include "data.h"
#include "digest.h"
#include "files.h"
#include "table.h"
#include <math.h>
#include <time.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void executable_digest(host *h) {
    uint64_t size;
#if defined(__APPLE__) || defined(_WIN32)
    FILE *fp=zc_pack_regular(h->executable,&size,false);
#else
    FILE *fp=zc_pack_regular("/proc/self/exe",&size,false);
#endif
    if (!fp) return;
    uint8_t bytes[32];
    if (zc_sha256_file(fp,size,bytes))
        for (size_t i=0; i<32; ++i) snprintf(h->digest+i*2,3,"%02x",(unsigned)bytes[i]);
    fclose(fp);
}

static void models(void *ctx, const uint8_t digest[32], const zc_settings *settings, zc_options *options) {
    host *h=ctx;
    zc_models_open(&h->models,h->data,h->user,h->executable,digest,settings,options);
}

static bool info(void *ctx, zc_ipc_info *out) {
    host *h=ctx;
    return zc_ipc_api_info(&h->api.status,out) && zc_models_info(&h->models,out) && zc_ipc_info_set(out,"version",ZC_BUILD_VERSION) &&
        (!*h->digest || zc_ipc_info_set(out,"executable_sha256",h->digest));
}

static bool save(void *ctx, bool enabled) {
    return zc_save_simplified(((host *)ctx)->user,enabled);
}

static bool duration(const char *s, uint64_t *ns) {
    if (!strcmp(s,"0")) { *ns=0; return true; }
    if (!*s) return false;
    double total=0;
    while (*s) {
        char *end;
        double n=strtod(s,&end);
        if (s==end || !isfinite(n) || n<0) return false;
        s=end;
        if (!strncmp(s,"ms",2)) { total+=n*1e6; s+=2; }
        else if (!strncmp(s,"us",2)) { total+=n*1e3; s+=2; }
        else if (!strncmp(s,"ns",2)) { total+=n; s+=2; }
        else if (*s=='s') { total+=n*1e9; ++s; }
        else if (*s=='m') { total+=n*60e9; ++s; }
        else if (*s=='h') { total+=n*3600e9; ++s; }
        else return false;
        if (total>=0x1p63) return false;
    }
    *ns=(uint64_t)total;
    return true;
}

bool zc_host_parse(host *h, int argc, char **argv, unsigned cpus) {
    h->wait_ms=5000;
    h->watch_mode="auto";
    h->interval=UINT64_C(60000000000);
    h->quiet=UINT64_C(30000000000);
    h->models.selection.threads=h->models.punctuation.threads=cpus<1 ? 1 : cpus>8 ? 8 : cpus;
    h->models.selection.timeout_ms=100;
    h->models.punctuation.timeout_ms=150;
    bool explicit_socket=false, explicit_legacy=false;
    for (int i=1; i<argc; ++i) {
        const char *k=argv[i];
        if (*k!='-') return false;
        k+=k[1]=='-' ? 2 : 1;
        if (!strcmp(k,"h") || !strcmp(k,"help")) {
            h->help=true;
            return false; // 只印用法，不開啟端點或載入資料。
        }
        if (!strcmp(k,"check-data")) { h->check=true; continue; }
        const char *eq=strchr(k,'=');
        size_t n=eq ? (size_t)(eq-k) : strlen(k);
        const char *v=eq ? eq+1 : ++i<argc ? argv[i] : NULL;
        if (!v) return false;
#define ARG(key) (n==sizeof(key)-1 && !memcmp(k,key,n))
        if (ARG("data")) h->data=v;
        else if (ARG("user")) h->user=v;
        else if (ARG("socket")) { h->socket=v; explicit_socket=true; }
        else if (ARG("legacy-socket")) { h->legacy=v; explicit_legacy=true; }
        else if (ARG("neural-worker")) h->models.worker=v;
        else if (ARG("neural-package")) h->models.selection.path=v;
        else if (ARG("punct-package")) h->models.punctuation.path=v;
        else if (ARG("neural-threads") || ARG("punct-threads")) {
            char *end;
            long threads=strtol(v,&end,10);
            if (!*v || *end) return false;
            zc_host_model *m=ARG("neural-threads") ? &h->models.selection : &h->models.punctuation;
            m->threads=threads>0 && threads<=8 ? (unsigned)threads : 0;
        } else if (ARG("neural-timeout") || ARG("punct-timeout")) {
            uint64_t ns;
            if (!duration(v,&ns)) return false;
            zc_host_model *m=ARG("neural-timeout") ? &h->models.selection : &h->models.punctuation;
            m->timeout_ms=ns>500000000 ? 0 : (unsigned)((ns+999999)/1000000);
        } else if (ARG("install-watch")) {
            if (strcmp(v,"auto") && strcmp(v,"on") && strcmp(v,"off")) return false;
            h->watch_mode=v;
        } else if (ARG("install-watch-interval")) {
            if (!duration(v,&h->interval) || !h->interval) return false;
        } else if (ARG("install-watch-idle")) {
            if (!duration(v,&h->quiet)) return false;
        } else if (ARG("idle-exit")) {
            if (!duration(v,&h->idle_ns)) return false;
        } else if (ARG("lock-wait")) {
            uint64_t ns;
            if (!duration(v,&ns)) return false;
            h->wait_ms=ns/1000000;
        } else return false;
#undef ARG
    }
    if (explicit_socket && !explicit_legacy) h->legacy="";
#ifdef ZC_PRODUCT_ZIGEN
    if (!explicit_legacy) h->legacy=""; // 舊連線是靈犀注音早期版本的，字根版從來沒有
#endif
    if (h->legacy && h->socket && !strcmp(h->legacy,h->socket)) h->legacy="";
    return h->data && *h->data && (h->check || (h->user && *h->user && h->socket && *h->socket && h->legacy));
}

int zc_host_check(const host *h) {
    const char *error=NULL;
    zc_data *data=zc_data_open(h->data,&error);
    if (!data) { fprintf(stderr,ZC_PRODUCT_ID "-server: 資料包無法載入 %s\n",error ? error : ""); return 1; }
    bool roots=zc_data_roots_ok(data);
    zc_data_close(data);
    // 字根包有行列、大易時（0.9.9 起）也要開得起來。
    static const char *const kinds[]={"array","dayi"}, *const files[]={"zigen/array.bin","zigen/dayi.bin"};
    for (size_t i=0; roots && i<sizeof(kinds)/sizeof(*kinds); ++i) {
        size_t bytes;
        void *there=zc_pack_read(h->data,files[i],64u<<20,false,&bytes);
        if (!there) continue;
        free(there);
        zc_table_file *t=zc_table_builtin(h->data,kinds[i]);
        roots=t!=NULL;
        zc_table_free(t);
    }
    if (!roots) { fputs(ZC_PRODUCT_ID "-server: 資料包無法載入 zigen\n",stderr); return 1; }
    puts("資料包可載入");
    return 0;
}

#ifdef __linux__
static void committed(void *ctx) {
    ((host *)ctx)->reminder.committed=true;
}
#endif

static void warning(const char *message) {
    fprintf(stderr,ZC_PRODUCT_ID "-server: %s\n",message);
}

zc_service *zc_host_open(host *h, uint64_t pid, uint64_t (*now)(void *), bool (*serving)(void *), const char **error) {
    executable_digest(h);
    zc_service *s=zc_service_open((zc_service_config){
#ifdef ZC_PRODUCT_ZIGEN
        .root_words=true,
#endif
        .data_dir=h->data,.user_file=h->user,.read_settings=true,.warning=warning,.models=models,.wait_ms=h->wait_ms,.serving=serving,
#ifdef _WIN32
        .migrate_settings=zc_adopt_both_shift,
#endif
        .ipc={.host=h,.now=now,.info=info,.save_simplified=save,.pid=pid,
#ifdef __linux__
              .on_commit=committed,
#endif
        }
    },error);
    if (!s) return NULL;
    const zc_settings *cfg=zc_service_settings(s);
    if (cfg->state==ZC_SETTINGS_CORRUPT || cfg->state==ZC_SETTINGS_UNREADABLE)
        fputs(ZC_PRODUCT_ID "-server: 無法讀取設定，使用預設值\n",stderr);
    else if (cfg->read_only) fputs(ZC_PRODUCT_ID "-server: 設定含有不支援的格式，維持唯讀\n",stderr);
    zc_service_flush(s,time(NULL),false);
    return s;
}
