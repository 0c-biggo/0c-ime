/* qsel: see qsel.h and README.md.
 *
 * 桌面（qsel v2）另外跑 fp32 權重的選字模型與補標點的雙向 encoder：線性層照 fp32 乘加，
 * 不量化；x86 另編一份 AVX2＋FMA 版本，由 qsel_dispatch.c 依 CPU 選用（見 README）。
 *
 * Numerics follow model.onnx under onnxruntime's CPU provider with fp32 compute
 * (MatMulNBits accuracy_level 1): every 4-bit weight is dequantized as
 * (q - 8) * scale and multiplied in fp32; GELU (erf), softmax and the log softmax
 * are fp32 as well (on arm64 with vector exp and erf of libm's accuracy class).
 * LayerNorm statistics and the final sum of each score are taken in double.
 * Otherwise only summation order differs. Masked attention entries, which
 * onnxruntime adds as float32-lowest and which then contribute exactly zero, are
 * skipped. Against a float64 evaluation of the graph (qsel_reference.py) this
 * stays several times closer than onnxruntime does.
 */
#if defined(__linux__) || defined(__ANDROID__)
#define _GNU_SOURCE
#endif
#ifdef QSEL_VARIANT /* qsel_dispatch.c 依 CPU 選一份；名稱見 qsel_variant.h */
#include "qsel_variant.h"
#endif
#include "qsel.h"

#include <errno.h>
#include <math.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include "qsel_win.h" /* pthreads 與 mmap 的 Win32 版本 */
#else
#include <fcntl.h>
#include <pthread.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

#if defined(__aarch64__)
#include <arm_neon.h>
#define QSEL_NEON 1
#else
#define QSEL_NEON 0
#endif

/* x86：以 -mavx2 -mfma（MSVC 為 /arch:AVX2，同時開放 FMA）編譯的那一份用 AVX2 的核心；其他照一般 C（SSE2）。 */
#if !QSEL_NEON && defined(__AVX2__) && (defined(__FMA__) || defined(_MSC_VER))
#include <immintrin.h>
#ifdef _MSC_VER
#include <intrin.h>
#else
#include <cpuid.h>
#endif
#define QSEL_AVX2 1
#else
#define QSEL_AVX2 0
#endif

/* x86-64 無 AVX2 的那一份：SSE2 是 x86-64 基線，輸出表的 int16 點積用 _mm_madd_epi16 */
#if !QSEL_NEON && !QSEL_AVX2 && (defined(__SSE2__) || defined(_M_X64))
#include <emmintrin.h>
#define QSEL_SSE2 1
#else
#define QSEL_SSE2 0
#endif

/* -DQSEL_ACCELERATE (Apple): the matrix products go to Accelerate's cblas_sgemm on
 * dequantized panels of ACC_NT rows instead of the kernel below. */
#ifdef QSEL_ACCELERATE
#include <Accelerate/Accelerate.h>
#define ACC_NT 32
#else
#define ACC_NT 8
#endif

#if defined(__BYTE_ORDER__) && __BYTE_ORDER__ != __ORDER_LITTLE_ENDIAN__
#error "qsel files are little-endian"
#endif

/* ---- file format (see qsel_convert.py) ---- */

#define QSEL_VERSION 3 /* 1：手機的 q4 選字模型；2：另記模型種類（offset 20），權重可為 fp32；3：選配的精簡檔（層內線性層 binary16、詞表輸出層 int16） */
#define HDR_FIXED 424
#define HDR_ENTRY 32
#define MAX_LAYERS 32
#define MAX_TENSORS (16 + MAX_LAYERS * 16)

enum { DT_F32 = 1, DT_Q4B16 = 2, DT_I64 = 3, DT_F16 = 4, DT_I16ROW = 5 }; /* 4、5 只出現在 v3 */
enum {
    S_EMB_NORM, S_FINAL_NORM, S_HEAD_DENSE, S_HEAD_NORM, S_DEC_EMB, S_BASE_EMB, S_TONE_EMB,
    S_TYPE_EMB, S_OUT_IDS, S_OUT_BIAS, S_OUT_Q, S_OUT_S,
    /* 補標點的分類頭：Linear(D, D)＋GELU＋Linear(D, classes)，各有 bias */
    S_CLS1_W = 12, S_CLS1_B, S_CLS2_W, S_CLS2_B,
    S_LAYER0 = 16, S_LAYER_STRIDE = 16,
};
enum {
    L_ATTN_NORM, L_MLP_NORM, L_Q_Q, L_Q_S, L_K_Q, L_K_S, L_V_Q, L_V_S, L_O_Q, L_O_S,
    L_UP_Q, L_UP_S, L_DOWN_Q, L_DOWN_S,
};

/* ---- limits of one call ---- */

#define MAX_L 4096
#define MAX_TARGETS (1 << 20)

/* ---- tiling ---- */

#define NT 8         /* weight rows dequantized at a time (one panel) */
#define MLP_ROWS 96  /* at most this many rows of the MLP at a time (in even chunks) */
#define ATT_ROWS 16  /* query rows per attention task */
#define VCHUNK 256   /* vocabulary rows per output task (fixed, so results do not depend on threads) */

/* 線性層的權重 [n][k]：4-bit 區塊（q、s）或 fp32（f，桌面）。兩種的列都是連續的 k 個元素。 */
typedef struct {
    const uint8_t *q; /* [n][k/16][8]: element 2j of a block is the low nibble of byte j */
    const float *s;   /* [n][k/16] */
    const float *f;   /* fp32 [n][k]；有 f 時 q、s 為 NULL */
    int n, k;
    const uint16_t *h; /* binary16 [n][k]（v3）；有 h 時 q、s、f 為 NULL */
} q4mat;

typedef struct {
    const float *attn_norm, *mlp_norm; /* attn_norm is NULL in layer 0 */
    q4mat wq, wk, wv, wo, up, down;
} layer_t;

typedef void (*task_fn)(void *ctx, int task, int thread);

struct qsel_model {
    uint8_t *map;
    size_t map_len;
    uint8_t *dmap; /* separate data mapping, or NULL */
    size_t dmap_len;
    const uint8_t *data;
    size_t data_len;

    int kind; /* QSEL_SELECT 或 QSEL_PUNCT */
    int D, layers, heads, hd, inter, vocab, n_bases, n_tones, n_types, n_out, reading_type;
    float eps, scale, inv_freq[64];
    const float *emb_norm, *final_norm, *head_dense, *head_norm, *dec_emb, *base_emb, *tone_emb,
        *type_emb, *out_bias;
    /* v3 精簡檔：輸入嵌入與輸出層共用一張 int16 表 q[vocab][D]＋每列 fp32 縮放（值＝q·scale）；dec_emb 為 NULL */
    const int16_t *tab_q;
    const float *tab_sc;
    const int64_t *out_ids;
    q4mat out;
    /* 補標點：分類頭（n_cls 類） */
    int n_cls;
    q4mat cls1, cls2;
    const float *cls1_b, *cls2_b;
    layer_t layer[MAX_LAYERS];

    /* threads */
    int threads;
    pthread_t *th;
    pthread_mutex_t mu;
    pthread_cond_t go, done;
    unsigned gen;
    int stop, started;
    task_fn fn;
    void *ctx;
    int ntasks;
    /* claim 的高 32 位是這一輪的 gen、低 32 位是下一個工作；pending 是還沒做完的工作數。 */
    _Atomic uint64_t claim;
    atomic_int pending;
    pthread_mutex_t call;

    /* 前綴快取（qsel_set_prefix_cache），由 call 保護：上一次呼叫前 pc_rows 列每一層的
     * key、value（轉過位置之後），以及算出它們的輸入。pc_kv 是 [pc_alloc][layers][2][D]
     * （以列為主，長大時原有的列不動）；pc_tok [pc_rows][5]；pc_mask [pc_rows][pc_rows]；
     * pc_reach [pc_rows] 是那次呼叫每一列看到的最後一欄（全部欄，不只 pc_rows 以內）。 */
    int pc_max, pc_rows, pc_alloc, pc_reused;
    float *pc_kv;
    int64_t *pc_tok;
    uint8_t *pc_mask;
    int32_t *pc_reach;
};

const char *qsel_strerror(int code) {
    switch (code) {
    case QSEL_OK: return "ok";
    case QSEL_EIO: return "cannot open or map the model file";
    case QSEL_EFORMAT: return "not a qsel model this runtime knows";
    case QSEL_EINPUT: return "inputs out of range or inconsistent";
    case QSEL_ENOMEM: return "out of memory";
    case QSEL_ETHREAD: return "cannot start threads";
    }
    return "unknown error";
}

/* ---- thread pool ---- */

/* 領一個這一輪（gen）的工作；這一輪的工作領完了、或已經是下一輪時回傳 -1。 */
static int claim_task(qsel_model *m, unsigned gen, int n) {
    uint64_t c = atomic_load(&m->claim);
    for (;;) {
        if ((unsigned)(c >> 32) != gen || (int)(uint32_t)c >= n) return -1;
        if (atomic_compare_exchange_weak(&m->claim, &c, c + 1)) return (int)(uint32_t)c;
    }
}

/* 做完一個工作；最後一個叫醒等著的 run()。 */
static void finish_task(qsel_model *m) {
    if (atomic_fetch_sub(&m->pending, 1) == 1) {
        pthread_mutex_lock(&m->mu);
        pthread_cond_signal(&m->done);
        pthread_mutex_unlock(&m->mu);
    }
}

/* run() 只等工作做完，不等每個執行緒報到：CPU 被別的程式占滿時，沒被排到的執行緒不會拖住這一輪
 * （它晚醒來時這一輪的工作已經領完，claim 的 gen 也對不上，什麼都不做）。fn、ctx 只在這一輪的工作
 * 還沒做完時讀：領得到工作就表示 run() 還在等。 */
static void *worker(void *arg) {
    qsel_model *m = arg;
    int id;
    pthread_mutex_lock(&m->mu);
    id = ++m->started;
    unsigned seen = 0; /* gen starts at 0; a job started before this thread ran is still picked up */
    for (;;) {
        while (m->gen == seen && !m->stop) pthread_cond_wait(&m->go, &m->mu);
        if (m->stop) break;
        seen = m->gen;
        task_fn fn = m->fn;
        void *ctx = m->ctx;
        int n = m->ntasks;
        pthread_mutex_unlock(&m->mu);
        for (int t; (t = claim_task(m, seen, n)) >= 0;) {
            fn(ctx, t, id);
            finish_task(m);
        }
        pthread_mutex_lock(&m->mu);
    }
    pthread_mutex_unlock(&m->mu);
    return NULL;
}

static void run(qsel_model *m, task_fn fn, void *ctx, int ntasks) {
    if (m->threads <= 1 || ntasks <= 1) {
        for (int t = 0; t < ntasks; t++) fn(ctx, t, 0);
        return;
    }
    pthread_mutex_lock(&m->mu);
    m->fn = fn;
    m->ctx = ctx;
    m->ntasks = ntasks;
    m->gen++;
    atomic_store(&m->pending, ntasks);
    atomic_store(&m->claim, (uint64_t)m->gen << 32);
    unsigned gen = m->gen;
    pthread_cond_broadcast(&m->go);
    pthread_mutex_unlock(&m->mu);
    for (int t; (t = claim_task(m, gen, ntasks)) >= 0;) {
        fn(ctx, t, 0);
        finish_task(m);
    }
    pthread_mutex_lock(&m->mu);
    while (atomic_load(&m->pending) > 0) pthread_cond_wait(&m->done, &m->mu);
    pthread_mutex_unlock(&m->mu);
}

/* ---- loading ---- */

static uint32_t crc32(const uint8_t *p, size_t n) {
    uint32_t c = 0xffffffffu;
    for (size_t i = 0; i < n; i++) {
        c ^= p[i];
        for (int k = 0; k < 8; k++) c = (c >> 1) ^ (0xedb88320u & (0u - (c & 1)));
    }
    return ~c;
}

static uint32_t rd32(const uint8_t *p) { uint32_t v; memcpy(&v, p, 4); return v; }
static uint64_t rd64(const uint8_t *p) { uint64_t v; memcpy(&v, p, 8); return v; }

#ifdef _WIN32
static int map_file(const char *path, uint8_t **out, size_t *len) {
    void *p = qsel_map_readonly(path, len);
    if (!p) return QSEL_EIO;
    *out = p;
    return QSEL_OK;
}
#define munmap qsel_unmap
#else
static int map_file(const char *path, uint8_t **out, size_t *len) {
    int fd = open(path, O_RDONLY | O_CLOEXEC);
    if (fd < 0) return QSEL_EIO;
    struct stat st;
    if (fstat(fd, &st) != 0 || st.st_size <= 0) {
        int e = errno;
        close(fd);
        errno = e;
        return QSEL_EIO;
    }
    /* 32 位元平台：off_t 可能是 64 位元（_FILE_OFFSET_BITS=64），size_t 只有 32 位元，轉型會截斷成只映射前段 */
    if ((uintmax_t)st.st_size > SIZE_MAX) {
        close(fd);
        errno = EFBIG;
        return QSEL_EIO;
    }
    void *p = mmap(NULL, (size_t)st.st_size, PROT_READ, MAP_SHARED, fd, 0);
    int e = errno;
    close(fd);
    if (p == MAP_FAILED) {
        errno = e;
        return QSEL_EIO;
    }
    *out = p;
    *len = (size_t)st.st_size;
    return QSEL_OK;
}
#endif

typedef struct {
    int present, dtype;
    uint32_t rows, cols;
    const uint8_t *ptr;
} entry_t;

static int get(const entry_t *e, int slot, int dtype, uint32_t rows, uint32_t cols, const void **out) {
    if (!e[slot].present || e[slot].dtype != dtype || e[slot].rows != rows || e[slot].cols != cols) return 0;
    *out = e[slot].ptr;
    return 1;
}

/* 線性層：v1 一定是 4-bit（qslot 與 qslot+1 的 scale）；v2 也可以是 fp32 [n][k]（只用 qslot）。
 * k 必須是 32 的倍數（4-bit 一次還原兩個區塊；fp32 的核心一次讀 4 個 k）。 */
static int get_q4(const entry_t *e, int qslot, int n, int k, q4mat *w) {
    const void *q, *s;
    memset(w, 0, sizeof *w);
    if (k % 32) return 0;
    if (e[qslot].present && e[qslot].dtype == DT_F32) {
        if (!get(e, qslot, DT_F32, n, k, &q) || e[qslot + 1].present) return 0;
        w->f = q;
    } else if (e[qslot].present && e[qslot].dtype == DT_F16) {
        if (!get(e, qslot, DT_F16, n, k, &q) || e[qslot + 1].present) return 0;
        w->h = q;
    } else {
        if (!get(e, qslot, DT_Q4B16, n, k, &q) || !get(e, qslot + 1, DT_F32, n, k / 16, &s)) return 0;
        w->q = q;
        w->s = s;
    }
    w->n = n;
    w->k = k;
    return 1;
}

