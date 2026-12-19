/* 0c-neural：0c-server 的原生神經 worker（取代 sequence_runtime.py 與 punct_runtime.py）。一個行程跑一個 qsel 模型。
 *
 *   0c-neural --model <model.qsel> --threads <1–8> [--prefix-rows <0–4096>]
 *
 * 協定（stdin／stdout，二進位，小端）：每個框架是 u32 長度＋內容。
 *
 *   啟動：開檔、暖機（跑一次固定的小輸入，把權重頁讀進來）後送 ready：
 *     "0CNEURAL" u32 協定版本(1) u32 種類(0 選字、1 補標點) u32 類別數 u32 AVX2(0/1)
 *     u8[32] 資料段 SHA-256（檔頭記的）u8[32] 來源 model.onnx 的 SHA-256（檔頭記的）
 *   請求：u32 序號 u8 動作，接著
 *     動作 1（選字）：qsel_score_packed 的位元組（APP mobile/neural Pack 的格式）
 *     動作 2（補標點）：u32 L、int64 ids[L]
 *   回覆：u32 序號 u8 狀態（0 成功、其他是 QSEL_E*），成功時接著
 *     動作 1：u32 R、float32 scores[R]
 *     動作 2：u32 L、u32 C、float32 probs[L][C]
 *
 * 輸入不合法（QSEL_EINPUT）只回狀態，worker 繼續服務；其他錯誤回狀態後結束。stdin 關閉就結束。
 * 不讀環境變數以外的設定、不寫檔、不連網；stderr 只在啟動失敗時寫一行原因（不含使用者文字）。 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN
#include <fcntl.h>
#include <io.h>
#include <windows.h>
#elif defined(QSEL_WORKER_TEST)
#include <pthread.h>
#include <sys/socket.h>
#include <unistd.h>
#elif defined(__APPLE__)
#include <dispatch/dispatch.h>
#endif

#include "qsel.h"

#if defined(QSEL_WORKER_TEST) && defined(_WIN32)
#error "測試建置的壓力注入只在 POSIX（make test）"
#endif
#ifdef QSEL_WORKER_TEST
#define QSEL_WORKER_INFO 1 /* 動作 3：回報前綴快取。單獨定義時保留平台通知，用來驗證真的通知 */
#endif

#ifndef QSEL_SOURCE_SHA
#define QSEL_SOURCE_SHA "unknown"
#endif
/* 建置時原始碼（worker.c、qsel.c 與它們的標頭）的 SHA-256，Makefile 與 build_windows.cmd 算好傳入。
 * 打包時 scripts/hf_models.py 核對出貨的 worker 是這份原始碼建的；`0c-neural --source` 印出來。 */
static const char source_tag[] = "0CNEURAL-SOURCE:" QSEL_SOURCE_SHA;

#define PROTOCOL 1
#define MAX_FRAME (64u << 20) /* 選字的遮罩是 L*L bytes；L 最多 4096 */

static int read_full(void *p, size_t n) { return fread(p, 1, n, stdin) == n; }

/* 記憶體壓力：通知一到就停用並釋放前綴快取，閒置等下一鍵時也一樣；壓力解除再開回，下一鍵重新建立。
 * qsel_set_prefix_cache 跟推論共用 handle 的鎖，所以通知只會等這次呼叫結束，不會在推論中途拿走 KV。
 * 權重是唯讀映射，OS 自己會回收，這裡不驅逐，下一鍵不必從磁碟讀回；也不縮短 64 字前文。
 * 一個 worker 只有一個模型；沒有通知可用時沿用啟動設定。 */
#if defined(QSEL_WORKER_TEST) || defined(_WIN32) || defined(__APPLE__)
#define PRESSURE_MONITOR 1
typedef struct {
    qsel_model *m;
    int prefix;
} pressure_target;

static void pressure_apply(const pressure_target *t, int low) { qsel_set_prefix_cache(t->m, low ? 0 : t->prefix); }

#if defined(QSEL_WORKER_TEST)
/* 測試建置（make test）：以環境變數 ZC_NEURAL_TEST_PRESSURE_FD 給的 socket 注入通知，'1' 有壓力、'0' 解除，
 * 處理完回寫同一個位元組。
 * 走跟平台通知相同的 pressure_apply；動作 3（QSEL_WORKER_INFO）回報前綴快取的狀態。出貨的 worker 沒有這兩項。 */
typedef struct {
    pressure_target t;
    int fd;
    pthread_t thread;
} pressure_monitor;

