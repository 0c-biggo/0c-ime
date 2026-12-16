#define _POSIX_C_SOURCE 200809L
#include "models.h"
#include "files.h"
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include "win_path.h"
#define WORKER "0c-neural.exe"
#else
#include <sys/stat.h>
#define WORKER "0c-neural"
#endif

static char *sibling(const char *path, const char *name) {
    if (!path || !*path) return NULL;
    char *dir=malloc(strlen(path)+1);
    if (!dir) return NULL;
    strcpy(dir,path);
#ifdef _WIN32
    for (char *p=dir; *p; ++p) if (*p=='\\') *p='/';
#endif
    size_t n=strlen(dir);
    while (n>1 && dir[n-1]=='/') dir[--n]=0;
    char *sep=strrchr(dir,'/');
    if (sep) dir[sep==dir ? 1 : (size_t)(sep-dir)]=0;
    char *out=zc_pack_path(sep ? dir : ".",name);
    free(dir);
    return out;
}

static bool regular(const char *path) {
#ifdef _WIN32
    wchar_t *name=path ? zc_wide(path) : NULL;
    DWORD attr=name ? GetFileAttributesW(name) : INVALID_FILE_ATTRIBUTES;
    free(name);
    return attr!=INVALID_FILE_ATTRIBUTES && !(attr&FILE_ATTRIBUTE_DIRECTORY);
#else
    struct stat st;
    return path && !stat(path,&st) && S_ISREG(st.st_mode);
#endif
}

static char *find_package(const char *dir, const char *name) {
    char *path=zc_pack_path(dir,name), *file=zc_pack_path(path,"manifest.json");
    if (!regular(file)) { free(path); path=NULL; }
    free(file);
    return path;
}

static size_t score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    zc_host_model *m=host;
    zc_worker *w=zc_supervisor_begin(m->supervisor,m->timeout_ms);
    return w ? zc_worker_score(w,packed,bytes,scores,rows) : 0;
}

static bool begin(void *host) {
    zc_host_model *m=host;
    m->current=zc_supervisor_begin(m->supervisor,m->timeout_ms);
    return m->current!=NULL;
}

static bool punctuate(void *host, const int64_t *ids, size_t n, float *probs) {
    zc_host_model *m=host;
    return zc_worker_punct(m->current,ids,n,probs);
}

static bool open_model(zc_host_model *m, bool enabled, const char *bundled, const char *personal,
                       const char *exe, const uint8_t *digest) {
    const char *name=digest ? "select" : "punct";
    m->startup=enabled && !m->path ? "not_installed" : "disabled_by_setting";
    char *found=NULL;
    if (!m->path && enabled) {
        found=find_package(bundled,name);
        if (found) m->source="bundled";
        else if ((found=find_package(personal,name))) m->source="user";
    }
    const char *path=m->path ? m->path : found;
    if (!path || !*path) return false;
    m->startup="startup_fallback";
    if (m->timeout_ms && m->timeout_ms<=(digest ? 100u : 500u) && m->threads>=1 && m->threads<=8)
        m->package=zc_package_prepare(path,digest);
    free(found);
    if (!m->package) return false;
    zc_worker_config cfg=zc_package_worker(m->package,exe,m->threads);
    m->supervisor=zc_supervisor_new(&cfg,NULL);
    if (!m->supervisor) return false;
    m->startup="enabled";
    return true;
}

void zc_models_open(zc_models *m, const char *data, const char *user, const char *executable,
                    const uint8_t digest[32], const zc_settings *settings, zc_options *options) {
    char *bundled=sibling(data,"neural"), *models=sibling(user,"models");
    for (size_t i=0; i<32; ++i) snprintf(m->dictionary+2*i,3,"%02x",(unsigned)digest[i]);
    char *personal=zc_pack_path(models,m->dictionary);
    char *worker=zc_pack_path(bundled,WORKER), *system=sibling(executable,WORKER);
    const char *exe=worker;
    if (m->worker) { exe=m->worker; m->worker_source="custom"; }
    else if (regular(worker)) m->worker_source="bundled";
    else if (regular(system)) { exe=system; m->worker_source="system"; }
    else m->worker_source="missing";
    if (open_model(&m->selection,settings->neural,bundled,personal,exe,digest)) {
        if (m->selection.source && !strcmp(m->worker_source,"missing")) m->selection.startup="runtime_missing";
        m->rank=*zc_package_select(m->selection.package);
        m->rank.model.host=&m->selection;
        m->rank.model.score=score;
        options->rerank=&m->rank;
    }
    if (open_model(&m->punctuation,settings->punctuation,bundled,personal,exe,NULL)) {
        m->punct=*zc_package_punct(m->punctuation.package);
        m->punct.host=&m->punctuation;
        m->punct.begin=begin;
        m->punct.score=punctuate;
        options->punct=&m->punct;
    }
    if (settings->neural) m->bundled_selection=m->selection.source && !strcmp(m->selection.source,"bundled");
    else {
        char *path=find_package(bundled,"select");
        m->bundled_selection=path!=NULL;
        free(path);
    }
    free(worker);
    free(system);
    free(bundled);
    free(personal);
    free(models);
}

static bool status(zc_host_model *m, zc_ipc_info *out, const char *source, const char *state, const char *reason) {
    static const char *const names[]={
        [ZC_LOADING]="loading", [ZC_READY]="ready", [ZC_FALLBACK]="fallback", [ZC_RUNTIME_MISSING]="runtime_missing"
    };
    const char *value=m->startup, *why=NULL;
    if (m->supervisor) {
        zc_worker_state s=zc_supervisor_state(m->supervisor);
        value=names[s];
        if (s==ZC_FALLBACK) why=zc_supervisor_reason(m->supervisor);
    } else if (!strcmp(value,"startup_fallback")) value="fallback";
    return (!m->source || zc_ipc_info_set(out,source,m->source)) &&
        zc_ipc_info_set(out,state,value) && (!why || zc_ipc_info_set(out,reason,why));
}

bool zc_models_info(zc_models *m, zc_ipc_info *out) {
    return zc_ipc_info_set(out,"neural_worker",m->worker_source) &&
        zc_ipc_info_set(out,"neural_startup_state",m->selection.startup) &&
        zc_ipc_info_set(out,"punctuation",m->punctuation.supervisor ? "true" : "false") &&
        status(&m->selection,out,"selection_source","selection_state","selection_reason") &&
        status(&m->punctuation,out,"punctuation_source","punctuation_state","punctuation_reason");
}

void zc_models_close(zc_models *m) {
    zc_supervisor_free(m->selection.supervisor);
    zc_supervisor_free(m->punctuation.supervisor);
    zc_package_free(m->selection.package);
    zc_package_free(m->punctuation.package);
}