static int parse(qsel_model *m) {
    const uint8_t *h = m->map;
    uint32_t version = m->map_len < HDR_FIXED ? 0 : rd32(h + 8);
    if (m->map_len < HDR_FIXED || memcmp(h, "0CQSEL1\0", 8) != 0 || version < 1 || version > QSEL_VERSION)
        return QSEL_EFORMAT;
    m->kind = version == 1 ? QSEL_SELECT : (int)rd32(h + 20);
    if (m->kind != QSEL_SELECT && m->kind != QSEL_PUNCT) return QSEL_EFORMAT;
    uint32_t hbytes = rd32(h + 12);
    if (hbytes < HDR_FIXED || hbytes > m->map_len) return QSEL_EFORMAT;
    /* Bound the CRC scratch allocation by the format, even for large mapped files. */
    uint32_t nt = rd32(h + 416);
    if (nt > MAX_TENSORS || (uint64_t)HDR_FIXED + (uint64_t)nt * HDR_ENTRY != hbytes) return QSEL_EFORMAT;
    {
        uint8_t *copy = malloc(hbytes);
        if (!copy) return QSEL_ENOMEM;
        memcpy(copy, h, hbytes);
        memset(copy + 16, 0, 4);
        uint32_t c = crc32(copy, hbytes);
        free(copy);
        if (c != rd32(h + 16)) return QSEL_EFORMAT;
    }
    uint64_t doff = rd64(h + 24), dlen = rd64(h + 32);
    if (m->dmap) {
        if (doff != 0 || dlen != m->dmap_len) return QSEL_EFORMAT;
        m->data = m->dmap;
    } else {
        if (doff < hbytes || doff % 4096 || doff > m->map_len || m->map_len - doff != dlen) return QSEL_EFORMAT;
        m->data = m->map + doff;
    }
    m->data_len = (size_t)dlen;
    const uint8_t *c = h + 104;
    m->D = (int)rd32(c + 0);
    m->layers = (int)rd32(c + 4);
    m->heads = (int)rd32(c + 8);
    m->hd = (int)rd32(c + 12);
    m->inter = (int)rd32(c + 16);
    m->vocab = (int)rd32(c + 20);
    m->n_bases = (int)rd32(c + 24);
    m->n_tones = (int)rd32(c + 28);
    m->n_types = (int)rd32(c + 32);
    m->n_out = (int)rd32(c + 36);
    uint32_t block = rd32(c + 40);
    m->reading_type = (int)rd32(c + 44);
    memcpy(&m->eps, h + 152, 4);
    memcpy(&m->scale, h + 156, 4);
    memcpy(m->inv_freq, h + 160, sizeof m->inv_freq);
    int select = m->kind == QSEL_SELECT;
    if (block != 16 || m->D <= 0 || m->D > 4096 || m->D % 32 || m->layers < 1 || m->layers > MAX_LAYERS ||
        m->heads < 1 || m->heads > m->D || m->hd < 8 || m->hd % 8 || m->hd > 128 || m->heads * m->hd != m->D || m->inter <= 0 ||
        m->inter % 32 || m->inter > 16384 || m->vocab <= 0 || m->vocab > (1 << 24) || m->n_types <= 0 ||
        (select && (m->n_bases <= 0 || m->n_tones <= 0 || m->n_out <= 0 || m->n_out > m->vocab)) ||
        !(m->eps > 0 && m->eps < 1) || !(m->scale > 0 && m->scale < 1e3f))
        return QSEL_EFORMAT;
    entry_t e[MAX_TENSORS];
    memset(e, 0, sizeof e);
    for (uint32_t i = 0; i < nt; i++) {
        const uint8_t *t = h + HDR_FIXED + (size_t)i * HDR_ENTRY;
        uint32_t slot = rd32(t), dtype = rd32(t + 4), rows = rd32(t + 8), cols = rd32(t + 12);
        uint64_t off = rd64(t + 16), len = rd64(t + 24);
        if (slot >= MAX_TENSORS || e[slot].present || off % 64 || off > dlen || len > dlen - off) return QSEL_EFORMAT;
        uint64_t elements = (uint64_t)rows * cols;
        if (!elements) return QSEL_EFORMAT;
        if (dtype == DT_Q4B16) {
            if (cols % 16 || len != elements / 2) return QSEL_EFORMAT;
        } else if (dtype == DT_F16 || dtype == DT_I16ROW) {
            /* v3 才有；int16 表只放在輸入嵌入與輸出層（兩者共用同一段），每列另有一個 fp32 縮放 */
            if (version < 3 || elements > UINT64_MAX / 8) return QSEL_EFORMAT;
            if (len != elements * 2 + (dtype == DT_I16ROW ? (uint64_t)rows * 4 : 0)) return QSEL_EFORMAT;
            if (dtype == DT_I16ROW && ((slot != S_DEC_EMB && slot != S_OUT_Q) || cols % 32 || cols > 4096)) return QSEL_EFORMAT;
        } else {
            unsigned width = dtype == DT_F32 ? 4 : dtype == DT_I64 ? 8 : 0;
            if (!width || elements > UINT64_MAX / width || len != elements * width) return QSEL_EFORMAT;
        }
        e[slot] = (entry_t){1, (int)dtype, rows, cols, m->data + off};
    }
    const void *p;
    int D = m->D;
#define NEED(slot, dt, r, cl, dst) do { if (!get(e, slot, dt, r, cl, &p)) return QSEL_EFORMAT; dst = p; } while (0)
    NEED(S_EMB_NORM, DT_F32, 1, D, m->emb_norm);
    NEED(S_FINAL_NORM, DT_F32, 1, D, m->final_norm);
    NEED(S_HEAD_DENSE, DT_F32, D, D, m->head_dense);
    NEED(S_HEAD_NORM, DT_F32, 1, D, m->head_norm);
    if (e[S_DEC_EMB].present && e[S_DEC_EMB].dtype == DT_I16ROW) {
        /* 精簡檔：只有選字模型，而且輸出層是同一張表 */
        if (!select || !get(e, S_DEC_EMB, DT_I16ROW, m->vocab, D, &p)) return QSEL_EFORMAT;
        m->tab_q = p;
        m->tab_sc = (const float *)((const uint8_t *)p + (size_t)m->vocab * D * 2);
        for (int i = 0; i < m->vocab; i++)
            if (!(m->tab_sc[i] >= 0 && m->tab_sc[i] <= 3.0e38f)) return QSEL_EFORMAT; /* 非有限、負值 */
    } else {
        NEED(S_DEC_EMB, DT_F32, m->vocab, D, m->dec_emb);
    }
    NEED(S_TYPE_EMB, DT_F32, m->n_types, D, m->type_emb);
    if (select) {
        NEED(S_BASE_EMB, DT_F32, m->n_bases, D, m->base_emb);
        NEED(S_TONE_EMB, DT_F32, m->n_tones, D, m->tone_emb);
        NEED(S_OUT_IDS, DT_I64, 1, m->n_out, m->out_ids);
        NEED(S_OUT_BIAS, DT_F32, 1, m->vocab, m->out_bias);
        if (m->tab_q) {
            if (!get(e, S_OUT_Q, DT_I16ROW, m->vocab, D, &p) || p != (const void *)m->tab_q || e[S_OUT_S].present)
                return QSEL_EFORMAT;
            m->out = (q4mat){.n = m->vocab, .k = D};
        } else if (e[S_OUT_Q].present && e[S_OUT_Q].dtype == DT_I16ROW) {
            return QSEL_EFORMAT; /* 輸出層是 int16 表時，輸入嵌入也必須是同一張 */
        } else if (!get_q4(e, S_OUT_Q, m->vocab, D, &m->out)) {
            return QSEL_EFORMAT;
        }
        if (version == 1 && m->out.f) return QSEL_EFORMAT;
    } else {
        /* 補標點：分類頭；沒有讀音嵌入與詞表輸出層 */
        if (!e[S_CLS2_W].present || e[S_CLS2_W].cols != (uint32_t)D) return QSEL_EFORMAT;
        m->n_cls = (int)e[S_CLS2_W].rows;
        if (m->n_cls < 2 || m->n_cls > 64) return QSEL_EFORMAT;
        if (!get(e, S_CLS1_W, DT_F32, D, D, &p)) return QSEL_EFORMAT;
        m->cls1 = (q4mat){.f = p, .n = D, .k = D};
        if (!get(e, S_CLS2_W, DT_F32, m->n_cls, D, &p)) return QSEL_EFORMAT;
        m->cls2 = (q4mat){.f = p, .n = m->n_cls, .k = D};
        NEED(S_CLS1_B, DT_F32, 1, D, m->cls1_b);
        NEED(S_CLS2_B, DT_F32, 1, m->n_cls, m->cls2_b);
        for (int s = S_BASE_EMB; s <= S_TONE_EMB; s++)
            if (e[s].present) return QSEL_EFORMAT;
        for (int s = S_OUT_IDS; s <= S_OUT_S; s++)
            if (e[s].present) return QSEL_EFORMAT;
    }
    for (int l = 0; l < m->layers; l++) {
        int b = S_LAYER0 + l * S_LAYER_STRIDE;
        layer_t *ly = &m->layer[l];
        if (l == 0) {
            if (e[b + L_ATTN_NORM].present) return QSEL_EFORMAT;
            ly->attn_norm = NULL;
        } else {
            NEED(b + L_ATTN_NORM, DT_F32, 1, D, ly->attn_norm);
        }
        NEED(b + L_MLP_NORM, DT_F32, 1, D, ly->mlp_norm);
        if (!get_q4(e, b + L_Q_Q, D, D, &ly->wq) || !get_q4(e, b + L_K_Q, D, D, &ly->wk) ||
            !get_q4(e, b + L_V_Q, D, D, &ly->wv) || !get_q4(e, b + L_O_Q, D, D, &ly->wo) ||
            !get_q4(e, b + L_UP_Q, 2 * m->inter, D, &ly->up) || !get_q4(e, b + L_DOWN_Q, D, m->inter, &ly->down))
            return QSEL_EFORMAT;
        if (version == 1 && (ly->wq.f || ly->wk.f || ly->wv.f || ly->wo.f || ly->up.f || ly->down.f)) return QSEL_EFORMAT;
    }
#undef NEED
    for (int i = 0; i < m->n_out; i++)
        if (m->out_ids[i] < 0 || m->out_ids[i] >= m->vocab) return QSEL_EFORMAT;
    /* The embedding table is read a few rows at a time: no readahead around them. */
#ifndef _WIN32
    {
        uintptr_t pg = (uintptr_t)sysconf(_SC_PAGESIZE);
        uintptr_t a = m->tab_q ? (uintptr_t)m->tab_q : (uintptr_t)m->dec_emb, z = a + (uintptr_t)m->vocab * D * (m->tab_q ? 2 : 4);
        a = (a + pg - 1) & ~(pg - 1);
        z &= ~(pg - 1);
        if (z > a) madvise((void *)a, z - a, MADV_RANDOM);
    }
#endif
    return QSEL_OK;
}

int qsel_open(const char *path, const char *data_path, int threads, qsel_model **out) {
    *out = NULL;
    if (threads < 1) threads = 1;
    if (threads > 64) threads = 64;
    qsel_model *m = calloc(1, sizeof *m);
    if (!m) return QSEL_ENOMEM;
    int rc = map_file(path, &m->map, &m->map_len);
    if (rc == QSEL_OK && data_path) rc = map_file(data_path, &m->dmap, &m->dmap_len);
    if (rc == QSEL_OK) rc = parse(m);
    if (rc != QSEL_OK) {
        int e = errno;
        if (m->map) munmap(m->map, m->map_len);
        if (m->dmap) munmap(m->dmap, m->dmap_len);
        free(m);
        errno = e;
        return rc;
    }
    pthread_mutex_init(&m->mu, NULL);
    pthread_mutex_init(&m->call, NULL);
    pthread_cond_init(&m->go, NULL);
    pthread_cond_init(&m->done, NULL);
    m->threads = 1;
    if (threads > 1) {
        m->th = calloc((size_t)threads - 1, sizeof *m->th);
        if (!m->th) {
            qsel_close(m);
            return QSEL_ENOMEM;
        }
        pthread_attr_t attr;
        pthread_attr_init(&attr);
        pthread_attr_setstacksize(&attr, 256 * 1024);
        for (int i = 0; i < threads - 1; i++) {
            if (pthread_create(&m->th[i], &attr, worker, m) != 0) {
                pthread_attr_destroy(&attr);
                qsel_close(m);
                return QSEL_ETHREAD;
            }
            m->threads++;
        }
        pthread_attr_destroy(&attr);
    }
    *out = m;
    return QSEL_OK;
}

static void prefix_free(qsel_model *m) {
    free(m->pc_kv);
    free(m->pc_tok);
    free(m->pc_mask);
    free(m->pc_reach);
    m->pc_kv = NULL, m->pc_tok = NULL, m->pc_mask = NULL, m->pc_reach = NULL;
    m->pc_rows = m->pc_alloc = 0;
}

void qsel_close(qsel_model *m) {
    if (!m) return;
    prefix_free(m);
    if (m->threads > 1) {
        pthread_mutex_lock(&m->mu);
        m->stop = 1;
        pthread_cond_broadcast(&m->go);
        pthread_mutex_unlock(&m->mu);
        for (int i = 0; i < m->threads - 1; i++) pthread_join(m->th[i], NULL);
    }
    free(m->th);
    pthread_mutex_destroy(&m->mu);
    pthread_mutex_destroy(&m->call);
    pthread_cond_destroy(&m->go);
    pthread_cond_destroy(&m->done);
    if (m->map) munmap(m->map, m->map_len);
    if (m->dmap) munmap(m->dmap, m->dmap_len);
    free(m);
}

void qsel_release_pages(qsel_model *m) {
    pthread_mutex_lock(&m->call);
    prefix_free(m); /* 快取是一般的 dirty 記憶體，最先還 */
#ifdef _WIN32
    /* 映射的頁是乾淨的，從工作集拿掉就好；這個行程只有模型 */
    SetProcessWorkingSetSize(GetCurrentProcess(), (SIZE_T)-1, (SIZE_T)-1);
#else
    madvise(m->map, m->map_len, MADV_DONTNEED);
    if (m->dmap) madvise(m->dmap, m->dmap_len, MADV_DONTNEED);
#endif
    pthread_mutex_unlock(&m->call);
}

/* ---- kernels ---- */

/* ---- binary16 weights (v3) ---- */

/* 一個 binary16 轉 fp32（精確；與 F16C 的結果位元相同）。 */
static float h2f1(uint16_t h) {
    uint32_t s = (uint32_t)(h & 0x8000u) << 16, e = (h >> 10) & 31u, m = h & 1023u, b;
    if (e == 0) { /* 零與次正規數：m·2^-24，m ≤ 1023 在 fp32 裡精確 */
        float f = (float)m * 5.9604644775390625e-08f;
        memcpy(&b, &f, 4);
        b |= s;
    } else {
        b = s | ((e == 31 ? 255u : e + 112u) << 23) | (m << 13);
    }
    float f;
    memcpy(&f, &b, 4);
    return f;
}
static void h2f_soft(const uint16_t *src, float *dst, int n) {
    for (int i = 0; i < n; i++) dst[i] = h2f1(src[i]);
}
#if QSEL_AVX2
/* F16C 與 AVX2 是不同的 CPUID 位元（實際上 AVX2 的 CPU 都有）；沒有時用上面的軟體解碼，結果相同、只是慢 */
static int have_f16c(void) {
    static int v = -1;
    if (v < 0) {
#if defined(_MSC_VER)
        int r[4];
        __cpuid(r, 1);
        v = (r[2] >> 29) & 1;
#else
        __builtin_cpu_init();
        v = __builtin_cpu_supports("f16c") ? 1 : 0;
#endif
    }
    return v;
}
#if defined(__GNUC__) && !defined(_MSC_VER)
__attribute__((target("f16c")))
#endif
static void h2f_f16c(const uint16_t *src, float *dst, int n) {
    int i = 0;
    for (; i + 8 <= n; i += 8) _mm256_storeu_ps(dst + i, _mm256_cvtph_ps(_mm_loadu_si128((const __m128i *)(src + i))));
    for (; i < n; i++) dst[i] = h2f1(src[i]);
}
#endif
#if defined(_M_X64) || defined(__SSE2__)
/* 無 F16C 的 x86-64（SSE2 基線）：向量化的軟體解。位元運算把 f16 的指數與尾數搬進 fp32 欄位，再乘 2^112 補指數偏移
 * （次正規數也因此精確正規化）；指數 31（inf／NaN）把指數補成 255。除 NaN 外與 h2f1 逐位元相同（測試涵蓋 65536 個型樣）。 */
static void h2f_sse2(const uint16_t *src, float *dst, int n) {
    int i = 0;
    const __m128i z = _mm_setzero_si128(), m7fff = _mm_set1_epi32(0x7fff), exp31 = _mm_set1_epi32(0x7c00);
    const __m128 magic = _mm_castsi128_ps(_mm_set1_epi32(0x77800000)); /* 2^112 */
    for (; i + 4 <= n; i += 4) {
        __m128i h = _mm_unpacklo_epi16(_mm_loadl_epi64((const __m128i *)(src + i)), z);
        __m128i o = _mm_slli_epi32(_mm_and_si128(h, m7fff), 13);
        o = _mm_castps_si128(_mm_mul_ps(_mm_castsi128_ps(o), magic));
        __m128i inf = _mm_cmpeq_epi32(_mm_and_si128(h, exp31), exp31);
        o = _mm_or_si128(o, _mm_and_si128(inf, _mm_set1_epi32(255 << 23)));
        o = _mm_or_si128(o, _mm_slli_epi32(_mm_and_si128(h, _mm_set1_epi32(0x8000)), 16));
        _mm_storeu_ps(dst + i, _mm_castsi128_ps(o));
    }
    for (; i < n; i++) dst[i] = h2f1(src[i]);
}
#endif
static void h2f_n(const uint16_t *src, float *dst, int n) {
#if QSEL_AVX2
    if (have_f16c()) {
        h2f_f16c(src, dst, n);
        return;
    }
#endif
#if QSEL_NEON
    /* aarch64：FCVTL（ARMv8 基線指令，精確轉換；非 NaN 與軟體解逐位元相同） */
    int i = 0;
    for (; i + 4 <= n; i += 4) vst1q_f32(dst + i, vcvt_f32_f16(vreinterpret_f16_u16(vld1_u16(src + i))));
    for (; i < n; i++) dst[i] = h2f1(src[i]);
#elif defined(_M_X64) || defined(__SSE2__)
    h2f_sse2(src, dst, n);
#else
    h2f_soft(src, dst, n);
#endif
}

/* ---- int16 table (v3): scores of the output layer as exact integer dot products ---- */

/* 輸出表 q[v][D]（int16，每列縮放 sc_v）與活化 g[D]：g 以 sx＝max|g|/32767 量成 int16 的 q_g，再拆成 hi·256＋lo
 * （hi＝lrint(q_g/256) ∈ [-128,128]、lo ∈ [-128,128]）。點積 Σ q·(hi·256＋lo) 以整數精確算（int64 合併），分數＝(float)acc·sc_v·sx。
 * 每條 int32 累加鏈不溢位：D ≤ 4096、|q| ≤ 32767、|hi|、|lo| ≤ 128。 */
static int quant_act(const float *x, int D, int16_t *xh, int16_t *xl, float *sx) {
    float mx = 0;
    for (int k = 0; k < D; k++) {
        if (!isfinite(x[k])) return -1;
        float a = fabsf(x[k]);
        if (a > mx) mx = a;
    }
    float s = mx / 32767.f;
    *sx = s;
    for (int k = 0; k < D; k++) {
        long q = s == 0 ? 0 : lrintf(x[k] / s);
        if (q > 32767) q = 32767;
        if (q < -32767) q = -32767;
        long hi = lrintf((float)q / 256.0f);
        xh[k] = (int16_t)hi;
        xl[k] = (int16_t)(q - hi * 256);
    }
    return 0;
}

static inline int64_t dot_i16_ref(const int16_t *w, const int16_t *xh, const int16_t *xl, int D) {
    int64_t h = 0, l = 0;
    for (int k = 0; k < D; k++) h += (int64_t)w[k] * xh[k], l += (int64_t)w[k] * xl[k];
    return h * 256 + l;
}

#if QSEL_AVX2
/* int32 水平和在 D > 512 會溢位，所以一律先提升到 int64 再相加。D 是 32 的倍數（檔案載入時檢查）。 */
static int64_t hsum64_i32x8(__m256i a) {
    __m256i s = _mm256_add_epi64(_mm256_cvtepi32_epi64(_mm256_castsi256_si128(a)),
                                 _mm256_cvtepi32_epi64(_mm256_extracti128_si256(a, 1)));
    __m128i t = _mm_add_epi64(_mm256_castsi256_si128(s), _mm256_extracti128_si256(s, 1));
    return (int64_t)_mm_cvtsi128_si64(t) + (int64_t)_mm_extract_epi64(t, 1);
}
#if defined(__GNUC__)
__attribute__((unused))
#endif
static int64_t dot_i16(const int16_t *w, const int16_t *xh, const int16_t *xl, int D) {
    __m256i h0 = _mm256_setzero_si256(), l0 = h0, h1 = h0, l1 = h0;
    int k = 0;
    for (; k + 32 <= D; k += 32) {
        __m256i w0 = _mm256_loadu_si256((const __m256i *)(w + k)), w1 = _mm256_loadu_si256((const __m256i *)(w + k + 16));
        h0 = _mm256_add_epi32(h0, _mm256_madd_epi16(w0, _mm256_loadu_si256((const __m256i *)(xh + k))));
        l0 = _mm256_add_epi32(l0, _mm256_madd_epi16(w0, _mm256_loadu_si256((const __m256i *)(xl + k))));
        h1 = _mm256_add_epi32(h1, _mm256_madd_epi16(w1, _mm256_loadu_si256((const __m256i *)(xh + k + 16))));
        l1 = _mm256_add_epi32(l1, _mm256_madd_epi16(w1, _mm256_loadu_si256((const __m256i *)(xl + k + 16))));
    }
    return (hsum64_i32x8(h0) + hsum64_i32x8(h1)) * 256 + hsum64_i32x8(l0) + hsum64_i32x8(l1);
}
#else
#define dot_i16 dot_i16_ref
#endif

/* 輸出表掃描的整塊核心：表的第 b0..b0+nb-1 列（每列 D 個 int16、列比例 tsc）對 P 個位置的 int16 split 活化，
 * lg[p*ld + b] = (float)dot * sc * asx[p]（運算次序與逐點呼叫 dot_i16 相同，所以位元相同）。
 * AVX2：2 列×2 位置的暫存器分塊（w 與 x 各載一次供 4 個點積用，水平加以 hadd 樹一次收 4 個點積，
 * 不再每個點積各做 4 次 int32→int64 的水平加）。整數和仍然精確：每 512 元素為一段，段內 int32 總和
 * 的絕對值 ≤ 512·32767·128 < 2^31（表值 |w| ≤ 32767，活化 |hi|、|lo| ≤ 128），段與段之間用 int64 合併。 */
