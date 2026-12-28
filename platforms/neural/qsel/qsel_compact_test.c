/* Q4 與精簡檔（v3）的核心單元測試：把 qsel.c 整份編進來測內部函式。
 *   - Q4 解碼：所有高低半位元組組合、不同的區塊縮放與補零
 *   - binary16 解碼：65536 個位元型樣對照用 double 算的精確值（軟體版；有 F16C 時也測 F16C 版，兩者位元相同）
 *   - 活化量化：hi·256＋lo 還原為量化值，範圍與誤差
 *   - int16 點積（本機編譯的版本；AVX2 建置時是 AVX2 核）對 int64 參考逐位元相同：隨機、極端值、D 從 32 到 4096
 * make test 以一般建置與（x86）-mavx2 -mfma 各編一份跑。 */
#include "qsel.c"

#include <assert.h>
#include <stdio.h>

static uint64_t rng_state = 88172645463325252ull;
static uint32_t rnd(void) {
    rng_state ^= rng_state << 13, rng_state ^= rng_state >> 7, rng_state ^= rng_state << 17;
    return (uint32_t)(rng_state >> 16);
}

static float ref_half(uint16_t h) {
    int e = (h >> 10) & 31, m = h & 1023;
    double v = e == 0 ? ldexp((double)m, -24) : ldexp(1.0 + m / 1024.0, e - 15);
    return (float)((h & 0x8000) ? -v : v);
}

static void check_half(void) {
    static uint16_t all[65536];
    static float soft[65536], fast[65536];
    for (int i = 0; i < 65536; i++) all[i] = (uint16_t)i;
    h2f_soft(all, soft, 65536);
    h2f_n(all, fast, 65536);
    int nan = 0;
    for (int i = 0; i < 65536; i++) {
        int e = (i >> 10) & 31;
        if (e == 31) {
            if (i & 1023) { assert(isnan(soft[i]) && isnan(fast[i])); nan++; }
            else assert(isinf(soft[i]) && isinf(fast[i]) && (soft[i] < 0) == ((i & 0x8000) != 0));
            continue;
        }
        float want = ref_half((uint16_t)i);
        assert(memcmp(&want, &soft[i], 4) == 0); /* 位元相同，含 -0 */
        assert(memcmp(&want, &fast[i], 4) == 0);
    }
#if defined(_M_X64) || defined(__SSE2__)
    { /* SSE2 向量化軟體解（無 F16C 時的路徑）：全部非 NaN 型樣位元相同，NaN 仍是 NaN */
        static float vec[65536];
        h2f_sse2(all, vec, 65536);
        for (int i = 0; i < 65536; i++) {
            if (((i >> 10) & 31) == 31 && (i & 1023)) assert(isnan(vec[i]));
            else assert(memcmp(&vec[i], &soft[i], 4) == 0);
        }
        for (int n = 1; n < 40; n++) {
            float t[48];
            h2f_sse2(all + 1000, t, n);
            for (int i = 0; i < n; i++) assert(memcmp(&t[i], &soft[1000 + i], 4) == 0);
        }
    }
#endif
    /* 長度不是 8 的倍數：尾巴也要對 */
    for (int n = 1; n < 40; n++) {
        float t[48];
        h2f_n(all + 1000, t, n);
        for (int i = 0; i < n; i++) assert(memcmp(&t[i], &soft[1000 + i], 4) == 0);
    }
    printf("binary16 decode: 65536 patterns exact (%d NaN), %s\n", nan,
#if QSEL_AVX2
           have_f16c() ? "F16C and software agree" : "software only (no F16C)"
#else
           QSEL_NEON ? "NEON vcvt" : "software"
#endif
    );
}

