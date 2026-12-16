// 0c-neural 的共用框架、握手與逾時策略。協定見 platforms/neural/qsel/worker.c。
#include "launch.h"
#include "package.h"
#include "transport.h"
#include "binfmt.h"
#include <limits.h>
#include <math.h>
#include <stdlib.h>

enum { REQUEST_MAX=16<<20, REPLY_MAX=4<<20, INPUT_ERROR=3, LATE_MAX=2, SLOW_LIMIT=8 };
struct zc_worker {
    zc_process *process;
    int64_t (*clock_ms)(void);
    int64_t *retry_at;
    bool punct, timed_out;
    uint32_t seq;
    unsigned missed, late;
    int64_t deadline, sent[LATE_MAX];
    // 部分寫入、部分回覆都要跨呼叫保留，避免下一個請求接在半個框架裡。
    uint8_t *out, *in;
    size_t written, size, received, capacity;
};

void zc_worker_begin(zc_worker *w, unsigned ms) {
    zc_worker_begin_ns(w,(int64_t)ms*1000000);
}

void zc_worker_begin_ns(zc_worker *w, int64_t ns) {
    if (w) w->deadline=zc_monotonic_ns()+ns;
}

bool zc_worker_timed_out(const zc_worker *w) {
    return w && w->timed_out;
}

void zc_watch_worker(zc_worker *w, int64_t (*clock_ms)(void), int64_t *retry_at) {
    w->clock_ms=clock_ms;
    w->retry_at=retry_at;
}

static void stop(zc_worker *w) {
    if (!w->process) return;
    if (w->retry_at) *w->retry_at=w->clock_ms()+3000;
    zc_process_close(w->process);
    w->process=NULL;
}

void zc_worker_close(zc_worker *w) {
    if (!w) return;
    stop(w);
    free(w->out);
    free(w->in);
    free(w);
}

bool zc_worker_dead(const zc_worker *w) {
    return !w || !w->process || zc_process_dead(w->process);
}

// 只讀完整一框。沒有回覆時同步推進未傳完的請求。0 代表目前無資料或時限已到。
static int receive(zc_worker *w, bool wait, const atomic_bool *cancel) {
    for (;;) {
        if (cancel && atomic_load(cancel)) return -1;
        if (wait && zc_monotonic_ns()>=w->deadline) return 0;
        size_t need=4;
        if (w->received>=4) {
            uint32_t len=u32(w->in);
            if (len>REPLY_MAX) return -1;
            need+=len;
        }
        if (need>w->capacity) {
            uint8_t *p=realloc(w->in,need);
            if (!p) return -1;
            w->in=p;
            w->capacity=need;
        }
        if (w->received==need) {
            w->received=0;
            return 1;
        }
        int64_t left=w->deadline-zc_monotonic_ns();
        int64_t ms=wait && left>0 ? (left+999999)/1000000 : 0;
        if (cancel && ms>50) ms=50;
        int ready=zc_process_io(w->process,w->in,need,&w->received,w->out,w->size,&w->written,
                                ms>INT_MAX ? INT_MAX : (int)ms);
        if (ready<0 || (!ready && !cancel)) return ready;
    }
}

zc_worker *zc_worker_open(const zc_worker_config *c) {
    const char *reason;
    return zc_launch(c,NULL,&reason);
}

zc_worker *zc_launch(const zc_worker_config *c, const atomic_bool *cancel, const char **reason) {
    *reason="failed";
    if (!c || !c->exe || !c->model || c->threads<1 || c->threads>8) return NULL;
    zc_worker_config verified=*c;
    if (verified.verify_model && !zc_package_verify(&verified)) return NULL;
    if (cancel && atomic_load(cancel)) return NULL;
    c=&verified;
    zc_worker *w=calloc(1,sizeof(*w));
    if (!w) return NULL;
    bool missing=false;
    w->process=zc_process_start(c,&missing);
    if (!w->process) {
        if (missing) *reason="runtime_missing";
        free(w);
        return NULL;
    }
    w->punct=c->punctuation;
    zc_worker_begin(w,10000);
    int ready=receive(w,true,cancel);
    if (ready!=1 || u32(w->in)!=88 || memcmp(w->in+4,"0CNEURAL",8) ||
        u32(w->in+12)!=1 || u32(w->in+16)!=w->punct ||
        u32(w->in+20)!=(w->punct ? ZC_PUNCT_CLASSES : 0) ||
        memcmp(w->in+28,c->data_sha,32) || memcmp(w->in+60,c->source_sha,32)) {
        // 部分 posix_spawn 實作會成功建立子程序，exec 失敗時才以 127 離開。
        // 握手失敗後只查執行檔，不能把缺少 model.qsel 判成缺少執行檔。
        if (zc_executable_missing(c->exe)) *reason="runtime_missing";
        else if (!ready) *reason="timeout";
        zc_worker_close(w);
        return NULL;
    }
    *reason=NULL;
    w->deadline=0;
    return w;
}