#ifdef _MSC_VER
#define QSEL_AI __forceinline
#else
#define QSEL_AI inline __attribute__((always_inline))
#endif
#if QSEL_AVX2
static QSEL_AI void i16_tile(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, const int RB,
                             const int PB, int64_t *out) {
    int64_t t[4] = {0, 0, 0, 0};
    for (int k0 = 0; k0 < D; k0 += 512) {
        int ke = D - k0 < 512 ? D : k0 + 512;
        __m256i h[2][2], l[2][2];
        for (int r = 0; r < 2; r++)
            for (int p = 0; p < 2; p++) h[r][p] = l[r][p] = _mm256_setzero_si256();
        for (int k = k0; k < ke; k += 16) {
            __m256i wv[2];
            for (int r = 0; r < RB; r++) wv[r] = _mm256_loadu_si256((const __m256i *)(w[r] + k));
            for (int p = 0; p < PB; p++) {
                __m256i a = _mm256_loadu_si256((const __m256i *)(xh[p] + k)), b = _mm256_loadu_si256((const __m256i *)(xl[p] + k));
                for (int r = 0; r < RB; r++) {
                    h[r][p] = _mm256_add_epi32(h[r][p], _mm256_madd_epi16(wv[r], a));
                    l[r][p] = _mm256_add_epi32(l[r][p], _mm256_madd_epi16(wv[r], b));
                }
            }
        }
        /* 8 個向量（點積 j 的 h、l）→ hadd 樹 → lane 2j＝h 和、lane 2j+1＝l 和 */
        __m256i v[8];
        for (int j = 0; j < 4; j++) {
            int r = j / PB, p = j % PB;
            v[2 * j] = j < RB * PB ? h[r][p] : _mm256_setzero_si256();
            v[2 * j + 1] = j < RB * PB ? l[r][p] : _mm256_setzero_si256();
        }
        __m256i e = _mm256_hadd_epi32(_mm256_hadd_epi32(v[0], v[1]), _mm256_hadd_epi32(v[2], v[3]));
        __m256i f = _mm256_hadd_epi32(_mm256_hadd_epi32(v[4], v[5]), _mm256_hadd_epi32(v[6], v[7]));
        __m256i s = _mm256_add_epi32(_mm256_permute2x128_si256(e, f, 0x20), _mm256_permute2x128_si256(e, f, 0x31));
        int32_t a[8];
        _mm256_storeu_si256((__m256i *)a, s);
        for (int j = 0; j < RB * PB; j++) t[j] += (int64_t)a[2 * j] * 256 + a[2 * j + 1];
    }
    for (int j = 0; j < RB * PB; j++) out[j] = t[j];
}
#elif QSEL_NEON
/* aarch64 基線（ARMv8-A，不需 dotprod）：SMLAL／SMLAL2 把 int16×int16 累加進 int32 通道；2 列×2 位置分塊，
 * 每 8 個元素一次載入；int32 總和的界與 AVX2 版相同（每 512 元素一段，段間用 int64 合併）。 */
static QSEL_AI void i16_tile(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, const int RB,
                             const int PB, int64_t *out) {
    int64_t t[4] = {0, 0, 0, 0};
    for (int k0 = 0; k0 < D; k0 += 512) {
        int ke = D - k0 < 512 ? D : k0 + 512;
        int32x4_t h0[2][2], h1[2][2], l0[2][2], l1[2][2];
        for (int r = 0; r < 2; r++)
            for (int p = 0; p < 2; p++) h0[r][p] = h1[r][p] = l0[r][p] = l1[r][p] = vdupq_n_s32(0);
        for (int k = k0; k < ke; k += 8) {
            int16x8_t wv[2];
            for (int r = 0; r < RB; r++) wv[r] = vld1q_s16(w[r] + k);
            for (int p = 0; p < PB; p++) {
                int16x8_t a = vld1q_s16(xh[p] + k), b = vld1q_s16(xl[p] + k);
                for (int r = 0; r < RB; r++) {
                    h0[r][p] = vmlal_s16(h0[r][p], vget_low_s16(wv[r]), vget_low_s16(a));
                    h1[r][p] = vmlal_high_s16(h1[r][p], wv[r], a);
                    l0[r][p] = vmlal_s16(l0[r][p], vget_low_s16(wv[r]), vget_low_s16(b));
                    l1[r][p] = vmlal_high_s16(l1[r][p], wv[r], b);
                }
            }
        }
        for (int r = 0; r < RB; r++)
            for (int p = 0; p < PB; p++) {
                int32_t H = vaddvq_s32(vaddq_s32(h0[r][p], h1[r][p])), L = vaddvq_s32(vaddq_s32(l0[r][p], l1[r][p]));
                t[r * PB + p] += (int64_t)H * 256 + L;
            }
    }
    for (int j = 0; j < RB * PB; j++) out[j] = t[j];
}
#elif QSEL_SSE2
/* 無 AVX2 的 x86-64（SSE2 基線）：_mm_madd_epi16，每次 8 個元素；2 列×2 位置分塊；int32 總和的界同 AVX2 版（每 512 元素一段）。 */
static QSEL_AI void i16_tile(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, const int RB,
                             const int PB, int64_t *out) {
    int64_t t[4] = {0, 0, 0, 0};
    for (int k0 = 0; k0 < D; k0 += 512) {
        int ke = D - k0 < 512 ? D : k0 + 512;
        __m128i h[2][2], l[2][2];
        for (int r = 0; r < 2; r++)
            for (int p = 0; p < 2; p++) h[r][p] = l[r][p] = _mm_setzero_si128();
        for (int k = k0; k < ke; k += 8) {
            __m128i wv[2];
            for (int r = 0; r < RB; r++) wv[r] = _mm_loadu_si128((const __m128i *)(w[r] + k));
            for (int p = 0; p < PB; p++) {
                __m128i a = _mm_loadu_si128((const __m128i *)(xh[p] + k)), b = _mm_loadu_si128((const __m128i *)(xl[p] + k));
                for (int r = 0; r < RB; r++) {
                    h[r][p] = _mm_add_epi32(h[r][p], _mm_madd_epi16(wv[r], a));
                    l[r][p] = _mm_add_epi32(l[r][p], _mm_madd_epi16(wv[r], b));
                }
            }
        }
        for (int r = 0; r < RB; r++)
            for (int p = 0; p < PB; p++) {
                __m128i x = h[r][p], y = l[r][p];
                x = _mm_add_epi32(x, _mm_shuffle_epi32(x, 0x4E)), x = _mm_add_epi32(x, _mm_shuffle_epi32(x, 0xB1));
                y = _mm_add_epi32(y, _mm_shuffle_epi32(y, 0x4E)), y = _mm_add_epi32(y, _mm_shuffle_epi32(y, 0xB1));
                t[r * PB + p] += (int64_t)_mm_cvtsi128_si32(x) * 256 + _mm_cvtsi128_si32(y);
            }
    }
    for (int j = 0; j < RB * PB; j++) out[j] = t[j];
}
#endif
#if QSEL_AVX2 || QSEL_NEON || QSEL_SSE2
static void i16_tile22(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *o) { i16_tile(w, xh, xl, D, 2, 2, o); }
static void i16_tile21(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *o) { i16_tile(w, xh, xl, D, 2, 1, o); }
static void i16_tile12(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *o) { i16_tile(w, xh, xl, D, 1, 2, o); }
static void i16_tile11(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *o) { i16_tile(w, xh, xl, D, 1, 1, o); }
#endif

#if QSEL_NEON && (defined(__linux__) || defined(__APPLE__))
/* ---- aarch64 dotprod（ARMv8.2-A 的 SDOT 擴充）版 ----
 * 需要 CPU 有 dotprod（Android 看 HWCAP_ASIMDDP，Apple 看 FEAT_DotProd）；沒有就走上面的 SMLAL 核。
 * SDOT 只吃 int8，所以 w（int16）與活化 q＝hi·256＋lo（|q| ≤ 32767，quant_act 保證）各拆成兩個位元組：
 *   w＝wh·256＋wl（wh＝高位元組 int8，wl＝低位元組 0..255），q 同；wl、ql 減 128 變 int8（wl'、ql'）。
 *   Σw·q＝65536·Σwh·qh ＋ 256·(Σwh·ql' ＋ Σwl'·qh ＋ 128·Σwh ＋ 128·Σqh) ＋ Σwl'·ql' ＋ 128·Σwl' ＋ 128·Σql' ＋ 16384·D
 * 四組 SDOT 累加（每 16 個元素 4 條指令，SMLAL 版要 8 條），列和／位置和另算。全部整數、精確；各 int32 通道的界：
 * D ≤ 4096 時每個內積和 ≤ 4096·128·128 < 2^31，合併在 int64。前提：|hi·256＋lo| ≤ 32767（活化量化的輸出一定成立）。 */
#ifdef __linux__
#include <sys/auxv.h>
#endif
#ifdef __APPLE__
#include <sys/sysctl.h>
#endif
static int i16_dp_mode = -1; /* -1 自動偵測、0 關、1 開（測試用） */
static int have_dotprod(void) {
    if (i16_dp_mode >= 0) return i16_dp_mode;
    int v = 0;
#if defined(__ARM_FEATURE_DOTPROD)
    v = 1;
#elif defined(__linux__)
    v = (getauxval(AT_HWCAP) & (1UL << 20)) != 0; /* HWCAP_ASIMDDP */
#elif defined(__APPLE__)
    int x = 0;
    size_t sz = sizeof x;
    v = sysctlbyname("hw.optional.arm.FEAT_DotProd", &x, &sz, NULL, 0) == 0 && x;
#endif
    return v;
}
#if defined(__clang__)
#define QSEL_DP_TARGET __attribute__((target("dotprod")))
#else
#define QSEL_DP_TARGET __attribute__((target("arch=armv8.2-a+dotprod")))
#endif
#define DP_TILE(NAME, RB, PB)                                                                                                    \
    QSEL_DP_TARGET static void NAME(const int8_t *const *wH, const int8_t *const *wL, const int8_t *const *xH, const int8_t *const *xL, \
                                    int D, int32_t t[2][2][4]) {                                                                         \
        int32x4_t hh[2][2], hl[2][2], lh[2][2], ll[2][2];                                                                                \
        for (int r = 0; r < 2; r++)                                                                                                      \
            for (int q = 0; q < 2; q++) hh[r][q] = hl[r][q] = lh[r][q] = ll[r][q] = vdupq_n_s32(0);                                      \
        for (int k = 0; k < D; k += 16) {                                                                                                \
            int8x16_t wh[RB], wl[RB];                                                                                                    \
            for (int r = 0; r < RB; r++) wh[r] = vld1q_s8(wH[r] + k), wl[r] = vld1q_s8(wL[r] + k);                                       \
            for (int q = 0; q < PB; q++) {                                                                                               \
                int8x16_t xh = vld1q_s8(xH[q] + k), xl = vld1q_s8(xL[q] + k);                                                            \
                for (int r = 0; r < RB; r++) {                                                                                           \
                    hh[r][q] = vdotq_s32(hh[r][q], wh[r], xh);                                                                           \
                    hl[r][q] = vdotq_s32(hl[r][q], wh[r], xl);                                                                           \
                    lh[r][q] = vdotq_s32(lh[r][q], wl[r], xh);                                                                           \
                    ll[r][q] = vdotq_s32(ll[r][q], wl[r], xl);                                                                           \
                }                                                                                                                        \
            }                                                                                                                            \
        }                                                                                                                                \
        for (int r = 0; r < RB; r++)                                                                                                     \
            for (int q = 0; q < PB; q++)                                                                                                 \
                t[r][q][0] = vaddvq_s32(hh[r][q]), t[r][q][1] = vaddvq_s32(hl[r][q]), t[r][q][2] = vaddvq_s32(lh[r][q]),                \
                t[r][q][3] = vaddvq_s32(ll[r][q]);                                                                                       \
    }
DP_TILE(dp_tile22_, 2, 2)
DP_TILE(dp_tile21_, 2, 1)
DP_TILE(dp_tile12_, 1, 2)
DP_TILE(dp_tile11_, 1, 1)
#define dp_tile22(wH, wL, xH, xL, D, t) dp_tile22_((const int8_t *const[]){(wH)[0], (wH)[1]}, (const int8_t *const[]){(wL)[0], (wL)[1]}, (const int8_t *const[]){(xH)[0], (xH)[1]}, (const int8_t *const[]){(xL)[0], (xL)[1]}, D, t)
#define dp_tile21(wH, wL, xH, xL, D, t) dp_tile21_((const int8_t *const[]){(wH)[0], (wH)[1]}, (const int8_t *const[]){(wL)[0], (wL)[1]}, (const int8_t *const[]){(xH)[0]}, (const int8_t *const[]){(xL)[0]}, D, t)
#define dp_tile12(wH, wL, xH, xL, D, t) dp_tile12_((const int8_t *const[]){(wH)[0]}, (const int8_t *const[]){(wL)[0]}, (const int8_t *const[]){(xH)[0], (xH)[1]}, (const int8_t *const[]){(xL)[0], (xL)[1]}, D, t)
#define dp_tile11(wH, wL, xH, xL, D, t) dp_tile11_((const int8_t *const[]){(wH)[0]}, (const int8_t *const[]){(wL)[0]}, (const int8_t *const[]){(xH)[0]}, (const int8_t *const[]){(xL)[0]}, D, t)
QSEL_DP_TARGET static void out_i16_dp(const int16_t *tab, const float *tsc, int D, int nb, int P, const int16_t *ah, const int16_t *al,
                                      const float *asx, float *lg, int ld) {
    int8_t xH[8][D], xL[8][D], wH[2][D], wL[2][D];
    int32_t sxH[8], sxL[8];
    const int8x16_t ones = vdupq_n_s8(1), flip = vdupq_n_s8((int8_t)0x80);
    for (int p0 = 0; p0 < P; p0 += 8) {
        int np = P - p0 < 8 ? P - p0 : 8;
        for (int p = 0; p < np; p++) {
            int32x4_t sh = vdupq_n_s32(0), sl = sh;
            for (int k = 0; k < D; k += 16) {
                int16x8_t a0 = vld1q_s16(ah + (size_t)(p0 + p) * D + k), a1 = vld1q_s16(ah + (size_t)(p0 + p) * D + k + 8);
                int16x8_t b0 = vld1q_s16(al + (size_t)(p0 + p) * D + k), b1 = vld1q_s16(al + (size_t)(p0 + p) * D + k + 8);
                int16x8_t q0 = vmlaq_n_s16(b0, a0, 256), q1 = vmlaq_n_s16(b1, a1, 256); /* q＝hi·256＋lo，|q| ≤ 32767 不溢位 */
                int8x16_t v0 = vreinterpretq_s8_s16(q0), v1 = vreinterpretq_s8_s16(q1);
                int8x16_t hb = vuzp2q_s8(v0, v1), lb = veorq_s8(vuzp1q_s8(v0, v1), flip);
                vst1q_s8(xH[p] + k, hb), vst1q_s8(xL[p] + k, lb);
                sh = vdotq_s32(sh, ones, hb), sl = vdotq_s32(sl, ones, lb);
            }
            sxH[p] = vaddvq_s32(sh), sxL[p] = vaddvq_s32(sl);
        }
        for (int b = 0; b < nb; b += 2) {
            int rb = nb - b < 2 ? nb - b : 2;
            int32_t swH[2], swL[2];
            for (int r = 0; r < rb; r++) {
                const int16_t *w = tab + (size_t)(b + r) * D;
                int32x4_t sh = vdupq_n_s32(0), sl = sh;
                for (int k = 0; k < D; k += 16) {
                    int8x16_t v0 = vreinterpretq_s8_s16(vld1q_s16(w + k)), v1 = vreinterpretq_s8_s16(vld1q_s16(w + k + 8));
                    int8x16_t hb = vuzp2q_s8(v0, v1), lb = veorq_s8(vuzp1q_s8(v0, v1), flip);
                    vst1q_s8(wH[r] + k, hb), vst1q_s8(wL[r] + k, lb);
                    sh = vdotq_s32(sh, ones, hb), sl = vdotq_s32(sl, ones, lb);
                }
                swH[r] = vaddvq_s32(sh), swL[r] = vaddvq_s32(sl);
            }
            for (int p = 0; p < np; p += 2) {
                int pb = np - p < 2 ? np - p : 2;
                int32_t t[2][2][4]; /* [r][q]{ΣwhΣqh, Σwh·ql', Σwl'·qh, Σwl'·ql'} */
                if (rb == 2) pb == 2 ? dp_tile22(wH, wL, xH + p, xL + p, D, t) : dp_tile21(wH, wL, xH + p, xL + p, D, t);
                else pb == 2 ? dp_tile12(wH, wL, xH + p, xL + p, D, t) : dp_tile11(wH, wL, xH + p, xL + p, D, t);
                for (int r = 0; r < rb; r++)
                    for (int q = 0; q < pb; q++) {
                        int64_t d = 65536 * (int64_t)t[r][q][0] +
                                    256 * ((int64_t)t[r][q][1] + t[r][q][2] + 128 * (int64_t)swH[r] + 128 * (int64_t)sxH[p + q]) + t[r][q][3] +
                                    128 * (int64_t)swL[r] + 128 * (int64_t)sxL[p + q] + (int64_t)16384 * D;
                        lg[(size_t)(p0 + p + q) * ld + b + r] = (float)d * tsc[b + r] * asx[p0 + p + q];
                    }
            }
        }
    }
}
#endif

/* x86 VNNI（vpdpwssd：int16×int16 兩兩相加累進 int32，不飽和）：把 AVX2 版 2 條 madd＋2 條 add 併成 1 條。
 * 逐列內積仍是精確整數：每條 int32 通道每步累加 2 個乘積，|w·hi|、|w·lo| ≤ 32767·128，D ≤ 4096 時通道總和 ≤ (D/16)·2^22 < 2^31，
 * 之後轉 int64 再合併（h·256＋l），所以結果與 AVX2／參考逐位元相同。D 是 32 的倍數（檔案載入時檢查）。
 * 偵測：AVX512-VNNI（512 位元；需 F、BW、VL、VNNI 與 OS 保存 ZMM）→ AVX-VNNI（256 位元 VEX）→ 無則 AVX2。
 * QSEL_I16_VNNI=off（關）／512／256（強制；256 在無 AVX-VNNI 但有 AVX512-VNNI+VL 的 CPU 走 EVEX 編碼，演算法相同，測試用）。 */
#if QSEL_AVX2 && ((defined(__GNUC__) && !defined(__clang__)) || defined(__clang__) || defined(_MSC_VER))
#define QSEL_VNNI 1
#else
#define QSEL_VNNI 0
#endif
#if QSEL_VNNI
#if defined(__GNUC__) || defined(__clang__)
#define QSEL_T512 __attribute__((target("avx512f,avx512bw,avx512vl,avx512vnni")))
#define QSEL_TEVEX __attribute__((target("avx512f,avx512vl,avx512vnni")))
/* AVX-VNNI（VEX，256 位元）：GCC 11+／clang 12+ 預設編入（Intel SDE 10.17 -adl 驗過：3,024 形狀＋960 點積與 int64 參考逐位元相同，11,993 分數 md5 與 AVX2 相同）；
 * -DQSEL_DISABLE_AVXVNNI 關掉。MSVC 的 VEX 版（/DQSEL_ENABLE_AVXVNNI 建的 worker）同樣在 SDE 下驗過，所以也預設編入。 */
