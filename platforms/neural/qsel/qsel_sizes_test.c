/* 大小計算的回歸測試：把 qsel.c 整份編進來，直接測檔案映射、工作區規劃與前綴快取的位元組數。
 * 32 位元平台的 size_t 只有 32 位元：每一步都要能由 size_t 表示，放不下時要拒絕或回報配置失敗，
 * 不能截斷成一塊小緩衝。make test 會在本機架構跑。 */
#include "qsel.c"

#include <assert.h>
#include <stdio.h>

static uint64_t rounded(uint64_t bytes) {
    return (bytes + 63) & ~(uint64_t)63;
}

static uint64_t expect_total(const qsel_model *m, uint64_t L, uint64_t P, uint64_t RN, uint64_t nnz) {
    uint64_t D = (uint64_t)m->D, T = (uint64_t)m->threads, NI = (uint64_t)m->inter, half = (uint64_t)m->hd / 2;
    uint64_t kmax = NI > D ? NI : D, mrows = L < MLP_ROWS ? L : MLP_ROWS;
    uint64_t chunks = ((uint64_t)m->vocab + VCHUNK - 1) / VCHUNK;
    uint64_t a = (L + 7) / 8 * 8 * D, b = (mrows + 7) / 8 * 8 * NI;
    uint64_t row = rounded(L * D * 4);
    uint64_t common = row + rounded((a > b ? a : b) * 4) + rounded(T * ACC_NT * kmax * 4);
    /* v3：輸出層的 int16 split 活化（act_h、act_l、act_s），與 v／xt／panels 同在 shared 之前的常駐區 */
    if (m->tab_q) common += 2 * rounded(P * D * 2) + rounded(P * 4);
    uint64_t layer = 2 * row + rounded(T * L * 4) + 2 * rounded(L * half * 4) + rounded((L + 1) * 4) + rounded(nnz * 4);
    uint64_t mlp = rounded(mrows * 2 * NI * 4) + rounded(mrows * NI * 4);
    layer += mlp > 2 * row ? mlp : 2 * row;
    uint64_t output = m->kind == QSEL_PUNCT ? 0 : rounded(RN * 12) + rounded((chunks + 1) * 4) +
        rounded(RN * 4) + 2 * rounded(chunks * P * 4) + rounded(T * P * VCHUNK * 4);
    return common + (layer > output ? layer : output);
}

static void check_plan(const qsel_model *m, int64_t L, int64_t P, int64_t RN, int64_t nnz) {
    layout_t w;
    plan(m, L, P, RN, nnz, &w);
    uint64_t want = expect_total(m, (uint64_t)L, (uint64_t)P, (uint64_t)RN, (uint64_t)nnz);
    if (want > SIZE_MAX) {
        if (w.total != SIZE_MAX) {
            fprintf(stderr, "plan：需要 %llu 位元組，放不下 size_t，卻回報 %zu\n", (unsigned long long)want, w.total);
            assert(0);
        }
        return;
    }
    if (w.total != want) {
        fprintf(stderr, "plan：回報 %zu 位元組，應為 %llu\n", w.total, (unsigned long long)want);
        assert(0);
    }
    if (m->tab_q) {
        size_t act[] = {w.xt, w.act_h, w.act_l, w.act_s, w.panels};
        for (size_t i = 1; i < sizeof act / sizeof *act; i++) assert(act[i - 1] < act[i]);
    }
    size_t offs[] = {w.v, w.xt, w.panels, w.x, w.h, w.rowbuf, w.cosv, w.sinv, w.rowptr, w.cols, w.q, w.k, w.total};
    for (size_t i = 1; i < sizeof offs / sizeof *offs; i++) assert(offs[i - 1] <= offs[i]);
    assert(w.q == w.mlp_up && w.mlp_up < w.mlp_gate && w.mlp_gate < w.total);
    if (m->kind == QSEL_SELECT) {
        size_t output[] = {w.tsort, w.tstart, w.tlogit, w.mx, w.sm, w.logits, w.total};
        assert(w.x == w.tsort);
        for (size_t i = 1; i < sizeof output / sizeof *output; i++) assert(output[i - 1] < output[i]);
    }
}