static void store32(uint8_t *dst, uint32_t value) {
    for (unsigned i=0; i<4; ++i) dst[i]=(uint8_t)(value>>(8*i));
}

static bool discard(zc_worker *w, uint32_t next) {
    if (u32(w->in)<5 || u32(w->in+4)!=next-w->late ||
        (w->in[8]!=0 && w->in[8]!=INPUT_ERROR)) return false;
    --w->late;
    if (w->late) w->sent[0]=w->sent[1];
    return true;
}

// 逾時不讓舊回覆進入新請求。超過兩秒未回或連續八次逾時就結束該程序。
static bool call(zc_worker *w, const void *body, size_t bytes, size_t rows, float *out) {
    w->timed_out=false;
    if (zc_worker_dead(w) || !body || !out || bytes>REQUEST_MAX-5) return false;
    if (zc_monotonic_ns()>=w->deadline) { w->timed_out=true; return false; }
    while (w->late) {
        int rc=receive(w,false,NULL);
        if (rc<0) goto failed;
        if (rc==0) {
            if (zc_monotonic_ns()-w->sent[0]>2000000000) goto failed;
            break;
        }
        if (!discard(w,w->seq+1)) goto failed;
    }
    if (w->late==LATE_MAX) goto timeout;
    size_t left=w->size-w->written;
    if (left) memmove(w->out,w->out+w->written,left);
    w->written=0;
    w->size=left;
    uint8_t *buf=realloc(w->out,left+9+bytes);
    if (!buf) return false;
    w->out=buf;
    w->size+=9+bytes;
    store32(buf+left,(uint32_t)bytes+5);
    store32(buf+left+4,++w->seq);
    buf[left+8]=w->punct ? 2 : 1;
    memcpy(buf+left+9,body,bytes);
    int64_t sent=zc_monotonic_ns();
    for (;;) {
        int rc=receive(w,true,NULL);
        if (rc<0) goto failed;
        if (!rc) {
            w->sent[w->late++]=sent;
            goto timeout;
        }
        if (!w->late) break;
        if (!discard(w,w->seq)) goto failed;
    }
    if (u32(w->in)<5 || u32(w->in+4)!=w->seq) goto failed;
    w->missed=0;
    if (w->in[8]==INPUT_ERROR) return false;
    size_t count=w->punct ? rows*ZC_PUNCT_CLASSES : rows;
    size_t header=w->punct ? 13 : 9;
    if (w->in[8] || u32(w->in)!=header+4*count || u32(w->in+9)!=rows ||
        (w->punct && u32(w->in+13)!=ZC_PUNCT_CLASSES)) goto failed;
    for (size_t i=0; i<count; ++i) {
        out[i]=f32(w->in+4+header+4*i);
        if (!isfinite(out[i])) goto failed;
    }
    return true;
timeout:
    w->timed_out=true;
    if (++w->missed<SLOW_LIMIT) return false;
failed:
    stop(w);
    return false;
}

size_t zc_worker_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows) {
    zc_worker *w=host;
    if (!w || w->punct || !rows || rows>2*ZC_SEQ_CANDIDATES) return 0;
    return call(w,packed,bytes,rows,scores) ? rows : 0;
}

bool zc_worker_punct(void *host, const int64_t *ids, size_t n, float *probs) {
    zc_worker *w=host;
    if (!w || !w->punct || !ids || !n || n>ZC_PUNCT_WINDOW+2) return false;
    uint8_t body[4+8*(ZC_PUNCT_WINDOW+2)];
    store32(body,(uint32_t)n);
    for (size_t i=0; i<n; ++i) {
        store32(body+4+8*i,(uint32_t)ids[i]);
        store32(body+8+8*i,(uint32_t)((uint64_t)ids[i]>>32));
    }
    return call(w,body,4+8*n,n,probs);
}