#if !defined(QSEL_DISABLE_AVXVNNI) && ((defined(__clang__) && __clang_major__ >= 12) || (!defined(__clang__) && __GNUC__ >= 11))
#define QSEL_HAVE_AVXVNNI 1
#define QSEL_TVEX __attribute__((target("avxvnni")))
#else
#define QSEL_HAVE_AVXVNNI 0
#define QSEL_TVEX
#endif
#else
#define QSEL_T512
#define QSEL_TEVEX
#define QSEL_TVEX
#ifndef QSEL_DISABLE_AVXVNNI
#define QSEL_HAVE_AVXVNNI (_MSC_VER >= 1930)
#else
#define QSEL_HAVE_AVXVNNI 0
#endif
#endif

typedef void (*i16_tile_fn)(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *out);

#define VNNI512_TILE(NAME, RB, PB)                                                                                              \
    QSEL_T512 static void NAME(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *out) { \
        __m512i h[RB][PB], l[RB][PB];                                                                                           \
        for (int r = 0; r < RB; r++)                                                                                            \
            for (int p = 0; p < PB; p++) h[r][p] = l[r][p] = _mm512_setzero_si512();                                            \
        for (int k = 0; k < D; k += 32) {                                                                                       \
            __m512i wv[RB];                                                                                                     \
            for (int r = 0; r < RB; r++) wv[r] = _mm512_loadu_si512((const void *)(w[r] + k));                                  \
            for (int p = 0; p < PB; p++) {                                                                                      \
                __m512i a = _mm512_loadu_si512((const void *)(xh[p] + k)), b = _mm512_loadu_si512((const void *)(xl[p] + k)); \
                for (int r = 0; r < RB; r++) {                                                                                  \
                    h[r][p] = _mm512_dpwssd_epi32(h[r][p], wv[r], a);                                                           \
                    l[r][p] = _mm512_dpwssd_epi32(l[r][p], wv[r], b);                                                           \
                }                                                                                                               \
            }                                                                                                                   \
        }                                                                                                                       \
        for (int r = 0; r < RB; r++)                                                                                            \
            for (int p = 0; p < PB; p++) {                                                                                      \
                __m512i hs = _mm512_add_epi64(_mm512_cvtepi32_epi64(_mm512_castsi512_si256(h[r][p])),                           \
                                              _mm512_cvtepi32_epi64(_mm512_extracti64x4_epi64(h[r][p], 1)));                    \
                __m512i ls = _mm512_add_epi64(_mm512_cvtepi32_epi64(_mm512_castsi512_si256(l[r][p])),                           \
                                              _mm512_cvtepi32_epi64(_mm512_extracti64x4_epi64(l[r][p], 1)));                    \
                out[r * PB + p] = _mm512_reduce_add_epi64(_mm512_add_epi64(_mm512_slli_epi64(hs, 8), ls));                      \
            }                                                                                                                   \
    }

#define VNNI256_TILE(NAME, TGT, DPW, RB, PB)                                                                                    \
    TGT static void NAME(const int16_t *const *w, const int16_t *const *xh, const int16_t *const *xl, int D, int64_t *out) {    \
        __m256i h[RB][PB], l[RB][PB];                                                                                           \
        for (int r = 0; r < RB; r++)                                                                                            \
            for (int p = 0; p < PB; p++) h[r][p] = l[r][p] = _mm256_setzero_si256();                                            \
        for (int k = 0; k < D; k += 16) {                                                                                       \
            __m256i wv[RB];                                                                                                     \
            for (int r = 0; r < RB; r++) wv[r] = _mm256_loadu_si256((const __m256i *)(w[r] + k));                               \
            for (int p = 0; p < PB; p++) {                                                                                      \
                __m256i a = _mm256_loadu_si256((const __m256i *)(xh[p] + k)), b = _mm256_loadu_si256((const __m256i *)(xl[p] + k)); \
                for (int r = 0; r < RB; r++) {                                                                                  \
                    h[r][p] = DPW(h[r][p], wv[r], a);                                                                           \
                    l[r][p] = DPW(l[r][p], wv[r], b);                                                                           \
                }                                                                                                               \
            }                                                                                                                   \
        }                                                                                                                       \
        for (int r = 0; r < RB; r++)                                                                                            \
            for (int p = 0; p < PB; p++) {                                                                                      \
                __m256i hs = _mm256_add_epi64(_mm256_cvtepi32_epi64(_mm256_castsi256_si128(h[r][p])),                           \
                                              _mm256_cvtepi32_epi64(_mm256_extracti128_si256(h[r][p], 1)));                     \
                __m256i ls = _mm256_add_epi64(_mm256_cvtepi32_epi64(_mm256_castsi256_si128(l[r][p])),                           \
                                              _mm256_cvtepi32_epi64(_mm256_extracti128_si256(l[r][p], 1)));                     \
                __m256i v = _mm256_add_epi64(_mm256_slli_epi64(hs, 8), ls);                                                     \
                __m128i t = _mm_add_epi64(_mm256_castsi256_si128(v), _mm256_extracti128_si256(v, 1));                           \
                out[r * PB + p] = (int64_t)_mm_cvtsi128_si64(t) + (int64_t)_mm_extract_epi64(t, 1);                             \
            }                                                                                                                   \
    }

VNNI512_TILE(vnni512_t22, 2, 2)
VNNI512_TILE(vnni512_t21, 2, 1)
VNNI512_TILE(vnni512_t12, 1, 2)
VNNI512_TILE(vnni512_t11, 1, 1)
#define DPW_EVEX(a, b, c) _mm256_dpwssd_epi32(a, b, c)
VNNI256_TILE(vnnie_t22, QSEL_TEVEX, DPW_EVEX, 2, 2)
VNNI256_TILE(vnnie_t21, QSEL_TEVEX, DPW_EVEX, 2, 1)
VNNI256_TILE(vnnie_t12, QSEL_TEVEX, DPW_EVEX, 1, 2)
VNNI256_TILE(vnnie_t11, QSEL_TEVEX, DPW_EVEX, 1, 1)
#if QSEL_HAVE_AVXVNNI
#define DPW_VEX(a, b, c) _mm256_dpwssd_avx_epi32(a, b, c)
VNNI256_TILE(vnnix_t22, QSEL_TVEX, DPW_VEX, 2, 2)
VNNI256_TILE(vnnix_t21, QSEL_TVEX, DPW_VEX, 2, 1)
VNNI256_TILE(vnnix_t12, QSEL_TVEX, DPW_VEX, 1, 2)
VNNI256_TILE(vnnix_t11, QSEL_TVEX, DPW_VEX, 1, 1)
#endif

enum { VNNI_NONE = 0, VNNI_512 = 1, VNNI_VEX = 2, VNNI_EVEX = 3 };
static int cpu_vnni_cap(int *has512, int *hasvex, int *hasevex) {
    *has512 = *hasvex = *hasevex = 0;
#if defined(_MSC_VER)
    int r[4];
    __cpuid(r, 0);
    int maxleaf = r[0];
    if (maxleaf < 7) return 0;
    __cpuid(r, 1);
    if (!((r[2] >> 27) & 1) || !((r[2] >> 28) & 1)) return 0; /* OSXSAVE、AVX */
    unsigned long long xcr = _xgetbv(0);
    int ymm = (xcr & 6) == 6, zmm = (xcr & 0xE6) == 0xE6;
    __cpuidex(r, 7, 0);
    int max_sub = r[0]; /* 葉 7 的最大子葉；< 1 時沒有子葉 1，不能讀（舊 CPU 會回傳垃圾） */
    int f = (r[1] >> 16) & 1, bw = (r[1] >> 30) & 1, vl = (r[1] >> 31) & 1, vnni = (r[2] >> 11) & 1;
    *has512 = zmm && f && bw && vl && vnni;
    *hasevex = *has512;
    if (max_sub >= 1) {
        __cpuidex(r, 7, 1);
        *hasvex = ymm && ((r[0] >> 4) & 1);
    }
#else
    __builtin_cpu_init();
    *has512 = __builtin_cpu_supports("avx512f") && __builtin_cpu_supports("avx512bw") && __builtin_cpu_supports("avx512vl") &&
              __builtin_cpu_supports("avx512vnni");
    *hasevex = *has512;
#if QSEL_HAVE_AVXVNNI
    /* 手寫 CPUID.(7,1).EAX[4] 與 XCR0 的 YMM 位元：__builtin_cpu_supports("avxvnni") 在較舊的 GCC／clang 沒有這個名字（編譯失敗，不是優雅關閉） */
    {
        unsigned a, b, c, d;
        if (__get_cpuid_max(0, 0) >= 7) {
            __cpuid_count(7, 0, a, b, c, d);
            if (a >= 1) {
                __cpuid(1, a, b, c, d);
                if (((c >> 27) & 1) && ((c >> 28) & 1)) { /* OSXSAVE、AVX */
                    unsigned lo, hi;
                    __asm__ volatile(".byte 0x0f, 0x01, 0xd0" : "=a"(lo), "=d"(hi) : "c"(0)); /* xgetbv(0) */
                    (void)hi;
                    if ((lo & 6) == 6) {
                        __cpuid_count(7, 1, a, b, c, d);
                        *hasvex = (a >> 4) & 1;
                    }
                }
            }
        }
    }
#endif
#endif
    return 1;
}
static int vnni_mode_pick(void) {
    static int mode = -1;
    if (mode >= 0) return mode;
    int c512, cvex, cevex;
    mode = VNNI_NONE;
    cpu_vnni_cap(&c512, &cvex, &cevex);
    const char *e = getenv("QSEL_I16_VNNI");
    if (e && !strcmp(e, "off")) return mode;
    if (e && !strcmp(e, "256")) mode = cvex ? VNNI_VEX : cevex ? VNNI_EVEX : VNNI_NONE;
    else if (e && !strcmp(e, "512")) mode = c512 ? VNNI_512 : VNNI_NONE;
    else mode = c512 ? VNNI_512 : cvex ? VNNI_VEX : VNNI_NONE;
#if !QSEL_HAVE_AVXVNNI
    if (mode == VNNI_VEX) mode = VNNI_NONE;
#endif
    return mode;
}
static void out_i16_vnni(int mode, const int16_t *tab, const float *tsc, int D, int nb, int P, const int16_t *ah, const int16_t *al,
                         const float *asx, float *lg, int ld) {
    i16_tile_fn t22, t21, t12, t11;
    if (mode == VNNI_512) t22 = vnni512_t22, t21 = vnni512_t21, t12 = vnni512_t12, t11 = vnni512_t11;
#if QSEL_HAVE_AVXVNNI
    else if (mode == VNNI_VEX) t22 = vnnix_t22, t21 = vnnix_t21, t12 = vnnix_t12, t11 = vnnix_t11;
#endif
    else t22 = vnnie_t22, t21 = vnnie_t21, t12 = vnnie_t12, t11 = vnnie_t11;
    for (int p0 = 0; p0 < P; p0 += 8) /* 8 個位置的活化（≤ 16 KB）留在 L1，表一次掃過（同 AVX2 版） */
        for (int b = 0; b < nb; b += 2) {
            int rb = nb - b < 2 ? nb - b : 2;
            const int16_t *w[2] = {tab + (size_t)b * D, tab + (size_t)(b + 1) * D};
            for (int p = p0; p < P && p < p0 + 8; p += 2) {
                int pb = P - p < 2 ? P - p : 2;
                const int16_t *xh[2] = {ah + (size_t)p * D, ah + (size_t)(p + 1) * D}, *xl[2] = {al + (size_t)p * D, al + (size_t)(p + 1) * D};
                int64_t d[4];
                if (rb == 2) (pb == 2 ? t22 : t21)(w, xh, xl, D, d);
                else (pb == 2 ? t12 : t11)(w, xh, xl, D, d);
                for (int r = 0; r < rb; r++)
                    for (int q = 0; q < pb; q++) lg[(size_t)(p + q) * ld + b + r] = (float)d[r * pb + q] * tsc[b + r] * asx[p + q];
            }
        }
}
#endif /* QSEL_VNNI */

static void out_i16(const int16_t *tab, const float *tsc, int D, int nb, int P, const int16_t *ah, const int16_t *al, const float *asx, float *lg,
                    int ld) {
#if QSEL_NEON && (defined(__linux__) || defined(__APPLE__))
    if (have_dotprod()) {
        out_i16_dp(tab, tsc, D, nb, P, ah, al, asx, lg, ld);
        return;
    }
#endif
#if QSEL_VNNI
    {
        int vm = vnni_mode_pick();
        if (vm) {
            out_i16_vnni(vm, tab, tsc, D, nb, P, ah, al, asx, lg, ld);
            return;
        }
    }
#endif
#if QSEL_AVX2 || QSEL_NEON || QSEL_SSE2
    for (int p0 = 0; p0 < P; p0 += 8) /* 8 個位置的活化（≤ 16 KB）留在 L1，表一次掃過 */
    for (int b = 0; b < nb; b += 2) {
        int rb = nb - b < 2 ? nb - b : 2;
        const int16_t *w[2] = {tab + (size_t)b * D, tab + (size_t)(b + 1) * D};
        for (int p = p0; p < P && p < p0 + 8; p += 2) {
            int pb = P - p < 2 ? P - p : 2;
            const int16_t *xh[2] = {ah + (size_t)p * D, ah + (size_t)(p + 1) * D}, *xl[2] = {al + (size_t)p * D, al + (size_t)(p + 1) * D};
            int64_t d[4];
            if (rb == 2) (pb == 2 ? i16_tile22 : i16_tile21)(w, xh, xl, D, d);
            else (pb == 2 ? i16_tile12 : i16_tile11)(w, xh, xl, D, d);
            for (int r = 0; r < rb; r++)
                for (int q = 0; q < pb; q++)
                    lg[(size_t)(p + q) * ld + b + r] = (float)d[r * pb + q] * tsc[b + r] * asx[p + q];
        }
    }
#else
    for (int b = 0; b < nb; b++) {
        const int16_t *wq = tab + (size_t)b * D;
        for (int p = 0; p < P; p++)
            lg[(size_t)p * ld + b] = (float)dot_i16(wq, ah + (size_t)p * D, al + (size_t)p * D, D) * tsc[b] * asx[p];
    }
#endif
}

/* 輸出層用 int16 整數核，還是「每 8 列現場還原成 fp32 小面板再走 fp32 核」（out_dequant＋panel_rows，不需要額外常駐記憶體）。
 * 整數核每 16 元素 2 madd＋2 add（對 fp32 的 2 FMA），位置數 P 大時比 fp32 面板慢；位置少時面板路徑還要付還原成本，整數核較快。
 * 交叉點（Ryzen 7 7700 輸出表段微基準，D=512、12,288 列、單緒，整數核 ÷ 面板路徑）：
 *   AVX2 整數核：P≤6 快，P=8 起慢（P=8 為 1.2–1.3 倍、P=16 為 1.5 倍）→ P≤6 用整數核；
 *   VNNI 整數核：P≤12 快或持平，P=16 起慢（1.25 倍）→ P≤12 用整數核（AVX512-VNNI 與 EVEX-256 實機量；AVX-VNNI VEX 本機無硬體，
 *   沒實機量，比照 EVEX-256 用同一門檻）。
 * 其他架構（NEON、SSE2 基線）維持整數核。位置數 P 是一次呼叫的輸出位置數；門檻寫死於此，不讀環境變數。 */
#define OUT_I16_MAX_P_AVX2 6
#define OUT_I16_MAX_P_VNNI 12
static int out_use_i16(int P) {
#if QSEL_AVX2
#if QSEL_VNNI
    return P <= (vnni_mode_pick() != 0 ? OUT_I16_MAX_P_VNNI : OUT_I16_MAX_P_AVX2);
#else
    return P <= OUT_I16_MAX_P_AVX2;
#endif
#else
    (void)P;
    return 1;
#endif
}

/* Rows [n0, n0+nr) of w as fp32, row-major [nr][k]; with nr < NT, zero rows up to NT. */
static void dequant(const q4mat *w, int n0, int nr, float *panel) {
    int kb = w->k / 16;
    if (w->f) {
        memcpy(panel, w->f + (size_t)n0 * w->k, (size_t)nr * w->k * 4);
        if (nr < NT) memset(panel + (size_t)nr * w->k, 0, (size_t)(NT - nr) * w->k * 4);
        return;
    }
    if (w->h) {
        h2f_n(w->h + (size_t)n0 * w->k, panel, nr * w->k);
        if (nr < NT) memset(panel + (size_t)nr * w->k, 0, (size_t)(NT - nr) * w->k * 4);
        return;
    }
    for (int r = 0; r < nr; r++) {
        const uint8_t *q = w->q + (size_t)(n0 + r) * kb * 8;
        const float *s = w->s + (size_t)(n0 + r) * kb;
        float *o = panel + (size_t)r * w->k;
#if QSEL_NEON
        /* two blocks (32 weights, 16 bytes) at a time; k % 32 == 0 */
        for (int b = 0; b < kb; b += 2, q += 16, o += 32) {
            uint8x16_t v = vld1q_u8(q);
            uint8x16x2_t z = vzipq_u8(vandq_u8(v, vdupq_n_u8(15)), vshrq_n_u8(v, 4));
            /* The upper bytes of binary16 {-8,...,7}. The low bytes are all zero.
             * Widen exactly before applying the original fp32 scale. */
            const uint8x16_t hi = {0xc8, 0xc7, 0xc6, 0xc5, 0xc4, 0xc2, 0xc0, 0xbc,
                                    0x00, 0x3c, 0x40, 0x42, 0x44, 0x45, 0x46, 0x47};
            uint8x16_t u0 = vqtbl1q_u8(hi, z.val[0]), u1 = vqtbl1q_u8(hi, z.val[1]);
            uint8x16_t zero = vdupq_n_u8(0);
            float16x8_t a0 = vreinterpretq_f16_u8(vzip1q_u8(zero, u0));
            float16x8_t a1 = vreinterpretq_f16_u8(vzip2q_u8(zero, u0));
            float16x8_t a2 = vreinterpretq_f16_u8(vzip1q_u8(zero, u1));
            float16x8_t a3 = vreinterpretq_f16_u8(vzip2q_u8(zero, u1));
            float32x2_t sc = vld1_f32(s + b);
            vst1q_f32(o + 0, vmulq_lane_f32(vcvt_f32_f16(vget_low_f16(a0)), sc, 0));
            vst1q_f32(o + 4, vmulq_lane_f32(vcvt_f32_f16(vget_high_f16(a0)), sc, 0));
            vst1q_f32(o + 8, vmulq_lane_f32(vcvt_f32_f16(vget_low_f16(a1)), sc, 0));
            vst1q_f32(o + 12, vmulq_lane_f32(vcvt_f32_f16(vget_high_f16(a1)), sc, 0));
            vst1q_f32(o + 16, vmulq_lane_f32(vcvt_f32_f16(vget_low_f16(a2)), sc, 1));
            vst1q_f32(o + 20, vmulq_lane_f32(vcvt_f32_f16(vget_high_f16(a2)), sc, 1));
            vst1q_f32(o + 24, vmulq_lane_f32(vcvt_f32_f16(vget_low_f16(a3)), sc, 1));
            vst1q_f32(o + 28, vmulq_lane_f32(vcvt_f32_f16(vget_high_f16(a3)), sc, 1));
        }
#else
        for (int b = 0; b < kb; b++, q += 8, o += 16) {
            float sc = s[b];
            for (int j = 0; j < 8; j++) {
                o[2 * j] = (float)((int)(q[j] & 15) - 8) * sc;
                o[2 * j + 1] = (float)((int)(q[j] >> 4) - 8) * sc;
            }
        }
#endif
    }
    if (nr < NT) memset(panel + (size_t)nr * w->k, 0, (size_t)(NT - nr) * w->k * 4);
}

