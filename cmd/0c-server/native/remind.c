#define _GNU_SOURCE
#include "remind.h"
#ifdef __linux__
#include "digest.h"
#include "files.h"
#include "product.h"
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <spawn.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

#ifndef ZC_SYSTEM_LIBEXECDIR
#define ZC_SYSTEM_LIBEXECDIR "/usr/libexec/0c"
#endif

bool zc_remind_due(zc_reminder *r, uint64_t now, bool quiet) {
    if (!r->committed || !quiet || now-r->last<UINT64_C(3600000000000)) return false;
    r->committed=false;
    r->last=now;
    return true;
}

static void sha(const void *data, size_t size, char hex[65]) {
    uint8_t sum[32];
    zc_sha256(data,size,sum);
    for (int i=0; i<32; ++i) snprintf(hex+2*i,3,"%02x",(unsigned)sum[i]);
}

static bool regular(const char *path) {
    struct stat st;
    return path && !stat(path,&st) && S_ISREG(st.st_mode);
}

static const char *present(const char *dir, const char *name) {
    char *path=zc_pack_path(dir,name);
    bool found=regular(path);
    free(path);
    return found ? "true" : "false";
}

static int entry(const struct dirent *e) {
    return strcmp(e->d_name,".") && strcmp(e->d_name,"..");
}

static int by_name(const struct dirent **a, const struct dirent **b) {
    return strcmp((*a)->d_name,(*b)->d_name);
}

// 和 internal/models.Store.EngineState 使用相同順序與位元組，包含尚未配對的權重。
static bool changed(const char *root, const char *dictionary, const char *checked) {
    char *weights=zc_pack_path(root,"weights");
    struct dirent **roles=NULL;
    int count=weights ? scandir(weights,&roles,entry,by_name) : -1;
    if (count<=0) { free(roles); free(weights); return false; }
    char *buf=NULL, hash[65];
    size_t bytes=0;
    FILE *out=open_memstream(&buf,&bytes);
    if (out) {
        fprintf(out,"dictionary %s\n",dictionary);
        char *dir=zc_pack_path(root,dictionary);
        const char *names[]={"select","punct"};
        for (int i=0; i<2; ++i) {
            char *role=zc_pack_path(dir,names[i]);
            fprintf(out,"pair %s %s\n",names[i],present(role,"manifest.json"));
            fprintf(out,"native %s %s\n",names[i],present(role,"model.qsel"));
            free(role);
        }
        size_t n;
        void *record=zc_pack_read(dir,"paired.json",SIZE_MAX,false,&n);
        sha(record ? record : "",record ? n : 0,hash);
        fprintf(out,"paired %s\n",hash);
        free(record);
        free(dir);
    }
    for (int i=0; i<count; ++i) {
        const char *name=roles[i]->d_name;
        char *dir=zc_pack_path(weights,name);
        struct dirent **revs=NULL;
        int n=dir ? scandir(dir,&revs,entry,by_name) : -1;
        if (out) fprintf(out,"weights %s %d\n",name,n<0 ? 0 : n);
        for (int j=0; j<n; ++j) {
            if (out) fprintf(out,"revision %s\n",revs[j]->d_name);
            free(revs[j]);
        }
        free(revs);
        free(dir);
        free(roles[i]);
    }
    free(roles);
    free(weights);
    if (!out) return false;
    bool ok=!ferror(out);
    if (fclose(out)) ok=false;
    if (ok) sha(buf,bytes,hash);
    free(buf);
    return ok && (!checked || strcmp(checked,hash));
}

bool zc_remind_check(const char *root, const char *dictionary, time_t now) {
    size_t n;
    void *raw=zc_pack_read(root,"remind.json",1048576,false,&n);
    if (!raw) return true;
    yyjson_doc *doc=yyjson_read(raw,n,0);
    free(raw);
    yyjson_val *obj=yyjson_doc_get_root(doc);
    const char *stopped=yyjson_get_str(yyjson_obj_get(obj,"stopped"));
    const char *next=yyjson_get_str(yyjson_obj_get(obj,"next_at"));
    const char *checked=yyjson_get_str(yyjson_obj_get(obj,"checked"));
    // 0c-update 寫 UTC 整秒。缺檔或讀不懂時由更新器重新判定。
    struct tm when={0};
    char *end=next ? strptime(next,"%Y-%m-%dT%H:%M:%SZ",&when) : NULL;
    bool due=(!stopped || !*stopped) && (!end || *end || now>=timegm(&when));
    bool check=due || changed(root,dictionary,checked);
    yyjson_doc_free(doc);
    return check;
}

static void run(char *path, bool committed) {
    posix_spawn_file_actions_t a;
    if (posix_spawn_file_actions_init(&a)) return;
    posix_spawnattr_t attr;
    if (!posix_spawnattr_init(&attr)) {
        char *args[]={path,"models","remind",committed ? "-committed" : NULL,NULL};
        pid_t pid;
        if (!posix_spawnattr_setflags(&attr,POSIX_SPAWN_SETSID) &&
            !posix_spawn_file_actions_addopen(&a,STDIN_FILENO,"/dev/null",O_RDONLY,0) &&
            !posix_spawn_file_actions_addopen(&a,STDOUT_FILENO,"/dev/null",O_WRONLY,0)) {
            int err=posix_spawn(&pid,path,&a,&attr,args,environ);
            if (err) fprintf(stderr,ZC_PRODUCT_ID "-server: 無法檢查模型 %s\n",strerror(err));
            else while (waitpid(pid,NULL,0)<0 && errno==EINTR) {}
        }
        posix_spawnattr_destroy(&attr);
    }
    posix_spawn_file_actions_destroy(&a);
}

typedef struct {
    char *home;
    char dictionary[65];
    bool committed;
} request;

static void *check(void *arg) {
    request *r=arg;
    char *root=zc_pack_path(r->home,ZC_PRODUCT_LINUX_DATA "/models");
    if (root && zc_remind_check(root,r->dictionary,time(NULL))) {
        char *paths[]={zc_pack_path(r->home,ZC_PRODUCT_LINUX_DATA "/bin/0c-update"),
                       zc_pack_path(r->home,".local/bin/" ZC_PRODUCT_ID "-update"),ZC_SYSTEM_LIBEXECDIR "/" ZC_PRODUCT_ID "-update"};
        for (int i=0; i<3; ++i) {
            if (!regular(paths[i]) || access(paths[i],X_OK)) continue;
            run(paths[i],r->committed);
            break;
        }
        free(paths[0]);
        free(paths[1]);
    }
    free(root);
    free(r->home);
    free(r);
    return NULL;
}

void zc_remind_launch(const char *home, const char *dictionary, bool committed) {
    request *r=malloc(sizeof(*r));
    if (!r) return;
    r->home=strdup(home);
    memcpy(r->dictionary,dictionary,sizeof(r->dictionary));
    r->committed=committed;
    pthread_t thread;
    if (r->home && !pthread_create(&thread,NULL,check,r)) pthread_detach(thread);
    else { free(r->home); free(r); }
}
#endif