static void check_q4(void) {
    enum { K = 64 };
    uint8_t packed[NT * K / 2];
    float scale[NT * K / 16], got[NT * K], want[NT * K];
    q4mat w = {.q = packed, .s = scale, .n = NT, .k = K};
    for (int i = 0; i < NT * K / 2; i++) packed[i] = (uint8_t)i;
    for (int i = 0; i < NT * K / 16; i++) scale[i] = (float)i / 31;
    for (int start = 0; start < NT; start++) {
        memset(want, 0, sizeof want);
        for (int i = start * K; i < NT * K; i++) {
            int code = (packed[i / 2] >> (4 * (i % 2))) & 15;
            want[i - start * K] = (float)(code - 8) * scale[i / 16];
        }
        dequant(&w, start, NT - start, got);
        assert(memcmp(got, want, sizeof got) == 0);
    }
}

static void check_quant(void) {
    enum { D = 128 };
    float x[D];
    int16_t xh[D], xl[D];
    float sx;
    for (int t = 0; t < 2000; t++) {
        float amp = ldexpf(1.0f, (int)(rnd() % 40) - 20);
        for (int i = 0; i < D; i++) x[i] = amp * ((int)(rnd() % 20001) - 10000) / 10000.0f;
        if (t % 5 == 0) memset(x, 0, sizeof x);
        assert(quant_act(x, D, xh, xl, &sx) == 0);
        float mx = 0;
        for (int i = 0; i < D; i++) mx = fmaxf(mx, fabsf(x[i]));
        assert(sx == mx / 32767.f);
        for (int i = 0; i < D; i++) {
            int q = xh[i] * 256 + xl[i];
            assert(xh[i] >= -128 && xh[i] <= 128 && xl[i] >= -128 && xl[i] <= 128 && q >= -32767 && q <= 32767);
            assert(sx == 0 ? q == 0 : fabs(x[i] - (double)q * sx) <= 0.51 * sx);
        }
    }
    x[3] = NAN;
    assert(quant_act(x, D, xh, xl, &sx) == -1);
    x[3] = INFINITY;
    assert(quant_act(x, D, xh, xl, &sx) == -1);
    printf("activation split: 2000 vectors, range and rounding hold; non-finite refused\n");
}

static int16_t pick(int mode) {
    switch (mode) {
    case 0: return (int16_t)(rnd() & 0xffff);
    case 1: return 32767;
    case 2: return -32767;
    case 3: return (int16_t)((rnd() & 1) ? 32767 : -32767);
    default: return (int16_t)((int)(rnd() % 65535) - 32767);
    }
}