static uint64_t xt_floats(uint64_t rows, uint64_t k) { return (rows + 7) / 8 * 8 * k; }

#ifndef QSEL_ACCELERATE
/* Activations go k-major in tiles of 8 rows: tile t is rows 8t..8t+7 as [k][8],
 * zero past the last row. Then a weight row is one vector per 4 k and is broadcast
 * lane by lane against 8 rows at once (outer product), which needs a quarter of the
 * loads of row-by-row dot products: that is what bounds an in-order core like A55. */

static void pack_x(const float *x, int ldx, int rows, int k, float *xt) {
    for (int t = 0; t < rows; t += 8) {
        float *o = xt + (size_t)t * k;
        int mw = rows - t < 8 ? rows - t : 8;
        for (int i = 0; i < mw; i++) {
            const float *r = x + (size_t)(t + i) * ldx;
            for (int p = 0; p < k; p++) o[(size_t)p * 8 + i] = r[p];
        }
        for (int i = mw; i < 8; i++)
            for (int p = 0; p < k; p++) o[(size_t)p * 8 + i] = 0;
    }
}

/* c[n*8 + m] = sum_p w[n][p] * xt[p][m], p < k, for 8 weight rows (stride ldw) and
 * the 8 (wide) or first 4 rows of one activation tile. k % 4 == 0. */
#if QSEL_NEON
#define LANE(acc, x, v, l) acc = vfmaq_laneq_f32(acc, x, v, l)
/* 8 weight rows x 8 activation rows: 16 accumulators, 8 weight vectors, 2 activation vectors */
static inline __attribute__((always_inline)) void kernel8(const float *w, int ldw, const float *xt, int k, float *c) {
    float32x4_t z = vdupq_n_f32(0);
    float32x4_t a0 = z, a1 = z, a2 = z, a3 = z, a4 = z, a5 = z, a6 = z, a7 = z;
    float32x4_t b0 = z, b1 = z, b2 = z, b3 = z, b4 = z, b5 = z, b6 = z, b7 = z;
    for (int p = 0; p < k; p += 4, w += 4) {
        float32x4_t v0 = vld1q_f32(w), v1 = vld1q_f32(w + ldw), v2 = vld1q_f32(w + 2 * ldw), v3 = vld1q_f32(w + 3 * ldw);
        float32x4_t v4 = vld1q_f32(w + 4 * ldw), v5 = vld1q_f32(w + 5 * ldw), v6 = vld1q_f32(w + 6 * ldw),
                    v7 = vld1q_f32(w + 7 * ldw);
#define STEP(l)                                                                                 \
    do {                                                                                        \
        float32x4_t xl = vld1q_f32(xt + (size_t)(p + l) * 8), xh = vld1q_f32(xt + (size_t)(p + l) * 8 + 4); \
        LANE(a0, xl, v0, l); LANE(b0, xh, v0, l); LANE(a1, xl, v1, l); LANE(b1, xh, v1, l);     \
        LANE(a2, xl, v2, l); LANE(b2, xh, v2, l); LANE(a3, xl, v3, l); LANE(b3, xh, v3, l);     \
        LANE(a4, xl, v4, l); LANE(b4, xh, v4, l); LANE(a5, xl, v5, l); LANE(b5, xh, v5, l);     \
        LANE(a6, xl, v6, l); LANE(b6, xh, v6, l); LANE(a7, xl, v7, l); LANE(b7, xh, v7, l);     \
    } while (0)
        STEP(0);
        STEP(1);
        STEP(2);
        STEP(3);
#undef STEP
    }
    vst1q_f32(c + 0, a0); vst1q_f32(c + 8, a1); vst1q_f32(c + 16, a2); vst1q_f32(c + 24, a3);
    vst1q_f32(c + 32, a4); vst1q_f32(c + 40, a5); vst1q_f32(c + 48, a6); vst1q_f32(c + 56, a7);
    vst1q_f32(c + 4, b0); vst1q_f32(c + 12, b1); vst1q_f32(c + 20, b2); vst1q_f32(c + 28, b3);
    vst1q_f32(c + 36, b4); vst1q_f32(c + 44, b5); vst1q_f32(c + 52, b6); vst1q_f32(c + 60, b7);
}

/* the same for the first 4 rows of a tile */
static inline __attribute__((always_inline)) void kernel4(const float *w, int ldw, const float *xt, int k, float *c) {
    float32x4_t z = vdupq_n_f32(0);
    float32x4_t a0 = z, a1 = z, a2 = z, a3 = z, a4 = z, a5 = z, a6 = z, a7 = z;
    for (int p = 0; p < k; p += 4, w += 4) {
        float32x4_t v0 = vld1q_f32(w), v1 = vld1q_f32(w + ldw), v2 = vld1q_f32(w + 2 * ldw), v3 = vld1q_f32(w + 3 * ldw);
        float32x4_t v4 = vld1q_f32(w + 4 * ldw), v5 = vld1q_f32(w + 5 * ldw), v6 = vld1q_f32(w + 6 * ldw),
                    v7 = vld1q_f32(w + 7 * ldw);
#define STEP(l)                                                                                 \
    do {                                                                                        \
        float32x4_t xl = vld1q_f32(xt + (size_t)(p + l) * 8);                                   \
        LANE(a0, xl, v0, l); LANE(a1, xl, v1, l); LANE(a2, xl, v2, l); LANE(a3, xl, v3, l);     \
        LANE(a4, xl, v4, l); LANE(a5, xl, v5, l); LANE(a6, xl, v6, l); LANE(a7, xl, v7, l);     \
    } while (0)
        STEP(0);
        STEP(1);
        STEP(2);
        STEP(3);
#undef STEP
    }
    z = vdupq_n_f32(0);
    vst1q_f32(c + 0, a0); vst1q_f32(c + 8, a1); vst1q_f32(c + 16, a2); vst1q_f32(c + 24, a3);
    vst1q_f32(c + 32, a4); vst1q_f32(c + 40, a5); vst1q_f32(c + 48, a6); vst1q_f32(c + 56, a7);
    for (int n = 0; n < 8; n++) vst1q_f32(c + n * 8 + 4, z);
}
#undef LANE

static void kernel(const float *w, int ldw, const float *xt, int k, int wide, float *c) {
    if (wide) kernel8(w, ldw, xt, k, c);
    else kernel4(w, ldw, xt, k, c);
}
#elif QSEL_AVX2
/* 8 列權重 x 一塊 8 列活化值：每個 k 讀一次活化值（8 列），權重逐列廣播；8 個累加器。
 * 跟一般 C 版本同樣的運算順序（每個 k 依序 FMA），只是 FMA 不另外捨入。 */
static void kernel(const float *w, int ldw, const float *xt, int k, int wide, float *c) {
    (void)wide;
    __m256 a0 = _mm256_setzero_ps(), a1 = a0, a2 = a0, a3 = a0, a4 = a0, a5 = a0, a6 = a0, a7 = a0;
    const float *w1 = w + ldw, *w2 = w + 2 * (size_t)ldw, *w3 = w + 3 * (size_t)ldw, *w4 = w + 4 * (size_t)ldw,
                *w5 = w + 5 * (size_t)ldw, *w6 = w + 6 * (size_t)ldw, *w7 = w + 7 * (size_t)ldw;
    for (int p = 0; p < k; p++) {
        __m256 xv = _mm256_loadu_ps(xt + (size_t)p * 8);
        a0 = _mm256_fmadd_ps(_mm256_broadcast_ss(w + p), xv, a0);
        a1 = _mm256_fmadd_ps(_mm256_broadcast_ss(w1 + p), xv, a1);
        a2 = _mm256_fmadd_ps(_mm256_broadcast_ss(w2 + p), xv, a2);
        a3 = _mm256_fmadd_ps(_mm256_broadcast_ss(w3 + p), xv, a3);
        a4 = _mm256_fmadd_ps(_mm256_broadcast_ss(w4 + p), xv, a4);
        a5 = _mm256_fmadd_ps(_mm256_broadcast_ss(w5 + p), xv, a5);
        a6 = _mm256_fmadd_ps(_mm256_broadcast_ss(w6 + p), xv, a6);
        a7 = _mm256_fmadd_ps(_mm256_broadcast_ss(w7 + p), xv, a7);
    }
    _mm256_storeu_ps(c, a0), _mm256_storeu_ps(c + 8, a1), _mm256_storeu_ps(c + 16, a2), _mm256_storeu_ps(c + 24, a3);
    _mm256_storeu_ps(c + 32, a4), _mm256_storeu_ps(c + 40, a5), _mm256_storeu_ps(c + 48, a6), _mm256_storeu_ps(c + 56, a7);
}

/* 雙塊核心：8 列權重 x 兩塊（各 8 列）活化值。權重分兩趟、每趟 4 列：4 列x2 塊＝8 個累加器＋2 個活化值＋1 個廣播
 * ＝11 個 ymm（8 列x2 塊要 16 個累加器，放不下）。每個 k：4 次廣播＋2 次活化值載入配 8 次 FMA＝0.75 次載入／FMA
 * （單塊核心 9/8＝1.125）。每個累加器仍是同一個輸出、k 依序、同樣的 FMA，結果逐位元相同。 */
static void kernel2(const float *w, int ldw, const float *xa, const float *xb, int k, float *ca, float *cb) {
    for (int r = 0; r < 8; r += 4) {
        const float *w0 = w + (size_t)r * ldw, *w1 = w0 + ldw, *w2 = w0 + 2 * (size_t)ldw, *w3 = w0 + 3 * (size_t)ldw;
        __m256 a0 = _mm256_setzero_ps(), a1 = a0, a2 = a0, a3 = a0, b0 = a0, b1 = a0, b2 = a0, b3 = a0;
        for (int p = 0; p < k; p++) {
            __m256 xv = _mm256_loadu_ps(xa + (size_t)p * 8), yv = _mm256_loadu_ps(xb + (size_t)p * 8), t;
            t = _mm256_broadcast_ss(w0 + p), a0 = _mm256_fmadd_ps(t, xv, a0), b0 = _mm256_fmadd_ps(t, yv, b0);
            t = _mm256_broadcast_ss(w1 + p), a1 = _mm256_fmadd_ps(t, xv, a1), b1 = _mm256_fmadd_ps(t, yv, b1);
            t = _mm256_broadcast_ss(w2 + p), a2 = _mm256_fmadd_ps(t, xv, a2), b2 = _mm256_fmadd_ps(t, yv, b2);
            t = _mm256_broadcast_ss(w3 + p), a3 = _mm256_fmadd_ps(t, xv, a3), b3 = _mm256_fmadd_ps(t, yv, b3);
        }
        float *oa = ca + r * 8, *ob = cb + r * 8;
        _mm256_storeu_ps(oa, a0), _mm256_storeu_ps(oa + 8, a1), _mm256_storeu_ps(oa + 16, a2), _mm256_storeu_ps(oa + 24, a3);
        _mm256_storeu_ps(ob, b0), _mm256_storeu_ps(ob + 8, b1), _mm256_storeu_ps(ob + 16, b2), _mm256_storeu_ps(ob + 24, b3);
    }
}

/* 窄尾塊核心：最後一塊只有 <=4 列活化值時，用 xmm（4 個 lane）算；8 列權重、8 個 xmm 累加器。
 * 活化值只讀前 4 個 lane；輸出 c[b*8+i] 的 i>=4 補 0（跟舊核心補 0 列的結果一致，且後面不使用）。 */
static void kernel_n4(const float *w, int ldw, const float *xt, int k, float *c) {
    __m128 a0 = _mm_setzero_ps(), a1 = a0, a2 = a0, a3 = a0, a4 = a0, a5 = a0, a6 = a0, a7 = a0;
    const float *w1 = w + ldw, *w2 = w + 2 * (size_t)ldw, *w3 = w + 3 * (size_t)ldw, *w4 = w + 4 * (size_t)ldw,
                *w5 = w + 5 * (size_t)ldw, *w6 = w + 6 * (size_t)ldw, *w7 = w + 7 * (size_t)ldw;
    for (int p = 0; p < k; p++) {
        __m128 xv = _mm_loadu_ps(xt + (size_t)p * 8);
        a0 = _mm_fmadd_ps(_mm_broadcast_ss(w + p), xv, a0);
        a1 = _mm_fmadd_ps(_mm_broadcast_ss(w1 + p), xv, a1);
        a2 = _mm_fmadd_ps(_mm_broadcast_ss(w2 + p), xv, a2);
        a3 = _mm_fmadd_ps(_mm_broadcast_ss(w3 + p), xv, a3);
        a4 = _mm_fmadd_ps(_mm_broadcast_ss(w4 + p), xv, a4);
        a5 = _mm_fmadd_ps(_mm_broadcast_ss(w5 + p), xv, a5);
        a6 = _mm_fmadd_ps(_mm_broadcast_ss(w6 + p), xv, a6);
        a7 = _mm_fmadd_ps(_mm_broadcast_ss(w7 + p), xv, a7);
    }
    __m128 z = _mm_setzero_ps();
    _mm_storeu_ps(c, a0), _mm_storeu_ps(c + 4, z), _mm_storeu_ps(c + 8, a1), _mm_storeu_ps(c + 12, z);
    _mm_storeu_ps(c + 16, a2), _mm_storeu_ps(c + 20, z), _mm_storeu_ps(c + 24, a3), _mm_storeu_ps(c + 28, z);
    _mm_storeu_ps(c + 32, a4), _mm_storeu_ps(c + 36, z), _mm_storeu_ps(c + 40, a5), _mm_storeu_ps(c + 44, z);
    _mm_storeu_ps(c + 48, a6), _mm_storeu_ps(c + 52, z), _mm_storeu_ps(c + 56, a7), _mm_storeu_ps(c + 60, z);
}
#elif defined(_MSC_VER)
static void kernel(const float *w, int ldw, const float *xt, int k, int wide, float *c) {
    /* MSVC has no vector extensions: plain loops, the same order of operations */
    float acc[8][8] = {{0}};
    for (int p = 0; p < k; p++) {
        const float *xv = xt + (size_t)p * 8;
        for (int n = 0; n < 8; n++) {
            float wv = w[(size_t)n * ldw + p];
            for (int m = 0; m < 8; m++) acc[n][m] += wv * xv[m];
        }
    }
    for (int n = 0; n < 8; n++) {
        memcpy(c + n * 8, acc[n], sizeof acc[n]);
        if (!wide)
            for (int m = 4; m < 8; m++) c[n * 8 + m] = 0;
    }
}
#else
static void kernel(const float *w, int ldw, const float *xt, int k, int wide, float *c) {
    /* portable (GCC/Clang vector extensions): the same order of operations */
    typedef float v8 __attribute__((vector_size(32)));
    v8 acc[8] = {{0}};
    for (int p = 0; p < k; p++) {
        v8 xv;
        memcpy(&xv, xt + (size_t)p * 8, sizeof xv);
        for (int n = 0; n < 8; n++) acc[n] += w[(size_t)n * ldw + p] * xv;
    }
    for (int n = 0; n < 8; n++) {
        memcpy(c + n * 8, &acc[n], sizeof acc[n]);
        if (!wide)
            for (int m = 4; m < 8; m++) c[n * 8 + m] = 0;
    }
}
#endif

/* Each dot product is summed in runs of KRUN and the runs added: a little closer to
 * exact than one running sum over all of k, for 64 adds per run. */
#define KRUN 128

/* y[m][n0+b] (+)= x[m] . panel[b] for all rows, b < nr, from packed xt */
static void store_rows(const float *c, int mw, int t, int nr, float *y, int ldy, int add) {
    for (int i = 0; i < mw; i++) {
        float *r = y + (size_t)(t + i) * ldy;
        if (add)
            for (int b = 0; b < nr; b++) r[b] += c[b * 8 + i];
        else
            for (int b = 0; b < nr; b++) r[b] = c[b * 8 + i];
    }
}

static void panel_rows(const float *xt, int rows, const float *panel, int nr, int k, float *y, int ldy, int add) {
    float c[64], part[64];
    for (int t = 0; t < rows; t += 8) {
        int mw = rows - t < 8 ? rows - t : 8;
        const float *xs = xt + (size_t)t * k;
#if QSEL_AVX2
        if (rows - t >= 16) { /* 剩 >=2 塊：兩塊共用一次權重廣播 */
            float c2[64], part2[64];
            const float *xs2 = xs + (size_t)8 * k;
            kernel2(panel, k, xs, xs2, k < KRUN ? k : KRUN, c, c2);
            for (int p = KRUN; p < k; p += KRUN) {
                kernel2(panel + p, k, xs + (size_t)p * 8, xs2 + (size_t)p * 8, k - p < KRUN ? k - p : KRUN, part, part2);
                for (int i = 0; i < 64; i++) c[i] += part[i], c2[i] += part2[i];
            }
            store_rows(c, 8, t, nr, y, ldy, add);
            store_rows(c2, 8, t + 8, nr, y, ldy, add);
            t += 8; /* 這一圈吃了兩塊 */
            continue;
        }
        if (mw <= 4) { /* 尾塊 <=4 列：窄核心 */
            kernel_n4(panel, k, xs, k < KRUN ? k : KRUN, c);
            for (int p = KRUN; p < k; p += KRUN) {
                kernel_n4(panel + p, k, xs + (size_t)p * 8, k - p < KRUN ? k - p : KRUN, part);
                for (int i = 0; i < 64; i++) c[i] += part[i];
            }
            store_rows(c, mw, t, nr, y, ldy, add);
            continue;
        }
#endif
        kernel(panel, k, xs, k < KRUN ? k : KRUN, mw > 4, c);
        for (int p = KRUN; p < k; p += KRUN) {
            kernel(panel + p, k, xs + (size_t)p * 8, k - p < KRUN ? k - p : KRUN, mw > 4, part);
            for (int i = 0; i < 64; i++) c[i] += part[i];
        }
        store_rows(c, mw, t, nr, y, ldy, add);
    }
}
#endif /* !QSEL_ACCELERATE */