static void *pressure_loop(void *arg) {
    pressure_monitor *p = arg;
    char c;
    while (read(p->fd, &c, 1) == 1 && (pressure_apply(&p->t, c == '1'), write(p->fd, &c, 1) == 1)) {
    }
    return NULL;
}

static pressure_monitor *monitor_start(pressure_target t) {
    const char *fd = getenv("ZC_NEURAL_TEST_PRESSURE_FD");
    pressure_monitor *p = fd ? calloc(1, sizeof *p) : NULL;
    if (!p) return NULL;
    p->t = t;
    p->fd = atoi(fd);
    if (pthread_create(&p->thread, NULL, pressure_loop, p)) {
        free(p);
        return NULL;
    }
    return p;
}

static void monitor_stop(pressure_monitor *p) {
    shutdown(p->fd, SHUT_RDWR); /* 叫醒阻塞的 read */
    pthread_join(p->thread, NULL);
    close(p->fd);
    free(p);
}
#elif defined(_WIN32)
/* 低記憶體與高記憶體通知是狀態型的 handle：低的時候放掉快取，等到高（預設是低門檻的三倍）才開回，
 * 兩個門檻之間不來回切換，也不用輪詢。 */
typedef struct {
    pressure_target t;
    HANDLE low, high, quit, thread;
} pressure_monitor;

static DWORD WINAPI pressure_loop(void *arg) {
    pressure_monitor *p = arg;
    for (;;) {
        HANDLE low[2] = {p->quit, p->low}, high[2] = {p->quit, p->high};
        if (WaitForMultipleObjects(2, low, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) return 0;
        pressure_apply(&p->t, 1);
        if (WaitForMultipleObjects(2, high, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) return 0;
        pressure_apply(&p->t, 0);
    }
}

static void monitor_free(pressure_monitor *p) {
    if (p->thread) {
        SetEvent(p->quit);
        WaitForSingleObject(p->thread, INFINITE);
        CloseHandle(p->thread);
    }
    if (p->quit) CloseHandle(p->quit);
    if (p->high) CloseHandle(p->high);
    if (p->low) CloseHandle(p->low);
    free(p);
}

static pressure_monitor *monitor_start(pressure_target t) {
    pressure_monitor *p = calloc(1, sizeof *p);
    if (!p) return NULL;
    p->t = t;
    p->low = CreateMemoryResourceNotification(LowMemoryResourceNotification);
    p->high = CreateMemoryResourceNotification(HighMemoryResourceNotification);
    p->quit = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (p->low && p->high && p->quit) p->thread = CreateThread(NULL, 64 << 10, pressure_loop, p, 0, NULL);
    if (!p->thread) {
        monitor_free(p);
        return NULL;
    }
    return p;
}

static void monitor_stop(pressure_monitor *p) { monitor_free(p); }
#elif defined(__APPLE__)
/* 記憶體壓力事件在自己的序列佇列上處理；停止時取消後排一個空工作，等進行中的處理結束才關模型。 */
typedef struct {
    pressure_target t;
    dispatch_queue_t queue;
    dispatch_source_t source;
} pressure_monitor;

static void pressure_changed(void *arg) {
    pressure_monitor *p = arg;
    unsigned long level = dispatch_source_get_data(p->source);
    pressure_apply(&p->t, (level & (DISPATCH_MEMORYPRESSURE_WARN | DISPATCH_MEMORYPRESSURE_CRITICAL)) != 0);
}

static void drained(void *arg) { (void)arg; }

static pressure_monitor *monitor_start(pressure_target t) {
    pressure_monitor *p = calloc(1, sizeof *p);
    if (!p) return NULL;
    p->t = t;
    p->queue = dispatch_queue_create("com.biggo.0c.neural.pressure", DISPATCH_QUEUE_SERIAL);
    p->source = p->queue ? dispatch_source_create(DISPATCH_SOURCE_TYPE_MEMORYPRESSURE, 0,
        DISPATCH_MEMORYPRESSURE_NORMAL | DISPATCH_MEMORYPRESSURE_WARN | DISPATCH_MEMORYPRESSURE_CRITICAL, p->queue) : NULL;
    if (!p->source) {
        if (p->queue) dispatch_release(p->queue);
        free(p);
        return NULL;
    }
    dispatch_set_context(p->source, p);
    dispatch_source_set_event_handler_f(p->source, pressure_changed);
    dispatch_resume(p->source);
    return p;
}

static void monitor_stop(pressure_monitor *p) {
    dispatch_source_cancel(p->source);
    dispatch_sync_f(p->queue, NULL, drained);
    dispatch_release(p->source);
    dispatch_release(p->queue);
    free(p);
}
#endif
#endif /* PRESSURE_MONITOR */

static int write_frame(const void *a, size_t na, const void *b, size_t nb) {
    uint32_t len = (uint32_t)(na + nb);
    if (fwrite(&len, 4, 1, stdout) != 1 || (na && fwrite(a, 1, na, stdout) != na) || (nb && fwrite(b, 1, nb, stdout) != nb))
        return 0;
    return fflush(stdout) == 0;
}

static int fail(const char *what, int rc) {
    fprintf(stderr, "0c-neural: %s: %s\n", what, rc ? qsel_strerror(rc) : "bad arguments");
    return 1;
}

/* 暖機：固定的小輸入，碰到每一層的權重與輸出層（不含任何使用者文字） */
static int warm(qsel_model *m) {
    if (qsel_kind(m) == QSEL_PUNCT) {
        int64_t ids[4] = {1, 7, 8, 9};
        float probs[4 * 64];
        return qsel_punct(m, ids, 4, probs);
    }
    /* BOS SEP 讀音 OUT，候選一個字 */
    int64_t ids[4] = {1, 2, 0, 3}, bases[4] = {0, 0, 2, 2}, tones[4] = {0, 0, 1, 1}, types[4] = {0, 0, 1, 0};
    int64_t pos[4] = {0, 1, 2, 3}, proj[1] = {3}, tnode[1] = {0}, tid[1] = {2};
    uint8_t mask[16];
    for (int i = 0; i < 4; i++)
        for (int j = 0; j < 4; j++) mask[i * 4 + j] = j <= i;
    qsel_inputs in = {4, 1, 1, 1, ids, bases, tones, types, pos, mask, proj, tnode, tid};
    float s;
    return qsel_score(m, &in, &s);
}

/* 模型路徑是 UTF-8（Windows 由 wmain 轉來，使用者目錄有中文也行） */
static FILE *open_model(const char *path) {
#ifdef _WIN32
    wchar_t w[4096];
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, w, 4096)) return NULL;
    return _wfopen(w, L"rb");
#else
    return fopen(path, "rb");
#endif
}

