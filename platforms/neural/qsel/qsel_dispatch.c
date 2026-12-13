/* x86：依 CPU 選 qsel 的一份實作（qsel_variant.h）。AVX2 與 FMA 都有、而且作業系統會保存 YMM
 * 暫存器時用 AVX2 版（qsel_avx2_*），否則用一般 C 版（qsel_base_*，x86-64 基本的 SSE2）。
 * 兩份的分數不是逐位元相同（FMA 不另外捨入、exp／erf 用向量近似），都在對 onnxruntime 的容許差內。
 * 同一個行程只用一份：handle 不能交給另一份。 */
#include "qsel.h"

#define DECLARE(v)                                                                                  \
    int qsel_##v##_open(const char *, const char *, int, qsel_model **);                           \
    void qsel_##v##_close(qsel_model *);                                                            \
    int qsel_##v##_score(qsel_model *, const qsel_inputs *, float *);                               \
    int qsel_##v##_score_packed(qsel_model *, const void *, size_t, float *, size_t, size_t *);     \
    int qsel_##v##_punct(qsel_model *, const int64_t *, int64_t, float *);                          \
    int qsel_##v##_kind(const qsel_model *);                                                        \
    int qsel_##v##_classes(const qsel_model *);                                                     \
    size_t qsel_##v##_workspace_bytes(const qsel_model *, int64_t, int64_t, int64_t, int64_t);      \
    void qsel_##v##_release_pages(qsel_model *);                                                    \
    int qsel_##v##_set_prefix_cache(qsel_model *, int);                                             \
    void qsel_##v##_prefix_info(qsel_model *, int *, int *, size_t *);                              \
    const char *qsel_##v##_strerror(int);
DECLARE(base)
DECLARE(avx2)

#if defined(_MSC_VER)
#include <intrin.h>
static int cpu_avx2(void) {
    int r[4];
    __cpuid(r, 0);
    if (r[0] < 7) return 0;
    __cpuid(r, 1);
    int fma = (r[2] >> 12) & 1, osxsave = (r[2] >> 27) & 1, avx = (r[2] >> 28) & 1;
    if (!fma || !osxsave || !avx || (_xgetbv(0) & 6) != 6) return 0;
    __cpuidex(r, 7, 0);
    return (r[1] >> 5) & 1;
}
#else
static int cpu_avx2(void) {
    __builtin_cpu_init();
    /* __builtin_cpu_supports 已經看過 OSXSAVE 與 XCR0（作業系統有沒有保存 YMM） */
    return __builtin_cpu_supports("avx2") && __builtin_cpu_supports("fma");
}
#endif

static int use_avx2 = -1;

/* QSEL_NO_AVX2=1（環境變數）強制用一般 C 版：測試與排錯用 */
#include <stdlib.h>
static int avx2(void) {
    if (use_avx2 < 0) {
        const char *off = getenv("QSEL_NO_AVX2");
        use_avx2 = (off && off[0] == '1') ? 0 : cpu_avx2();
    }
    return use_avx2;
}

int qsel_uses_avx2(void) { return avx2(); }

#define PICK(name, ...) (avx2() ? qsel_avx2_##name(__VA_ARGS__) : qsel_base_##name(__VA_ARGS__))
int qsel_open(const char *path, const char *data_path, int threads, qsel_model **out) {
    return PICK(open, path, data_path, threads, out);
}
void qsel_close(qsel_model *m) { avx2() ? qsel_avx2_close(m) : qsel_base_close(m); }
int qsel_score(qsel_model *m, const qsel_inputs *in, float *scores) { return PICK(score, m, in, scores); }
int qsel_score_packed(qsel_model *m, const void *buf, size_t len, float *scores, size_t cap, size_t *n) {
    return PICK(score_packed, m, buf, len, scores, cap, n);
}
int qsel_punct(qsel_model *m, const int64_t *ids, int64_t L, float *probs) { return PICK(punct, m, ids, L, probs); }
int qsel_kind(const qsel_model *m) { return PICK(kind, m); }
int qsel_classes(const qsel_model *m) { return PICK(classes, m); }
size_t qsel_workspace_bytes(const qsel_model *m, int64_t L, int64_t P, int64_t R, int64_t N) {
    return PICK(workspace_bytes, m, L, P, R, N);
}
void qsel_release_pages(qsel_model *m) { avx2() ? qsel_avx2_release_pages(m) : qsel_base_release_pages(m); }
int qsel_set_prefix_cache(qsel_model *m, int max_rows) { return PICK(set_prefix_cache, m, max_rows); }
void qsel_prefix_info(qsel_model *m, int *reused, int *kept, size_t *bytes) {
    avx2() ? qsel_avx2_prefix_info(m, reused, kept, bytes) : qsel_base_prefix_info(m, reused, kept, bytes);
}
const char *qsel_strerror(int code) { return qsel_base_strerror(code); }