static float dot(const float *a, const float *b, int n) {
#if QSEL_NEON
    float32x4_t s0 = vdupq_n_f32(0), s1 = s0;
    for (int i = 0; i < n; i += 8) {
        s0 = vfmaq_f32(s0, vld1q_f32(a + i), vld1q_f32(b + i));
        s1 = vfmaq_f32(s1, vld1q_f32(a + i + 4), vld1q_f32(b + i + 4));
    }
    return vaddvq_f32(vaddq_f32(s0, s1));
#elif QSEL_AVX2
    __m256 s0 = _mm256_setzero_ps(), s1 = s0;
    int i = 0;
    for (; i + 16 <= n; i += 16) {
        s0 = _mm256_fmadd_ps(_mm256_loadu_ps(a + i), _mm256_loadu_ps(b + i), s0);
        s1 = _mm256_fmadd_ps(_mm256_loadu_ps(a + i + 8), _mm256_loadu_ps(b + i + 8), s1);
    }
    for (; i < n; i += 8) s0 = _mm256_fmadd_ps(_mm256_loadu_ps(a + i), _mm256_loadu_ps(b + i), s0);
    s0 = _mm256_add_ps(s0, s1);
    __m128 h = _mm_add_ps(_mm256_castps256_ps128(s0), _mm256_extractf128_ps(s0, 1));
    h = _mm_add_ps(h, _mm_movehl_ps(h, h));
    return _mm_cvtss_f32(_mm_add_ss(h, _mm_shuffle_ps(h, h, 1)));
#else
    float s[4] = {0};
    for (int i = 0; i < n; i += 4)
        for (int l = 0; l < 4; l++) s[l] += a[i + l] * b[i + l];
    return (s[0] + s[2]) + (s[1] + s[3]);
#endif
}

/* LayerNormalization without bias. Mean and variance are taken in two passes in
 * double: against a float64 evaluation of the same graph this is about 3x closer
 * than onnxruntime is (and than float sums of x and x*x, which drift on long inputs). */
#if QSEL_AVX2
static inline double hsum4d(__m256d v) {
    __m128d h = _mm_add_pd(_mm256_castpd256_pd128(v), _mm256_extractf128_pd(v, 1));
    return _mm_cvtsd_f64(_mm_add_sd(h, _mm_unpackhi_pd(h, h)));
}
/* 同樣兩段 double，四個 lane 一起加（n % 8 == 0） */
static void layernorm(const float *x, const float *w, float *y, int n, float eps) {
    __m256d s0 = _mm256_setzero_pd(), s1 = s0;
    for (int i = 0; i < n; i += 8) {
        s0 = _mm256_add_pd(s0, _mm256_cvtps_pd(_mm_loadu_ps(x + i)));
        s1 = _mm256_add_pd(s1, _mm256_cvtps_pd(_mm_loadu_ps(x + i + 4)));
    }
    double mean = hsum4d(_mm256_add_pd(s0, s1)) / n;
    __m256d mv = _mm256_set1_pd(mean);
    s0 = s1 = _mm256_setzero_pd();
    for (int i = 0; i < n; i += 8) {
        __m256d d0 = _mm256_sub_pd(_mm256_cvtps_pd(_mm_loadu_ps(x + i)), mv);
        __m256d d1 = _mm256_sub_pd(_mm256_cvtps_pd(_mm_loadu_ps(x + i + 4)), mv);
        s0 = _mm256_fmadd_pd(d0, d0, s0);
        s1 = _mm256_fmadd_pd(d1, d1, s1);
    }
    double var = hsum4d(_mm256_add_pd(s0, s1));
    float m = (float)mean, den = (float)sqrt(var / n + eps);
    __m256 m8 = _mm256_set1_ps(m), d8 = _mm256_set1_ps(den);
    for (int i = 0; i < n; i += 8)
        _mm256_storeu_ps(y + i, _mm256_mul_ps(_mm256_div_ps(_mm256_sub_ps(_mm256_loadu_ps(x + i), m8), d8),
                                              _mm256_loadu_ps(w + i)));
}
#else
static void layernorm(const float *x, const float *w, float *y, int n, float eps) {
    double mean = 0, var = 0;
    for (int i = 0; i < n; i++) mean += x[i];
    mean /= n;
    for (int i = 0; i < n; i++) var += (x[i] - mean) * (x[i] - mean);
    float m = (float)mean, den = (float)sqrt(var / n + eps);
    for (int i = 0; i < n; i++) y[i] = (x[i] - m) / den * w[i];
}
#endif

static inline float gelu(float x) { return x * (0.5f * (erff(x / 1.41421354f) + 1.0f)); }

#if QSEL_NEON
/* libm's expf and erff cost 27 and 66 ns a call on a Cortex-A55; these take a few
 * ns per lane. exp: Cephes (within 1.4 ulp on the range used here, softmax inputs
 * <= 0); below -87.3 it is 0. erf: odd polynomial on |x| < 0.5 (fitted, within
 * 1e-7), else 1 - erfc with the Numerical Recipes erfcc fit (fractional error
 * 1.2e-7). GELU through it stays within 4.5e-7 of exact, as with libm's erff. */
static inline float32x4_t vexpq(float32x4_t x) {
    float32x4_t xc = vminq_f32(vmaxq_f32(x, vdupq_n_f32(-87.3f)), vdupq_n_f32(88.3f));
    float32x4_t n = vrndnq_f32(vmulq_f32(xc, vdupq_n_f32(1.44269504088896341f)));
    float32x4_t r = vfmsq_f32(xc, n, vdupq_n_f32(0.693359375f));
    r = vfmsq_f32(r, n, vdupq_n_f32(-2.12194440e-4f));
    float32x4_t p = vdupq_n_f32(1.9875691500e-4f);
    p = vfmaq_f32(vdupq_n_f32(1.3981999507e-3f), p, r);
    p = vfmaq_f32(vdupq_n_f32(8.3334519073e-3f), p, r);
    p = vfmaq_f32(vdupq_n_f32(4.1665795894e-2f), p, r);
    p = vfmaq_f32(vdupq_n_f32(1.6666665459e-1f), p, r);
    p = vfmaq_f32(vdupq_n_f32(5.0000001201e-1f), p, r);
    p = vaddq_f32(vfmaq_f32(r, p, vmulq_f32(r, r)), vdupq_n_f32(1.0f));
    int32x4_t e = vshlq_n_s32(vaddq_s32(vcvtq_s32_f32(n), vdupq_n_s32(127)), 23);
    float32x4_t y = vmulq_f32(p, vreinterpretq_f32_s32(e));
    return vbslq_f32(vcltq_f32(x, vdupq_n_f32(-87.3f)), vdupq_n_f32(0), y);
}

static inline float32x4_t verfq(float32x4_t x) {
    float32x4_t z = vabsq_f32(x), z2 = vmulq_f32(z, z);
    float32x4_t s = vdupq_n_f32(0.004730028100311756f);
    s = vfmaq_f32(vdupq_n_f32(-0.02676357887685299f), s, z2);
    s = vfmaq_f32(vdupq_n_f32(0.11282932758331299f), s, z2);
    s = vfmaq_f32(vdupq_n_f32(-0.37612614035606384f), s, z2);
    s = vfmaq_f32(vdupq_n_f32(1.128379225730896f), s, z2);
    s = vmulq_f32(s, z);
    float32x4_t t = vdivq_f32(vdupq_n_f32(1.0f), vfmaq_f32(vdupq_n_f32(1.0f), z, vdupq_n_f32(0.5f)));
    static const float c[10] = {0.17087277f, -0.82215223f, 1.48851587f, -1.13520398f, 0.27886807f,
                                -0.18628806f, 0.09678418f, 0.37409196f, 1.00002368f, -1.26551223f};
    float32x4_t q = vdupq_n_f32(c[0]);
    for (int i = 1; i < 10; i++) q = vfmaq_f32(vdupq_n_f32(c[i]), q, t);
    float32x4_t big = vsubq_f32(vdupq_n_f32(1.0f), vmulq_f32(t, vexpq(vsubq_f32(q, z2))));
    float32x4_t r = vbslq_f32(vcltq_f32(z, vdupq_n_f32(0.5f)), s, big);
    return vbslq_f32(vcltq_f32(x, vdupq_n_f32(0)), vnegq_f32(r), r);
}

static inline float32x4_t vgeluq(float32x4_t x) {
    float32x4_t e = verfq(vdivq_f32(x, vdupq_n_f32(1.41421354f)));
    return vmulq_f32(x, vmulq_f32(vdupq_n_f32(0.5f), vaddq_f32(e, vdupq_n_f32(1.0f))));
}
#endif

#if QSEL_AVX2
/* 上面 NEON 的 exp 與 erf 近似，8 個 lane */
static inline __m256 vexp8(__m256 x) {
    __m256 xc = _mm256_min_ps(_mm256_max_ps(x, _mm256_set1_ps(-87.3f)), _mm256_set1_ps(88.3f));
    __m256 n = _mm256_round_ps(_mm256_mul_ps(xc, _mm256_set1_ps(1.44269504088896341f)),
                               _MM_FROUND_TO_NEAREST_INT | _MM_FROUND_NO_EXC);
    __m256 r = _mm256_fnmadd_ps(n, _mm256_set1_ps(0.693359375f), xc);
    r = _mm256_fnmadd_ps(n, _mm256_set1_ps(-2.12194440e-4f), r);
    __m256 p = _mm256_set1_ps(1.9875691500e-4f);
    p = _mm256_fmadd_ps(p, r, _mm256_set1_ps(1.3981999507e-3f));
    p = _mm256_fmadd_ps(p, r, _mm256_set1_ps(8.3334519073e-3f));
    p = _mm256_fmadd_ps(p, r, _mm256_set1_ps(4.1665795894e-2f));
    p = _mm256_fmadd_ps(p, r, _mm256_set1_ps(1.6666665459e-1f));
    p = _mm256_fmadd_ps(p, r, _mm256_set1_ps(5.0000001201e-1f));
    p = _mm256_add_ps(_mm256_fmadd_ps(p, _mm256_mul_ps(r, r), r), _mm256_set1_ps(1.0f));
    __m256i e = _mm256_slli_epi32(_mm256_add_epi32(_mm256_cvtps_epi32(n), _mm256_set1_epi32(127)), 23);
    __m256 y = _mm256_mul_ps(p, _mm256_castsi256_ps(e));
    return _mm256_andnot_ps(_mm256_cmp_ps(x, _mm256_set1_ps(-87.3f), _CMP_LT_OQ), y);
}

static inline __m256 verf8(__m256 x) {
    __m256 sign = _mm256_set1_ps(-0.0f);
    __m256 z = _mm256_andnot_ps(sign, x), z2 = _mm256_mul_ps(z, z);
    __m256 s = _mm256_set1_ps(0.004730028100311756f);
    s = _mm256_fmadd_ps(s, z2, _mm256_set1_ps(-0.02676357887685299f));
    s = _mm256_fmadd_ps(s, z2, _mm256_set1_ps(0.11282932758331299f));
    s = _mm256_fmadd_ps(s, z2, _mm256_set1_ps(-0.37612614035606384f));
    s = _mm256_fmadd_ps(s, z2, _mm256_set1_ps(1.128379225730896f));
    s = _mm256_mul_ps(s, z);
    __m256 t = _mm256_div_ps(_mm256_set1_ps(1.0f), _mm256_fmadd_ps(z, _mm256_set1_ps(0.5f), _mm256_set1_ps(1.0f)));
    static const float c[10] = {0.17087277f, -0.82215223f, 1.48851587f, -1.13520398f, 0.27886807f,
                                -0.18628806f, 0.09678418f, 0.37409196f, 1.00002368f, -1.26551223f};
    __m256 q = _mm256_set1_ps(c[0]);
    for (int i = 1; i < 10; i++) q = _mm256_fmadd_ps(q, t, _mm256_set1_ps(c[i]));
    __m256 big = _mm256_fnmadd_ps(t, vexp8(_mm256_sub_ps(q, z2)), _mm256_set1_ps(1.0f));
    __m256 r = _mm256_blendv_ps(big, s, _mm256_cmp_ps(z, _mm256_set1_ps(0.5f), _CMP_LT_OQ));
    return _mm256_or_ps(r, _mm256_and_ps(sign, x));
}

static inline __m256 vgelu8(__m256 x) {
    __m256 e = verf8(_mm256_div_ps(x, _mm256_set1_ps(1.41421354f)));
    return _mm256_mul_ps(x, _mm256_mul_ps(_mm256_set1_ps(0.5f), _mm256_add_ps(e, _mm256_set1_ps(1.0f))));
}
#endif

/* x[i] = gelu(x[i]) */
static void gelu_n(float *x, int n) {
    int i = 0;
#if QSEL_NEON
    for (; i + 4 <= n; i += 4) vst1q_f32(x + i, vgeluq(vld1q_f32(x + i)));
#elif QSEL_AVX2
    for (; i + 8 <= n; i += 8) _mm256_storeu_ps(x + i, vgelu8(_mm256_loadu_ps(x + i)));
#endif
    for (; i < n; i++) x[i] = gelu(x[i]);
}

/* g[j] = gelu(u[j]) * u[n + j] */
static void geglu(const float *u, float *g, int n) {
    int j = 0;
#if QSEL_NEON
    for (; j + 4 <= n; j += 4) vst1q_f32(g + j, vmulq_f32(vgeluq(vld1q_f32(u + j)), vld1q_f32(u + n + j)));
#elif QSEL_AVX2
    for (; j + 8 <= n; j += 8)
        _mm256_storeu_ps(g + j, _mm256_mul_ps(vgelu8(_mm256_loadu_ps(u + j)), _mm256_loadu_ps(u + n + j)));
#endif
    for (; j < n; j++) g[j] = gelu(u[j]) * u[n + j];
}

static float maxf_n(const float *x, int n) {
    float top = -INFINITY;
    int i = 0;
#if QSEL_AVX2
    if (n >= 8) {
        __m256 v = _mm256_loadu_ps(x);
        for (i = 8; i + 8 <= n; i += 8) v = _mm256_max_ps(v, _mm256_loadu_ps(x + i));
        float t8[8];
        _mm256_storeu_ps(t8, v);
        for (int l = 0; l < 8; l++)
            if (t8[l] > top) top = t8[l];
    }
#endif
#if QSEL_NEON
    if (n >= 4) {
        float32x4_t v = vld1q_f32(x);
        for (i = 4; i + 4 <= n; i += 4) v = vmaxq_f32(v, vld1q_f32(x + i));
        top = vmaxvq_f32(v);
    }
#endif
    for (; i < n; i++)
        if (x[i] > top) top = x[i];
    return top;
}

/* sum of exp(x[i] - top); with store, x[i] becomes exp(x[i] - top) */
static float sumexp_n(float *x, int n, float top, int store) {
    float sum = 0;
    int i = 0;
#if QSEL_NEON
    float32x4_t acc = vdupq_n_f32(0), t = vdupq_n_f32(top);
    for (; i + 4 <= n; i += 4) {
        float32x4_t e = vexpq(vsubq_f32(vld1q_f32(x + i), t));
        if (store) vst1q_f32(x + i, e);
        acc = vaddq_f32(acc, e);
    }
    sum = vaddvq_f32(acc);
    for (; i < n; i++) {
        float e = vgetq_lane_f32(vexpq(vdupq_n_f32(x[i] - top)), 0);
        if (store) x[i] = e;
        sum += e;
    }
#else
#if QSEL_AVX2
    {
        __m256 acc = _mm256_setzero_ps(), t = _mm256_set1_ps(top);
        for (; i + 8 <= n; i += 8) {
            __m256 e = vexp8(_mm256_sub_ps(_mm256_loadu_ps(x + i), t));
            if (store) _mm256_storeu_ps(x + i, e);
            acc = _mm256_add_ps(acc, e);
        }
        float t8[8];
        _mm256_storeu_ps(t8, acc);
        sum = ((t8[0] + t8[4]) + (t8[2] + t8[6])) + ((t8[1] + t8[5]) + (t8[3] + t8[7]));
    }
#endif
    for (; i < n; i++) {
        float e = expf(x[i] - top);
        if (store) x[i] = e;
        sum += e;
    }
#endif
    return sum;
}

/* ---- matmul over a thread pool ---- */

typedef struct {
    const float *x, *xt; /* activations, row-major and packed */
    int rows, ldx;
    const q4mat *w;  /* or */
    const float *wf; /* fp32 [n][k], n % NT == 0 */
    int n, k;
    float *y;
    int ldy, add;
    float *panels; /* per thread ACC_NT*kmax */
    int kmax;
} mm_t;

#ifdef QSEL_ACCELERATE
static void mm_task(void *ctx, int t, int thread) {
    mm_t *j = ctx;
    int n0 = t * ACC_NT, nr = j->n - n0 < ACC_NT ? j->n - n0 : ACC_NT;
    const float *panel = j->wf + (size_t)n0 * j->k;
    if (j->w && j->w->f) {
        panel = j->w->f + (size_t)n0 * j->k; /* fp32：sgemm 直接讀 mmap 的 nr 列 */
    } else if (j->w) {
        float *p = j->panels + (size_t)thread * ACC_NT * j->kmax;
        for (int r = 0; r < nr; r += NT) dequant(j->w, n0 + r, nr - r < NT ? nr - r : NT, p + (size_t)r * j->k);
        panel = p;
    }
    cblas_sgemm(CblasRowMajor, CblasNoTrans, CblasTrans, j->rows, nr, j->k, 1.0f, j->x, j->ldx, panel, j->k,
                j->add ? 1.0f : 0.0f, j->y + n0, j->ldy);
}
#else
static void mm_task(void *ctx, int t, int thread) {
    mm_t *j = ctx;
    int n0 = t * NT, nr = j->n - n0 < NT ? j->n - n0 : NT;
    const float *panel;
    if (j->w && j->w->f && nr == NT) {
        panel = j->w->f + (size_t)n0 * j->k; /* fp32：直接讀 mmap 的 NT 列 */
    } else if (j->w) {
        float *p = j->panels + (size_t)thread * NT * j->kmax;
        dequant(j->w, n0, nr, p);
        panel = p;
    } else {
        panel = j->wf + (size_t)n0 * j->k;
    }
    panel_rows(j->xt, j->rows, panel, nr, j->k, j->y + n0, j->ldy, j->add);
}
#endif

typedef struct {
    float *panels;
    int kmax;
    float *xt;
} scratch_t;

enum { REPACK, SAME_X }; /* SAME_X: x is what the previous matmul packed, unchanged */

/* y[rows][n] (+)= x[rows][k] . w^T */
static void matmul(qsel_model *m, const scratch_t *s, int same, const float *x, int ldx, int rows, const q4mat *w,
                   const float *wf, int n, int k, float *y, int ldy, int add) {
#ifndef QSEL_ACCELERATE
    if (same != SAME_X) pack_x(x, ldx, rows, k, s->xt);
#else
    (void)same;
#endif
    mm_t j = {x, s->xt, rows, ldx, w, wf, n, k, y, ldy, add, s->panels, s->kmax};
    run(m, mm_task, &j, (n + ACC_NT - 1) / ACC_NT);
}

#if QSEL_NEON && !defined(QSEL_ACCELERATE)
/* Share one dispatch across three independent projections of the same packed X.
 * Model validation requires D % 32 == 0, so each has exactly D / NT tasks. */
static void qkv_task(void *ctx, int t, int thread) {
    mm_t *jobs = ctx;
    int count = jobs[0].n / NT;
    mm_task(jobs + t / count, t % count, thread);
}
#endif

/* ---- attention ---- */

typedef struct {
    qsel_model *m;
    const float *q, *k, *v;
    float *o;
    int L, first; /* 算 first..L-1 列的 query；key、value 是全部 L 列 */
    const int32_t *rowptr, *cols;
    float *rowbuf; /* per thread L */
} att_t;