static int run(int argc, char **argv) {
    if (argc == 2 && !strcmp(argv[1], "--source")) {
        puts(source_tag + 16);
        return 0;
    }
    const char *model = NULL;
    int threads = 1, prefix = 0;
    for (int i = 1; i + 1 < argc; i += 2) {
        if (!strcmp(argv[i], "--model")) model = argv[i + 1];
        else if (!strcmp(argv[i], "--threads")) threads = atoi(argv[i + 1]);
        else if (!strcmp(argv[i], "--prefix-rows")) prefix = atoi(argv[i + 1]);
        else return fail("unknown argument", 0);
    }
    if (!model || argc % 2 == 0 || threads < 1 || threads > 8 || prefix < 0 || prefix > 4096) return fail("arguments", 0);
#ifdef _WIN32
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);
#endif
    /* 檔頭記的兩個雜湊（qsel_open 已驗 CRC；這裡只是回報給宿主核對） */
    uint8_t hdr[104];
    FILE *f = open_model(model);
    if (!f) return fail("open", QSEL_EIO);
    size_t got = fread(hdr, 1, sizeof hdr, f);
    fclose(f);
    if (got != sizeof hdr) return fail("open", QSEL_EFORMAT);
    qsel_model *m;
    int rc = qsel_open(model, NULL, threads, &m);
    if (rc) return fail("open", rc);
    if (prefix && qsel_kind(m) == QSEL_SELECT && (rc = qsel_set_prefix_cache(m, prefix))) return fail("prefix cache", rc);
    if ((rc = warm(m))) return fail("warm-up", rc);

    uint8_t ready[8 + 16 + 64];
    uint32_t v[4] = {PROTOCOL, (uint32_t)qsel_kind(m), (uint32_t)qsel_classes(m), 0};
#if defined(__x86_64__) || defined(_M_X64)
    v[3] = (uint32_t)qsel_uses_avx2();
#endif
    memcpy(ready, "0CNEURAL", 8);
    memcpy(ready + 8, v, 16);
    memcpy(ready + 24, hdr + 40, 64);
    if (!write_frame(ready, sizeof ready, NULL, 0)) return 1;

    uint8_t *buf = NULL, *out = NULL;
    size_t cap = 0, ocap = 0;
