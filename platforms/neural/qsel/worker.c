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
#endif

#include "qsel.h"

#ifndef QSEL_SOURCE_SHA
#define QSEL_SOURCE_SHA "unknown"
#endif
/* 建置時原始碼（worker.c、qsel.c 與它們的標頭）的 SHA-256，Makefile 與 build_windows.cmd 算好傳入。
 * 打包時 scripts/hf_models.py 核對出貨的 worker 是這份原始碼建的；`0c-neural --source` 印出來。 */
static const char source_tag[] = "0CNEURAL-SOURCE:" QSEL_SOURCE_SHA;

#define PROTOCOL 1
#define MAX_FRAME (64u << 20) /* 選字的遮罩是 L*L bytes；L 最多 4096 */

static int read_full(void *p, size_t n) { return fread(p, 1, n, stdin) == n; }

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
        } else {
            rc = QSEL_EINPUT;
        }
        reply[4] = (uint8_t)rc;
        if (!write_frame(reply, head, out, onum)) break;
        if (rc && rc != QSEL_EINPUT) return 1;
    }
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