static void check_dot(void) {
    static int16_t w[4096], xh[4096], xl[4096];
    long cases = 0;
    for (int D = 32; D <= 4096; D += (D < 512 ? 32 : 224)) {
        for (int mode = 0; mode < 5; mode++) {
            for (int rep = 0; rep < 6; rep++) {
                for (int i = 0; i < D; i++) {
                    w[i] = mode == 0 ? pick(4) : pick(mode);
                    /* 活化最壞型：hi、lo 都取 ±128（q＝±32767 對應 hi＝±128、lo＝∓1，這裡直接取極端值，比實際更嚴） */
                    int a = rep % 3 == 0 ? 128 : (int)(rnd() % 257) - 128, b = rep % 3 == 0 ? 128 : (int)(rnd() % 257) - 128;
                    if (rep % 3 == 1 && (rnd() & 1)) a = -a, b = -b;
                    if (rep % 3 == 1 && mode == 2) a = 128, b = 128;
                    xh[i] = (int16_t)a, xl[i] = (int16_t)b;
                }
                int64_t want = dot_i16_ref(w, xh, xl, D), got = dot_i16(w, xh, xl, D);
                if (want != got) {
                    fprintf(stderr, "dot mismatch D=%d mode=%d rep=%d: %lld vs %lld\n", D, mode, rep, (long long)got, (long long)want);
                    assert(0);
                }
                cases++;
            }
        }
    }
    /* 整塊輸出核心 out_i16 對逐點 int64 參考：列數、位置數（含奇數與 >8）、D、極端值 */
    {
        static int16_t tab[7 * 4096], ah[19 * 4096], al[19 * 4096];
        float tsc[8], asx[20], g1[19 * 9], g2[19 * 9];
        int Ds[] = {32, 64, 96, 512, 544, 1056, 4096}; /* 4096：VNNI 256 通道總和離 2^31 最近（只差 65,536） */
        long blocks = 0;
        for (int valid = 0; valid < 2; valid++) /* valid＝1：只用 quant_act 會產生的活化（|hi·256+lo| ≤ 32767），dotprod 核的前提 */
        for (int di = 0; di < 7; di++)
            for (int nb = 1; nb <= 7; nb++)
                for (int P = 1; P <= 19; P += (P < 6 ? 1 : 4))
                    for (int mode = 0; mode < 4; mode++) {
                        int D2 = Ds[di];
#if QSEL_NEON && (defined(__linux__) || defined(__APPLE__))
                        i16_dp_mode = valid ? -1 : 0;
#endif
                        for (int i = 0; i < 8; i++) tsc[i] = 1e-3f * (float)(i + 1);
                        for (int i = 0; i < 20; i++) asx[i] = 1e-2f * (float)(i + 1);
                        for (int i = 0; i < nb * D2; i++) tab[i] = mode == 0 ? (int16_t)((int)(rnd() % 65535) - 32767) : mode == 1 ? 32767 : mode == 2 ? -32767 : ((rnd() & 1) ? 32767 : -32767);
                        for (int i = 0; i < P * D2; i++) {
                            int a = mode == 0 ? (int)(rnd() % 257) - 128 : mode == 2 ? -128 : 128, b = a;
                            if (mode == 3 && (rnd() & 1)) a = -a, b = -b;
                            if (valid) { /* 最壞型的合法值：q＝±32767（hi＝±128、lo＝∓1），隨機 q 照 quant_act 的拆法 */
                                long q = mode == 0 ? (long)(rnd() % 65535) - 32767 : mode == 2 ? -32767 : mode == 1 ? 32767 : ((rnd() & 1) ? 32767 : -32767);
                                long hi = lrintf((float)q / 256.0f);
                                a = (int)hi, b = (int)(q - hi * 256);
                            }
                            ah[i] = (int16_t)a, al[i] = (int16_t)b;
                        }
                        out_i16(tab, tsc, D2, nb, P, ah, al, asx, g1, 9);
                        for (int b = 0; b < nb; b++)
                            for (int p = 0; p < P; p++) {
                                g2[p * 9 + b] = (float)dot_i16_ref(tab + (size_t)b * D2, ah + (size_t)p * D2, al + (size_t)p * D2, D2) * tsc[b] * asx[p];
                                assert(memcmp(&g1[p * 9 + b], &g2[p * 9 + b], 4) == 0);
                            }
                        blocks++;
                    }
#if QSEL_VNNI
        printf("int16 block kernel out_i16 (x86 VNNI dispatch mode %d: 0 AVX2, 1 AVX512-VNNI, 2 AVX-VNNI, 3 EVEX-256): %ld shapes bit-identical to the int64 reference\n", vnni_mode_pick(), blocks);
        {   /* 要求的模式這台沒有就明講 SKIP，不要靜默用別的核綠過去 */
            const char *e = getenv("QSEL_I16_VNNI");
            int vm = vnni_mode_pick();
            if (e && ((!strcmp(e, "512") && vm != 1) || (!strcmp(e, "256") && vm != 2 && vm != 3)))
                printf("SKIP: QSEL_I16_VNNI=%s requested but this CPU or build selected mode %d; the kernel of that mode was NOT tested\n", e, vm);
        }
#else
        printf("int16 block kernel out_i16: %ld shapes bit-identical to the int64 reference\n", blocks);
#endif
    }
    /* 已知值：D=1024、全 +32767 對全 +128／+128 */
    for (int i = 0; i < 1024; i++) w[i] = 32767, xh[i] = 128, xl[i] = 128;
    assert(dot_i16(w, xh, xl, 1024) == (int64_t)1024 * 32767 * 128 * 257);
    printf("int16 dot: %ld cases (D 32..4096, random and extreme) bit-identical to the int64 reference (%s)\n", cases,
           QSEL_AVX2 ? "AVX2 kernel" : "C");
}

int main(void) {
    check_q4();
    check_half();
    check_quant();
    check_dot();
    printf("ok\n");
    return 0;
}
