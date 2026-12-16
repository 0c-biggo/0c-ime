#define _POSIX_C_SOURCE 200809L
#include "supervisor.h"
#include "launch.h"

#include "transport.h"
#ifdef _WIN32
#include "win_path.h"
#include <process.h>
#else
#include <pthread.h>
#endif
#include <stdlib.h>
#include <string.h>
#include <time.h>

enum { HOUR_MS=3600000, MAX_RESTARTS=30 };

struct zc_supervisor {
    zc_worker_config cfg;
    int64_t (*clock_ms)(void);
#ifdef _WIN32
    HANDLE thread;
#else
    pthread_t thread;
#endif
    atomic_bool loading, cancel;
    bool joinable;
    const char *reason;
    zc_worker *worker;
    int64_t retry_at, window, restarts[MAX_RESTARTS];
    size_t count;
};

static int64_t monotonic_ms(void) {
    return zc_monotonic_ns()/1000000;
}

#ifdef _WIN32
static unsigned __stdcall launch(void *arg) {
#else
static void *launch(void *arg) {
#endif
    zc_supervisor *s=arg;
    s->worker=zc_launch(&s->cfg,&s->cancel,&s->reason);
    if (s->worker) zc_watch_worker(s->worker,s->clock_ms,&s->retry_at);
    else s->retry_at=s->clock_ms()+(!strcmp(s->reason,"runtime_missing") ? 600000 : 3000);
    atomic_store(&s->loading,false);
    return 0;
}

static void join(zc_supervisor *s) {
    if (!s->joinable) return;
#ifdef _WIN32
    WaitForSingleObject(s->thread,INFINITE);
    CloseHandle(s->thread);
#else
    pthread_join(s->thread,NULL);
#endif
    s->joinable=false;
}

static void start(zc_supervisor *s) {
    atomic_store(&s->loading,true);
#ifdef _WIN32
    s->thread=(HANDLE)_beginthreadex(NULL,0,launch,s,0,NULL);
    if (s->thread) {
#else
    if (!pthread_create(&s->thread,NULL,launch,s)) {
#endif
        s->joinable=true;
        return;
    }
    s->reason="failed";
    s->retry_at=s->clock_ms()+3000;
    atomic_store(&s->loading,false);
}

zc_supervisor *zc_supervisor_new(const zc_worker_config *cfg, int64_t (*clock_ms)(void)) {
    if (!cfg || !cfg->exe || !cfg->model || cfg->threads<1 || cfg->threads>8) return NULL;
    zc_supervisor *s=calloc(1,sizeof(*s));
    if (!s) return NULL;
    s->cfg=*cfg;
#ifdef _WIN32
    s->cfg.exe=_strdup(cfg->exe);
    s->cfg.model=_strdup(cfg->model);
#else
    s->cfg.exe=strdup(cfg->exe);
    s->cfg.model=strdup(cfg->model);
#endif
    atomic_init(&s->loading,false);
    atomic_init(&s->cancel,false);
    if (!s->cfg.exe || !s->cfg.model) { zc_supervisor_free(s); return NULL; }
    s->clock_ms=clock_ms ? clock_ms : monotonic_ms;
    start(s);
    return s;
}

void zc_supervisor_free(zc_supervisor *s) {
    if (!s) return;
    atomic_store(&s->cancel,true);
    join(s);
    zc_worker_close(s->worker);
    free((void *)s->cfg.exe);
    free((void *)s->cfg.model);
    free(s);
}

zc_worker_state zc_supervisor_state(zc_supervisor *s) {
    if (!s) return ZC_FALLBACK;
    if (atomic_load(&s->loading)) return ZC_LOADING;
    join(s);
    if (s->worker) {
        if (!zc_worker_dead(s->worker)) return ZC_READY;
        zc_worker_close(s->worker);
        s->worker=NULL;
    }
    return s->reason && !strcmp(s->reason,"runtime_missing") ? ZC_RUNTIME_MISSING : ZC_FALLBACK;
}

const char *zc_supervisor_reason(zc_supervisor *s) {
    if (!s || atomic_load(&s->loading)) return NULL;
    return s->reason;
}

// 選字照 Supervisor 的固定一小時窗口，補標點照 PunctWorker 的最近一小時紀錄。
static bool retry(zc_supervisor *s, int64_t now) {
    if (now<s->retry_at) return false;
    if (s->cfg.punctuation) {
        size_t kept=0;
        for (size_t i=0; i<s->count; ++i)
            if (now-s->restarts[i]<HOUR_MS) s->restarts[kept++]=s->restarts[i];
        s->count=kept;
    } else if (!s->count || now-s->window>=HOUR_MS) {
        s->window=now;
        s->count=0;
    }
    if (s->count==MAX_RESTARTS) return false;
    s->restarts[s->count++]=now;
    return true;
}

bool zc_supervisor_wait(zc_supervisor *s) {
    if (!s) return false;
    join(s);
    return zc_supervisor_state(s)==ZC_READY;
}

zc_worker *zc_supervisor_begin(zc_supervisor *s, unsigned timeout_ms) {
    return zc_supervisor_begin_ns(s,(int64_t)timeout_ms*1000000);
}

zc_worker *zc_supervisor_begin_ns(zc_supervisor *s, int64_t timeout_ns) {
    if (!s) return NULL;
    zc_worker_state state=zc_supervisor_state(s);
    if (state==ZC_READY) {
        zc_worker_begin_ns(s->worker,timeout_ns);
        return s->worker;
    }
    if (state!=ZC_LOADING && retry(s,s->clock_ms())) start(s);
    return NULL;
}