#ifdef PRESSURE_MONITOR
    pressure_monitor *monitor = prefix && qsel_kind(m) == QSEL_SELECT ? monitor_start((pressure_target){m, prefix}) : NULL;
#endif
    for (;;) {
        uint32_t len;
        if (!read_full(&len, 4)) break; /* stdin 關閉 */
        if (len < 5 || len > MAX_FRAME) return fail("frame", QSEL_EINPUT);
        if (len > cap) {
            free(buf);
            buf = malloc(cap = len);
            if (!buf) return fail("frame", QSEL_ENOMEM);
        }
        if (!read_full(buf, len)) break;
        uint32_t seq;
        memcpy(&seq, buf, 4);
        uint8_t op = buf[4], reply[5 + 8];
        memcpy(reply, &seq, 4);
        const uint8_t *body = buf + 5;
        size_t blen = len - 5, onum = 0, head = 5;
        if (op == 1) {
            int64_t sh[4];
            size_t R = 0;
            if (blen < sizeof sh) {
                rc = QSEL_EINPUT;
            } else {
                memcpy(sh, body, sizeof sh);
                R = sh[2] > 0 && sh[2] < (1 << 20) ? (size_t)sh[2] : 0;
                if (R * 4 > ocap) {
                    free(out);
                    out = malloc(ocap = R * 4 + 64);
                    if (!out) return fail("reply", QSEL_ENOMEM);
                }
                size_t n = 0;
                rc = R ? qsel_score_packed(m, body, blen, (float *)(void *)out, R, &n) : QSEL_EINPUT;
            }
            if (!rc) {
                uint32_t r32 = (uint32_t)R;
                memcpy(reply + 5, &r32, 4);
                head = 9, onum = R * 4;
            }
        } else if (op == 2) {
            uint32_t L = 0;
            if (blen >= 4) memcpy(&L, body, 4);
            uint32_t C = (uint32_t)qsel_classes(m);
            if (blen < 4 || L < 1 || L > QSEL_PUNCT_MAX_L || blen != 4 + (size_t)L * 8 || C == 0) {
                rc = QSEL_EINPUT;
            } else {
                int64_t *ids = malloc((size_t)L * 8); /* body 不一定對齊 8 */
                size_t need = (size_t)L * C * 4;
                if (need > ocap) {
                    free(out);
                    out = malloc(ocap = need);
                }
                if (!ids || !out) return fail("reply", QSEL_ENOMEM);
                memcpy(ids, body + 4, (size_t)L * 8);
                rc = qsel_punct(m, ids, L, (float *)(void *)out);
                free(ids);
            }
            if (!rc) {
                memcpy(reply + 5, &L, 4);
                memcpy(reply + 9, &C, 4);
                head = 13, onum = (size_t)L * C * 4;
            }
#ifdef QSEL_WORKER_INFO
        } else if (op == 3 && blen == 0) { /* 測試建置：u32 上次沿用列數、u32 留著的列數、u64 bytes */
            int reused, kept;
            size_t bytes;
            qsel_prefix_info(m, &reused, &kept, &bytes);
            uint32_t v[2] = {(uint32_t)reused, (uint32_t)kept};
            uint64_t b64 = bytes;
            if (ocap < 8) {
                free(out);
                out = malloc(ocap = 64);
                if (!out) return fail("reply", QSEL_ENOMEM);
            }
            memcpy(reply + 5, v, 8);
            memcpy(out, &b64, 8);
            rc = QSEL_OK, head = 13, onum = 8;
#endif
        } else {
            rc = QSEL_EINPUT;
        }
        reply[4] = (uint8_t)rc;
        if (!write_frame(reply, head, out, onum)) break;
        if (rc && rc != QSEL_EINPUT) return 1;
    }
#ifdef PRESSURE_MONITOR
    if (monitor) monitor_stop(monitor);
#endif
    free(buf);
    free(out);
    qsel_close(m);
    return 0;
}

#ifdef _WIN32
int wmain(int argc, wchar_t **wargv) {
    char **argv = calloc((size_t)argc + 1, sizeof *argv);
    if (!argv) return 1;
    for (int i = 0; i < argc; i++) {
        int n = WideCharToMultiByte(CP_UTF8, 0, wargv[i], -1, NULL, 0, NULL, NULL);
        if (n <= 0 || !(argv[i] = malloc((size_t)n))) return 1;
        WideCharToMultiByte(CP_UTF8, 0, wargv[i], -1, argv[i], n, NULL, NULL);
    }
    return run(argc, argv);
}
#else
int main(int argc, char **argv) { return run(argc, argv); }
#endif