static void check_map_file(void) {
#ifndef _WIN32
    char path[] = "/tmp/qsel_sizes_XXXXXX";
    int fd = mkstemp(path);
    assert(fd >= 0);
    /* 4 GiB 加 1 位元組的稀疏檔 */
    int grown = ftruncate(fd, (off_t)((uint64_t)1 << 31)) == 0 && sizeof(off_t) > 4 &&
                ftruncate(fd, (off_t)(((uint64_t)1 << 32) + 1)) == 0;
    close(fd);
    if (grown) {
        uint8_t *p = NULL;
        size_t len = 0;
        int rc = map_file(path, &p, &len);
        const uint64_t big = ((uint64_t)1 << 32) + 1;
        if ((uint64_t)SIZE_MAX < big) {
            if (rc == QSEL_OK) {
                fprintf(stderr, "map_file：32 位元平台映射了 %zu 位元組，應拒絕\n", len);
                assert(0);
            }
        } else if (rc == QSEL_OK) {
            assert(len == (size_t)big); /* 只在 64 位元平台走到這裡 */
            munmap(p, len);
        }
    } else {
        printf("sizes: 檔案系統或 off_t 不支援 4 GiB 稀疏檔，略過映射測試\n");
    }
    unlink(path);
#endif
}

int main(void) {
    qsel_model m = {0};
    m.kind = QSEL_SELECT;
    /* 格式允許的最大維度（parse 的檢查）與 qsel_open、check 的上限 */
    m.D = 4096, m.layers = MAX_LAYERS, m.heads = 32, m.hd = 128, m.inter = 16384, m.vocab = 1 << 24, m.threads = 64;
    check_plan(&m, MAX_L, MAX_L, MAX_TARGETS, (int64_t)MAX_L * MAX_L);
    check_plan(&m, 1, 1, 1, 1);
    /* 精簡檔（v3）：多了輸出層的 int16 活化區，最大維度時 32 位元平台同樣要回報放不下 */
    static const int16_t tab[1] = {0};
    qsel_model mq = m;
    mq.tab_q = tab;
    check_plan(&mq, MAX_L, MAX_L, MAX_TARGETS, (int64_t)MAX_L * MAX_L);
    check_plan(&mq, 1, 1, 1, 1);
    /* 桌面實際的規模：D、層數小，前綴快取 160 列 */
    qsel_model d = {0};
    d.kind = QSEL_SELECT, d.D = 512, d.layers = 8, d.heads = 8, d.hd = 64, d.inter = 2048, d.vocab = 60000, d.threads = 8;
    check_plan(&d, 200, 60, 600, 200 * 200);
    d.inter = 768, d.vocab = 27865;
    check_plan(&d, 600, 500, 512, 600 * 100);
    check_plan(&d, 97, 2, 16, 4753);
    qsel_model dq = d;
    dq.tab_q = tab;
    check_plan(&dq, 200, 60, 600, 200 * 200);
    check_plan(&dq, 97, 2, 16, 4753);
    qsel_model pm = d;
    pm.kind = QSEL_PUNCT;
    check_plan(&pm, QSEL_PUNCT_MAX_L, QSEL_PUNCT_MAX_L, 1, (int64_t)QSEL_PUNCT_MAX_L * QSEL_PUNCT_MAX_L);

    /* 前綴快取：最多 MAX_L 列 × 32 層 × 2 × 4096 × 4 = 2^32 位元組，32 位元平台放不下 */
    size_t bytes = 0;
    uint64_t want = (uint64_t)MAX_L * MAX_LAYERS * 2 * 4096 * 4;
    if (want > SIZE_MAX) assert(!kv_bytes(&m, MAX_L, &bytes));
    else assert(kv_bytes(&m, MAX_L, &bytes) && bytes == want);
    assert(kv_bytes(&d, 160, &bytes) && bytes == (size_t)160 * 8 * 2 * 512 * 4);
    m.pc_alloc = MAX_L, m.pc_rows = MAX_L;
    assert(prefix_bytes(&m) == (want + (uint64_t)MAX_L * (PC_TOK * 8 + 4) + (uint64_t)MAX_L * MAX_L > SIZE_MAX
                                    ? SIZE_MAX
                                    : (size_t)(want + (uint64_t)MAX_L * (PC_TOK * 8 + 4) + (uint64_t)MAX_L * MAX_L)));

    check_map_file();
    printf("sizes ok (size_t %zu bits)\n", sizeof(size_t) * 8);
    return 0;
}