static void att_task(void *ctx, int t, int thread) {
    att_t *a = ctx;
    qsel_model *m = a->m;
    int D = m->D, hd = m->hd, L = a->L;
    int blocks = (L - a->first + ATT_ROWS - 1) / ATT_ROWS;
    int h = t / blocks, i0 = a->first + (t % blocks) * ATT_ROWS;
    int i1 = i0 + ATT_ROWS < L ? i0 + ATT_ROWS : L;
    float *sc = a->rowbuf + (size_t)thread * L;
    for (int i = i0; i < i1; i++) {
        const float *qi = a->q + (size_t)i * D + h * hd;
        float *oi = a->o + (size_t)i * D + h * hd;
        int b = a->rowptr[i], e = a->rowptr[i + 1];
        for (int d = 0; d < hd; d++) oi[d] = 0;
        if (b == e) {
            /* Nothing allowed: onnxruntime then sees every score as float32-lowest
             * and weighs all keys equally. */
            for (int j = 0; j < L; j++) {
                const float *vj = a->v + (size_t)j * D + h * hd;
                for (int d = 0; d < hd; d++) oi[d] += vj[d] * (1.0f / (float)L);
            }
            continue;
        }
#if QSEL_NEON
        if (hd == 64) { /* the query and the output row stay in registers */
            float32x4_t qv[16];
            for (int d = 0; d < 16; d++) qv[d] = vld1q_f32(qi + 4 * d);
            for (int p = b; p < e; p++) {
                const float *kj = a->k + (size_t)a->cols[p] * D + h * hd;
                float32x4_t s0 = vmulq_f32(qv[0], vld1q_f32(kj)), s1 = vmulq_f32(qv[1], vld1q_f32(kj + 4));
                float32x4_t s2 = vmulq_f32(qv[2], vld1q_f32(kj + 8)), s3 = vmulq_f32(qv[3], vld1q_f32(kj + 12));
                for (int d = 4; d < 16; d += 4) {
                    s0 = vfmaq_f32(s0, qv[d], vld1q_f32(kj + 4 * d));
                    s1 = vfmaq_f32(s1, qv[d + 1], vld1q_f32(kj + 4 * d + 4));
                    s2 = vfmaq_f32(s2, qv[d + 2], vld1q_f32(kj + 4 * d + 8));
                    s3 = vfmaq_f32(s3, qv[d + 3], vld1q_f32(kj + 4 * d + 12));
                }
                sc[p - b] = vaddvq_f32(vaddq_f32(vaddq_f32(s0, s1), vaddq_f32(s2, s3))) * m->scale;
            }
            float mx = maxf_n(sc, e - b);
            float inv = 1.0f / sumexp_n(sc, e - b, mx, 1);
            float32x4_t ov[16];
            for (int d = 0; d < 16; d++) ov[d] = vdupq_n_f32(0);
            for (int p = b; p < e; p++) {
                float32x4_t wv = vdupq_n_f32(sc[p - b] * inv);
                const float *vj = a->v + (size_t)a->cols[p] * D + h * hd;
                for (int d = 0; d < 16; d++) ov[d] = vfmaq_f32(ov[d], vld1q_f32(vj + 4 * d), wv);
            }
            for (int d = 0; d < 16; d++) vst1q_f32(oi + 4 * d, ov[d]);
            continue;
        }
#endif
        for (int p = b; p < e; p++) sc[p - b] = dot(qi, a->k + (size_t)a->cols[p] * D + h * hd, hd) * m->scale;
        float mx = maxf_n(sc, e - b);
        float inv = 1.0f / sumexp_n(sc, e - b, mx, 1);
        for (int p = b; p < e; p++) {
            float w = sc[p - b] * inv;
            const float *vj = a->v + (size_t)a->cols[p] * D + h * hd;
            for (int d = 0; d < hd; d++) oi[d] += w * vj[d];
        }
    }
}

/* ---- output layer: log softmax over the vocabulary, streamed ---- */

typedef struct {
    qsel_model *m;
    const float *x, *xt; /* head output, row-major and packed */
    int P;
    float *mx, *sm;   /* [chunks][P] running max and sum of exp */
    const int32_t *tgt;    /* (vocabulary row, proj row, index in the target list), sorted */
    const int32_t *tstart; /* [chunks+1] */
    float *tlogit;         /* [R*N] */
    float *panels;
    float *logits; /* per thread P*VCHUNK */
    int kmax;
    const int16_t *ah, *al; /* v3：活化的 int16 split [P][D]；NULL＝輸出層走 fp32 面板 */
    const float *asx;       /* [P] */
} out_t;

/* 輸出層第 n0 .. n0+nr-1 列還原成 fp32 面板（nr ≤ NT 時其餘補零到 NT 列）。 */
static void out_dequant(const qsel_model *m, int n0, int nr, float *panel) {
    if (m->tab_q) {
        /* D 與縮放提到區域變數：迴圈裡讀 m->D 會被當成可能被 o[d] 的寫入改到，編譯器不向量化，整張表還原慢約 15 倍。 */
        const int D = m->D;
        for (int r = 0; r < nr; r++) {
            const int16_t *q = m->tab_q + (size_t)(n0 + r) * D;
            const float sc = m->tab_sc[n0 + r];
            float *o = panel + (size_t)r * D;
#if QSEL_AVX2
            /* D 是 32 的倍數（檔案載入時檢查）；(float)q × sc 逐元素運算與下面的純量版相同，結果位元相同 */
            const __m256 vs = _mm256_set1_ps(sc);
            for (int d = 0; d < D; d += 8)
                _mm256_storeu_ps(o + d, _mm256_mul_ps(_mm256_cvtepi32_ps(_mm256_cvtepi16_epi32(_mm_loadu_si128((const __m128i *)(q + d)))), vs));
#else
            for (int d = 0; d < D; d++) o[d] = (float)q[d] * sc;
#endif
        }
        if (nr < NT) memset(panel + (size_t)nr * D, 0, (size_t)(NT - nr) * D * 4);
        return;
    }
    dequant(&m->out, n0, nr, panel);
}

static void out_task(void *ctx, int c, int thread) {
    out_t *o = ctx;
    qsel_model *m = o->m;
    int P = o->P;
    int v0 = c * VCHUNK, v1 = v0 + VCHUNK < m->vocab ? v0 + VCHUNK : m->vocab;
    float *panel = o->panels + (size_t)thread * ACC_NT * o->kmax;
    float *lg = o->logits + (size_t)thread * P * VCHUNK;
    float *mx = o->mx + (size_t)c * P, *sm = o->sm + (size_t)c * P;
    int nv = v1 - v0;
    /* logits of the whole chunk for every row, then one max and one pass of exp per row */
    if (o->ah) { /* v3：int16 表與 int16 split 活化的精確整數點積 */
        out_i16(m->tab_q + (size_t)v0 * m->D, m->tab_sc + v0, m->D, nv, P, o->ah, o->al, o->asx, lg, VCHUNK);
    } else
#ifdef QSEL_ACCELERATE
    for (int n0 = v0; n0 < v1; n0 += ACC_NT) {
        int nr = v1 - n0 < ACC_NT ? v1 - n0 : ACC_NT;
        const float *pn = panel;
        if (m->out.f) pn = m->out.f + (size_t)n0 * m->D;
        else
            for (int r = 0; r < nr; r += NT) out_dequant(m, n0 + r, nr - r < NT ? nr - r : NT, panel + (size_t)r * m->D);
        cblas_sgemm(CblasRowMajor, CblasNoTrans, CblasTrans, P, nr, m->D, 1.0f, o->x, m->D, pn, m->D, 0.0f,
                    lg + (n0 - v0), VCHUNK);
    }
#else
    for (int n0 = v0; n0 < v1; n0 += NT) {
        int nr = v1 - n0 < NT ? v1 - n0 : NT;
        const float *pn = panel;
        if (m->out.f && nr == NT) pn = m->out.f + (size_t)n0 * m->D;
        else out_dequant(m, n0, nr, panel);
        panel_rows(o->xt, P, pn, nr, m->D, lg + (n0 - v0), VCHUNK, 0);
    }
#endif
    const float *bias = m->out_bias + v0;
    for (int p = 0; p < P; p++) {
        float *r = lg + (size_t)p * VCHUNK;
        for (int b = 0; b < nv; b++) r[b] += bias[b];
        float top = maxf_n(r, nv);
        mx[p] = top;
        sm[p] = top == -INFINITY ? 0 : sumexp_n(r, nv, top, 0);
    }
    for (int t = o->tstart[c]; t < o->tstart[c + 1]; t++) {
        const int32_t *e = o->tgt + 3 * t;
        o->tlogit[e[2]] = lg[(size_t)e[1] * VCHUNK + (e[0] - v0)];
    }
}

/* ---- workspace ---- */

typedef struct {
    size_t x, h, q, k, v, xt, act_h, act_l, act_s, mlp_up, mlp_gate, panels, rowbuf, cosv, sinv, rowptr, cols, tsort, tstart, tlogit, mx,
        sm, logits, total;
} layout_t;

static uint64_t al(uint64_t n) { return (n + 63) & ~(uint64_t)63; }

/* 各區段的大小與位移用 uint64_t 算：維度都有上限（MAX_L、D ≤ 4096、inter ≤ 16384、vocab ≤ 2^24、
 * threads ≤ 64、RN ≤ MAX_TARGETS），單項乘積不超過 2^34，合計也遠小於 2^64；但 32 位元平台的 size_t
 * 只有 32 位元，合計可能放不下。放不下時 total 設成 SIZE_MAX，配置一定失敗（QSEL_ENOMEM），
 * 不會配置一塊被截斷的小緩衝再寫出界。 */
static void plan(const qsel_model *m, int64_t L, int64_t P, int64_t RN, int64_t nnz, layout_t *w) {
    uint64_t D = (uint64_t)m->D, T = (uint64_t)m->threads, half = (uint64_t)m->hd / 2;
    uint64_t kmax = (uint64_t)(m->inter > m->D ? m->inter : m->D);
    uint64_t chunks = m->kind == QSEL_SELECT ? ((uint64_t)m->vocab + VCHUNK - 1) / VCHUNK : 0;
    uint64_t mrows = (uint64_t)(L < MLP_ROWS ? L : MLP_ROWS);
    uint64_t off = 0;
    memset(w, 0, sizeof *w);
#define AT(f, bytes) do { w->f = (size_t)off; off += al(bytes); } while (0)
    /* 輸出層還要讀 v，並使用矩陣乘法的轉置區和每執行緒的權重暫存。 */
    AT(v, (uint64_t)L * D * 4);
    {
        uint64_t a = xt_floats((uint64_t)L, D), b = xt_floats(mrows, (uint64_t)m->inter);
        AT(xt, (a > b ? a : b) * 4);
    }
    if (m->tab_q) { /* v3：輸出層的 int16 split 活化；與 v／xt／panels 同在 shared 之前的常駐區 */
        AT(act_h, (uint64_t)P * D * 2);
        AT(act_l, (uint64_t)P * D * 2);
        AT(act_s, (uint64_t)P * 4);
    }
    AT(panels, T * ACC_NT * kmax * 4);
    uint64_t shared = off;
    AT(x, (uint64_t)L * D * 4);
    AT(h, (uint64_t)L * D * 4);
    AT(rowbuf, T * (uint64_t)L * 4);
    AT(cosv, (uint64_t)L * half * 4);
    AT(sinv, (uint64_t)L * half * 4);
    AT(rowptr, ((uint64_t)L + 1) * 4);
    AT(cols, (uint64_t)nnz * 4);
    /* 每層先結束注意力才跑 MLP。最後一層跑完後，分類頭可再次使用 q、k。 */
    uint64_t scratch = off;
    AT(q, (uint64_t)L * D * 4);
    AT(k, (uint64_t)L * D * 4);
    uint64_t attention_end = off;
    off = scratch;
    AT(mlp_up, mrows * 2 * (uint64_t)m->inter * 4);
    AT(mlp_gate, mrows * (uint64_t)m->inter * 4);
    uint64_t layers_end = off > attention_end ? off : attention_end;
    /* 選字的詞表投影在上面各層結束後才開始。補標點沒有這一步。 */
    off = shared;
    if (m->kind == QSEL_SELECT) {
        AT(tsort, (uint64_t)RN * 3 * 4);
        AT(tstart, (chunks + 1) * 4);
        AT(tlogit, (uint64_t)RN * 4);
        AT(mx, chunks * (uint64_t)P * 4);
        AT(sm, chunks * (uint64_t)P * 4);
        AT(logits, T * (uint64_t)P * VCHUNK * 4);
    }
#undef AT
    if (off < layers_end) off = layers_end;
    w->total = off > SIZE_MAX ? SIZE_MAX : (size_t)off;
}

size_t qsel_workspace_bytes(const qsel_model *m, int64_t L, int64_t P, int64_t R, int64_t N) {
    layout_t w;
    plan(m, L, P, R * N, L * L, &w); /* upper bound: a full mask */
    return w.total;
}

/* ---- prefix cache ---- */

#define PC_TOK 5 /* id、base、tone、type、position */

/* rows 列 key、value 的 bytes（每列 layers × 2 × D 個 float）。rows ≤ MAX_L、layers ≤ 32、D ≤ 4096，
 * 最多 2^32：32 位元平台的 size_t 放不下，這時回傳 0，呼叫端當成配置失敗。 */
static int kv_bytes(const qsel_model *m, int rows, size_t *out) {
    uint64_t n = (uint64_t)rows * (uint64_t)m->layers * 2 * (uint64_t)m->D * 4;
    if (n > SIZE_MAX) return 0;
    *out = (size_t)n;
    return 1;
}

/* 快取現在佔的 bytes（放不下 size_t 時回報 SIZE_MAX；實際上配置不到這麼大）。 */
static size_t prefix_bytes(const qsel_model *m) {
    uint64_t r = (uint64_t)m->pc_rows;
    uint64_t n = (uint64_t)m->pc_alloc * (uint64_t)m->layers * 2 * (uint64_t)m->D * 4 + r * (PC_TOK * 8 + 4) + r * r;
    return n > SIZE_MAX ? SIZE_MAX : (size_t)n;
}

/* 這次呼叫前面幾列可以直接拿快取的 key、value。每一層只把一列跟遮罩允許的列混在一起，
 * 所以 [0, c) 這幾列在兩次呼叫算出來一樣的條件是：每一列在兩邊的輸入相同、遮罩在
 * [0, c) 內相同、兩次呼叫裡都不看 c 以後的列（前綴之後的列從沒影響過它們），而且至少
 * 看一列（整列遮掉的列要平均全部 L 列）。APP 的輸入（BOS、前文、SEP、最後一個音節之前
 * 的讀音，接著是候選樹，每個節點排在父節點後面）每一列只看自己和前面的列，所以這就是
 * 兩次輸入的共同前綴。 */
static int prefix_reuse(const qsel_model *m, const qsel_inputs *in, const int32_t *rowptr, const int32_t *cols) {
    int C = m->pc_rows, L = (int)in->L, lim = C < L ? C : L;
    int best = 0, reach = -1, diff = lim;
    for (int i = 0; i < lim; i++) {
        const int64_t *t = m->pc_tok + (size_t)i * PC_TOK;
        if (t[0] != in->ids[i] || t[1] != in->bases[i] || t[2] != in->tones[i] || t[3] != in->types[i] ||
            t[4] != in->positions[i] || rowptr[i] == rowptr[i + 1])
            break;
        int r = cols[rowptr[i + 1] - 1]; /* 欄照順序排：允許的最後一欄 */
        if (r > reach) reach = r;
        if (m->pc_reach[i] > reach) reach = m->pc_reach[i];
        const uint8_t *a = in->mask + (size_t)i * L, *b = m->pc_mask + (size_t)i * C;
        for (int j = 0; j < diff; j++)
            if ((a[j] != 0) != b[j]) {
                diff = j;
                break;
            }
        if (diff <= i) break; /* 遮罩在 [0, i] 內就不同：更長的前綴都不會相符 */
        if (reach <= i) best = i + 1;
    }
    return best;
}

/* 這次呼叫前面幾列（最多 max）留給下一次：每列至少看一列，且都不看最後一列之後。 */
static int prefix_keep(int max, int L, const int32_t *rowptr, const int32_t *cols) {
    int lim = max < L ? max : L, best = 0, reach = -1;
    for (int i = 0; i < lim; i++) {
        if (rowptr[i] == rowptr[i + 1]) break;
        int r = cols[rowptr[i + 1] - 1];
        if (r > reach) reach = r;
        if (reach <= i) best = i + 1;
    }
    return best;
}

int qsel_set_prefix_cache(qsel_model *m, int max_rows) {
    if (max_rows < 0 || max_rows > MAX_L || (max_rows > 0 && m->kind != QSEL_SELECT)) return QSEL_EINPUT;
    pthread_mutex_lock(&m->call);
    m->pc_max = max_rows;
    if (m->pc_rows > max_rows || max_rows == 0) prefix_free(m);
    pthread_mutex_unlock(&m->call);
    return QSEL_OK;
}

void qsel_prefix_info(qsel_model *m, int *reused, int *kept, size_t *bytes) {
    pthread_mutex_lock(&m->call);
    if (reused) *reused = m->pc_reused;
    if (kept) *kept = m->pc_rows;
    if (bytes) *bytes = prefix_bytes(m);
    pthread_mutex_unlock(&m->call);
}

/* ---- the forward pass ---- */

static int check(const qsel_model *m, const qsel_inputs *in) {
    int64_t L = in->L, P = in->P, R = in->R, N = in->N;
    if (L < 1 || L > MAX_L || P < 1 || P > L || R < 1 || N < 1 || R > MAX_TARGETS || N > MAX_TARGETS ||
        R * N > MAX_TARGETS)
        return QSEL_EINPUT;
    if (!in->ids || !in->bases || !in->tones || !in->types || !in->positions || !in->mask || !in->proj_pos ||
        !in->target_node || !in->target_ids)
        return QSEL_EINPUT;
    if (m->kind == QSEL_PUNCT) {
        for (int64_t i = 0; i < L; i++)
            if (in->ids[i] < 0 || in->ids[i] >= m->vocab || in->types[i] != 0) return QSEL_EINPUT;
    } else {
        for (int64_t i = 0; i < L; i++)
            if (in->ids[i] < 0 || in->ids[i] >= m->vocab || in->bases[i] < 0 || in->bases[i] >= m->n_bases ||
                in->tones[i] < 0 || in->tones[i] >= m->n_tones || in->types[i] < 0 || in->types[i] >= m->n_types)
                return QSEL_EINPUT;
    }
    for (int64_t i = 0; i < P; i++)
        if (in->proj_pos[i] < 0 || in->proj_pos[i] >= L) return QSEL_EINPUT;
    if (m->kind == QSEL_SELECT)
        for (int64_t i = 0; i < R * N; i++)
            if (in->target_node[i] < 0 || in->target_node[i] >= P || in->target_ids[i] < 0 ||
                in->target_ids[i] >= m->n_out)
                return QSEL_EINPUT;
    return QSEL_OK;
}

static int cmp_target(const void *a, const void *b) {
    const int32_t *x = a, *y = b;
    if (x[0] != y[0]) return x[0] < y[0] ? -1 : 1;
    return x[2] < y[2] ? -1 : x[2] > y[2];
}

static void rope(float *x, int L, int D, int hd, const float *cs, const float *sn) {
    int half = hd / 2;
    for (int i = 0; i < L; i++)
        for (int h = 0; h < D; h += hd) {
            float *r = x + (size_t)i * D + h;
            const float *c = cs + (size_t)i * half, *s = sn + (size_t)i * half;
            for (int j = 0; j < half; j++) {
                float a = r[j], b = r[j + half];
                r[j] = a * c[j] + -b * s[j];
                r[j + half] = b * c[j] + a * s[j];
            }
        }
}

/* 兩種模型共用的前向：骨幹之後，選字讀詞表輸出層的分數（scores），補標點跑分類頭（probs [P][n_cls]）。 */
static int forward(qsel_model *m, const qsel_inputs *in, float *scores, float *probs) {
    int rc = check(m, in);
    if (rc != QSEL_OK) return rc;
    int L = (int)in->L, P = (int)in->P, RN = (int)(in->R * in->N), D = m->D, hd = m->hd, NI = m->inter;
    int64_t nnz = 0;
    for (int64_t i = 0; i < (int64_t)L * L; i++) nnz += in->mask[i] != 0;
    layout_t w;
    plan(m, L, P, RN, nnz, &w);
    pthread_mutex_lock(&m->call);
    uint8_t *ws = malloc(w.total);
    if (!ws) {
        pthread_mutex_unlock(&m->call);
        return QSEL_ENOMEM;
    }
    float *x = (float *)(ws + w.x), *hb = (float *)(ws + w.h), *q = (float *)(ws + w.q), *k = (float *)(ws + w.k),
          *v = (float *)(ws + w.v), *up = (float *)(ws + w.mlp_up), *gate = (float *)(ws + w.mlp_gate);
    float *cs = (float *)(ws + w.cosv), *sn = (float *)(ws + w.sinv);
    int32_t *rowptr = (int32_t *)(ws + w.rowptr), *cols = (int32_t *)(ws + w.cols);
    int kmax = NI > D ? NI : D;
    scratch_t s = {(float *)(ws + w.panels), kmax, (float *)(ws + w.xt)};

    /* sparse mask rows */
    {
        int32_t n = 0;
        for (int i = 0; i < L; i++) {
            rowptr[i] = n;
            const uint8_t *r = in->mask + (size_t)i * L;
            for (int j = 0; j < L; j++)
                if (r[j]) cols[n++] = j;
        }
        rowptr[L] = n;
    }
    /* 投影位置可能重複或未排序。前綴重用和最後一層的輸出都以最早的投影位置為界。 */
    int first_proj = L;
    for (int p = 0; p < P; p++)
        if (in->proj_pos[p] < first_proj) first_proj = (int)in->proj_pos[p];
    /* [0, c) 列用上一次呼叫留下的 key、value（qsel_set_prefix_cache）；[0, keep) 列留給下一次。 */
    int c = 0, keep = 0;
    int64_t *ntok = NULL;
    uint8_t *nmask = NULL;
    int32_t *nreach = NULL;
    if (m->pc_max > 0) {
        int limit = first_proj < m->pc_max ? first_proj : m->pc_max;
        keep = prefix_keep(limit, L, rowptr, cols);
        if (m->pc_rows > 0) {
            c = prefix_reuse(m, in, rowptr, cols);
            if (c > keep) c = keep;
        }
        if (keep > m->pc_alloc) {
            size_t bytes;
            float *kv = kv_bytes(m, keep, &bytes) ? realloc(m->pc_kv, bytes) : NULL;
            if (kv) m->pc_kv = kv, m->pc_alloc = keep;
            else keep = prefix_keep(m->pc_alloc, L, rowptr, cols); /* 放得下的部分，仍 >= c */
        }
        if (keep > 0) {
            ntok = malloc((size_t)keep * PC_TOK * 8);
            nmask = malloc((size_t)keep * keep);
            nreach = malloc((size_t)keep * 4);
            if (!ntok || !nmask || !nreach) {
                free(ntok), free(nmask), free(nreach);
                ntok = NULL, nmask = NULL, nreach = NULL;
                keep = 0;
            }
        }
    }
    const size_t kvrow = (size_t)m->layers * 2 * D;
    int Lr = L - c; /* 要算的列數；>= 1，因為要投影的列一定算 */

    /* rotary tables */
    {
        int half = hd / 2;
        for (int i = c; i < L; i++) {
            float pos = (float)in->positions[i];
            for (int j = 0; j < half; j++) {
                float f = m->inv_freq[j] * pos;
                cs[(size_t)i * half + j] = cosf(f);
                sn[(size_t)i * half + j] = sinf(f);
            }
        }
    }
    /* embeddings */
    for (int i = c; i < L; i++) {
        float *e = hb + (size_t)i * D;
        int64_t ty = in->types[i];
        if (ty == m->reading_type) {
            const float *b = m->base_emb + (size_t)in->bases[i] * D, *t = m->tone_emb + (size_t)in->tones[i] * D;
            for (int d = 0; d < D; d++) e[d] = b[d] + t[d];
        } else {
            if (m->tab_q) {
                const int16_t *tq = m->tab_q + (size_t)in->ids[i] * D;
                float sc = m->tab_sc[in->ids[i]];
                for (int d = 0; d < D; d++) e[d] = (float)tq[d] * sc;
            } else {
                memcpy(e, m->dec_emb + (size_t)in->ids[i] * D, (size_t)D * 4);
            }
        }
        const float *te = m->type_emb + (size_t)ty * D;
        for (int d = 0; d < D; d++) e[d] += te[d];
        layernorm(e, m->emb_norm, x + (size_t)i * D, D, m->eps);
    }

    /* 每一列的運算不因同一塊、同一段裡有哪些列而變，所以只算 [c, L) 列跟算全部 L 列，
     * 這些列得到的位元相同。 */
    att_t at = {m, q, k, v, hb, L, c, rowptr, cols, (float *)(ws + w.rowbuf)};
    float *xc = x + (size_t)c * D, *hc = hb + (size_t)c * D;
    int half = hd / 2;
    for (int l = 0; l < m->layers; l++) {
        const layer_t *ly = &m->layer[l];
        const float *ain = xc;
        if (ly->attn_norm) {
            for (int i = c; i < L; i++) layernorm(x + (size_t)i * D, ly->attn_norm, hb + (size_t)i * D, D, m->eps);
            ain = hc;
        }
#if QSEL_NEON && !defined(QSEL_ACCELERATE)
        pack_x(ain, D, Lr, D, s.xt);
        mm_t jobs[3] = {
            {ain, s.xt, Lr, D, &ly->wq, NULL, D, D, q + (size_t)c * D, D, 0, s.panels, s.kmax},
            {ain, s.xt, Lr, D, &ly->wk, NULL, D, D, k + (size_t)c * D, D, 0, s.panels, s.kmax},
            {ain, s.xt, Lr, D, &ly->wv, NULL, D, D, v + (size_t)c * D, D, 0, s.panels, s.kmax},
        };
        run(m, qkv_task, jobs, 3 * (D / NT));
#else
        matmul(m, &s, REPACK, ain, D, Lr, &ly->wq, NULL, D, D, q + (size_t)c * D, D, 0);
        matmul(m, &s, SAME_X, ain, D, Lr, &ly->wk, NULL, D, D, k + (size_t)c * D, D, 0);
        matmul(m, &s, SAME_X, ain, D, Lr, &ly->wv, NULL, D, D, v + (size_t)c * D, D, 0);
#endif
        rope(q + (size_t)c * D, Lr, D, hd, cs + (size_t)c * half, sn + (size_t)c * half);
        rope(k + (size_t)c * D, Lr, D, hd, cs + (size_t)c * half, sn + (size_t)c * half);
        for (int i = 0; i < c; i++) {
            const float *r = m->pc_kv + i * kvrow + (size_t)2 * l * D;
            memcpy(k + (size_t)i * D, r, (size_t)D * 4);
            memcpy(v + (size_t)i * D, r + D, (size_t)D * 4);
        }
        for (int i = c; i < keep; i++) {
            float *r = m->pc_kv + i * kvrow + (size_t)2 * l * D;
            memcpy(r, k + (size_t)i * D, (size_t)D * 4);
            memcpy(r + D, v + (size_t)i * D, (size_t)D * 4);
        }
        /* 最後一層仍需要全部 K、V。算完並保存後，注意力輸出與 MLP 只影響各自的列，
         * 投影不會讀取 [c, first_proj)，可以略過。前面的層仍要產生下一層用的全部列。 */
        int first = l + 1 == m->layers ? first_proj : c;
        int rows = L - first;
        at.first = first;
        int att_tasks = m->heads * ((rows + ATT_ROWS - 1) / ATT_ROWS);
        run(m, att_task, &at, att_tasks); /* 寫 hb 的 [first, L) 列 */
        matmul(m, &s, REPACK, hb + (size_t)first * D, D, rows, &ly->wo, NULL, D, D,
               x + (size_t)first * D, D, 1);
        for (int i = first; i < L; i++) layernorm(x + (size_t)i * D, ly->mlp_norm, hb + (size_t)i * D, D, m->eps);
        /* even chunks, so that no chunk of a few rows dequantizes the MLP once more */
        int nchunks = (rows + MLP_ROWS - 1) / MLP_ROWS;
        int chunk = (rows + nchunks - 1) / nchunks;
        chunk = (chunk + 7) / 8 * 8 < MLP_ROWS ? (chunk + 7) / 8 * 8 : MLP_ROWS;
        for (int r0 = first; r0 < L; r0 += chunk) {
            int nr = L - r0 < chunk ? L - r0 : chunk;
            matmul(m, &s, REPACK, hb + (size_t)r0 * D, D, nr, &ly->up, NULL, 2 * NI, D, up, 2 * NI, 0);
            for (int i = 0; i < nr; i++) {
                const float *u = up + (size_t)i * 2 * NI;
                float *g = gate + (size_t)i * NI;
                geglu(u, g, NI);
            }
            matmul(m, &s, REPACK, gate, NI, nr, &ly->down, NULL, D, NI, x + (size_t)r0 * D, D, 1);
        }
    }
    if (m->pc_max > 0) {
        for (int i = 0; i < keep; i++) {
            int64_t *t = ntok + (size_t)i * PC_TOK;
            t[0] = in->ids[i], t[1] = in->bases[i], t[2] = in->tones[i], t[3] = in->types[i], t[4] = in->positions[i];
            for (int j = 0; j < keep; j++) nmask[(size_t)i * keep + j] = in->mask[(size_t)i * L + j] != 0;
            nreach[i] = cols[rowptr[i + 1] - 1];
        }
        free(m->pc_tok), free(m->pc_mask), free(m->pc_reach);
        m->pc_tok = ntok, m->pc_mask = nmask, m->pc_reach = nreach;
        m->pc_rows = keep;
        if (keep == 0) {
            free(m->pc_kv);
            m->pc_kv = NULL, m->pc_alloc = 0;
        } else if (keep < m->pc_alloc) { /* 這次沒留的部分還回去 */
            float *kv = realloc(m->pc_kv, (size_t)keep * kvrow * 4);
            if (kv) m->pc_kv = kv, m->pc_alloc = keep;
        }
    }
    m->pc_reused = c;

    /* head on the projected rows: q = final norm, k = dense, v = gelu + norm */
    for (int p = 0; p < P; p++) layernorm(x + (size_t)in->proj_pos[p] * D, m->final_norm, q + (size_t)p * D, D, m->eps);
    matmul(m, &s, REPACK, q, D, P, NULL, m->head_dense, D, D, k, D, 0);
    for (int p = 0; p < P; p++) {
        float *r = k + (size_t)p * D;
        gelu_n(r, D);
        layernorm(r, m->head_norm, v + (size_t)p * D, D, m->eps);
    }

    if (m->kind == QSEL_PUNCT) {
        /* 分類頭：h = gelu(v·W1ᵀ + b1)，logits = h·W2ᵀ + b2，再 softmax；都是 fp32，同 onnxruntime 的 Gemm 與 Softmax */
        int C = m->n_cls;
        matmul(m, &s, REPACK, v, D, P, &m->cls1, NULL, D, D, k, D, 0);
        for (int p = 0; p < P; p++) {
            float *r = k + (size_t)p * D;
            for (int d = 0; d < D; d++) r[d] += m->cls1_b[d];
            gelu_n(r, D);
        }
        float *lg = q; /* q 這時已經用完：P * C <= L * D */
        matmul(m, &s, REPACK, k, D, P, &m->cls2, NULL, C, D, lg, C, 0);
        for (int p = 0; p < P; p++) {
            float *r = lg + (size_t)p * C, *o = probs + (size_t)p * C, top = -INFINITY, sum = 0;
            for (int c = 0; c < C; c++) {
                r[c] += m->cls2_b[c];
                if (r[c] > top) top = r[c];
            }
            for (int c = 0; c < C; c++) sum += o[c] = expf(r[c] - top);
            for (int c = 0; c < C; c++) o[c] /= sum;
        }
        free(ws);
        pthread_mutex_unlock(&m->call);
        return QSEL_OK;
    }

    /* targets sorted by vocabulary row, then streamed with the vocabulary */
    int chunks = (m->vocab + VCHUNK - 1) / VCHUNK;
    int32_t *ts = (int32_t *)(ws + w.tsort), *tstart = (int32_t *)(ws + w.tstart);
    for (int i = 0; i < RN; i++) {
        ts[3 * i] = (int32_t)m->out_ids[in->target_ids[i]];
        ts[3 * i + 1] = (int32_t)in->target_node[i];
        ts[3 * i + 2] = i;
    }
    qsort(ts, (size_t)RN, 12, cmp_target);
    for (int c = 0, t = 0; c <= chunks; c++) {
        while (t < RN && ts[3 * t] < c * VCHUNK) t++;
        tstart[c] = t;
    }
    tstart[chunks] = RN;
    float *tlogit = (float *)(ws + w.tlogit), *mx = (float *)(ws + w.mx), *sm = (float *)(ws + w.sm);
#ifndef QSEL_ACCELERATE
    pack_x(v, D, P, D, s.xt);
#endif
    out_t ot = {m, v, s.xt, P, mx, sm, ts, tstart, tlogit, s.panels, (float *)(ws + w.logits), kmax, NULL, NULL, NULL};
    if (m->tab_q && out_use_i16(P)) { /* 每個位置的活化量成 int16 split；有非有限值就整個呼叫改走 fp32 面板 */
        int16_t *ah = (int16_t *)(ws + w.act_h), *al_ = (int16_t *)(ws + w.act_l);
        float *asx = (float *)(ws + w.act_s);
        int ok = 1;
        for (int p = 0; p < P && ok; p++) ok = quant_act(v + (size_t)p * D, D, ah + (size_t)p * D, al_ + (size_t)p * D, asx + p) == 0;
        if (ok) ot.ah = ah, ot.al = al_, ot.asx = asx;
    }
    run(m, out_task, &ot, chunks);

    /* merge the chunks in a fixed order: log p = (x - max) - log(sum exp(x - max)) */
    /* 所有輸出工作均已結束，logits 至少有 P * VCHUNK 個 float。 */
    float *lse_max = ot.logits, *lse_log = ot.logits + P;
    for (int p = 0; p < P; p++) {
        float top = -INFINITY;
        for (int c = 0; c < chunks; c++)
            if (mx[(size_t)c * P + p] > top) top = mx[(size_t)c * P + p];
        float sum = 0;
        for (int c = 0; c < chunks; c++)
            if (mx[(size_t)c * P + p] != -INFINITY) sum += sm[(size_t)c * P + p] * expf(mx[(size_t)c * P + p] - top);
        lse_max[p] = top;
        lse_log[p] = logf(sum);
    }
    int N = (int)in->N;
    for (int r = 0; r < (int)in->R; r++) {
        double acc = 0; /* up to 32 terms of a score near -400: sum in double */
        for (int j = 0; j < N; j++) {
            int i = r * N + j;
            int p = (int)in->target_node[i];
            acc += ((double)tlogit[i] - lse_max[p]) - lse_log[p];
        }
        scores[r] = (float)acc;
    }
    free(ws);
    pthread_mutex_unlock(&m->call);
    return QSEL_OK;
}

int qsel_score(qsel_model *m, const qsel_inputs *in, float *scores) {
    if (m->kind != QSEL_SELECT) return QSEL_EINPUT;
    return forward(m, in, scores, NULL);
}

int qsel_punct(qsel_model *m, const int64_t *ids, int64_t L, float *probs) {
    if (m->kind != QSEL_PUNCT || !ids || !probs || L < 1 || L > QSEL_PUNCT_MAX_L) return QSEL_EINPUT;
    /* 雙向 encoder：位置 0..L-1、每一列看全部的列、每一列都要輸出 */
    size_t n = (size_t)L;
    int64_t *v = calloc(n * 6, 8);
    uint8_t *mask = malloc(n * n);
    if (!v || !mask) {
        free(v), free(mask);
        return QSEL_ENOMEM;
    }
    memset(mask, 1, n * n);
    qsel_inputs in = {.L = L, .P = L, .R = 1, .N = 1, .ids = ids, .bases = v, .tones = v, .types = v,
                      .positions = v + n, .mask = mask, .proj_pos = v + n, .target_node = v, .target_ids = v};
    for (size_t i = 0; i < n; i++) v[n + i] = (int64_t)i;
    int rc = forward(m, &in, NULL, probs);
    free(v), free(mask);
    return rc;
}

int qsel_kind(const qsel_model *m) { return m->kind; }
int qsel_classes(const qsel_model *m) { return m->kind == QSEL_PUNCT ? m->n_cls : 0; }

int qsel_score_packed(qsel_model *m, const void *buf, size_t len, float *scores, size_t cap, size_t *n) {
    int64_t hdr[4];
    if (!buf || len < sizeof hdr) return QSEL_EINPUT;
    memcpy(hdr, buf, sizeof hdr);
    int64_t L = hdr[0], P = hdr[1], R = hdr[2], N = hdr[3];
    if (L < 1 || L > MAX_L || P < 1 || P > L || R < 1 || N < 1 || R > MAX_TARGETS || N > MAX_TARGETS ||
        R * N > MAX_TARGETS)
        return QSEL_EINPUT;
    uint64_t words = 4 + 5 * (uint64_t)L + (uint64_t)P + 2 * (uint64_t)(R * N);
    if (len != words * 8 + (uint64_t)L * L) return QSEL_EINPUT;
    if (n) *n = (size_t)R;
    if ((uint64_t)R > cap) return QSEL_EINPUT;
    const uint8_t *b = buf;
    int64_t *w = NULL;
    const int64_t *v;
    if ((uintptr_t)b % 8) { /* int64 loads need alignment in C: copy the words */
        w = malloc(words * 8);
        if (!w) return QSEL_ENOMEM;
        memcpy(w, b, words * 8);
        v = w;
    } else {
        v = (const int64_t *)(const void *)b;
    }
    v += 4;
    qsel_inputs in = {.L = L, .P = P, .R = R, .N = N};
    in.ids = v, v += L;
    in.bases = v, v += L;
    in.tones = v, v += L;
    in.types = v, v += L;
    in.positions = v, v += L;
    in.proj_pos = v, v += P;
    in.target_node = v, v += R * N;
    in.target_ids = v;
    in.mask = b + words * 8;
    int rc = qsel_score(m, &in, scores);
    free(w);
    return rc;
}
