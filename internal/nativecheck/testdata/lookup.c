#include "lexicon.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void print_entry(const zc_lexicon *l, size_t i) {
    zc_entry e;
    assert(zc_lex_entry(l, i, &e));
    uint32_t bits;
    memcpy(&bits, &e.prw, sizeof(bits));
    printf("%.*s %08x %d %d", (int)e.bytes, e.surface, (unsigned)bits, e.correction, e.rare);
    zc_syllable s;
    for (size_t k = 0; k < e.length; ++k) {
        assert(zc_lex_reading(l, i, k, &s));
        printf(" %s", s.text);
    }
    assert(!zc_lex_reading(l, i, e.length, &s));
    putchar('\n');
}

int main(int argc, char **argv) {
    assert(argc == 2);
    FILE *f = fopen(argv[1], "rb");
    assert(f && !fseek(f, 0, SEEK_END));
    long size = ftell(f);
    assert(size >= 0);
    rewind(f);
    uint8_t *buf = malloc((size_t)size + 1);
    // 故意讓整個資料包從未對齊的位置開始。
    assert(buf && fread(buf + 1, 1, (size_t)size, f) == (size_t)size);
    fclose(f);
    zc_lexicon *l = zc_lex_open(buf + 1, (size_t)size);
    if (!l) {
        puts("invalid");
        free(buf);
        return 0;
    }
    printf("%zu %zu\n", zc_lex_count(l), zc_lex_longest(l));
    zc_entry entry;
    assert(!zc_lex_entry(l, zc_lex_count(l), &entry));
    zc_syllable q[UINT8_MAX];
    assert(!zc_lex_find(l, q, SIZE_MAX, true).end);
    zc_composer c = {0};
    int mode;
    while ((mode = getchar()) != EOF) {
        size_t n = 0;
        int key;
        while ((key = getchar()) != '\n') {
            assert(key != EOF);
            zc_step step = zc_press(&c, ZC_STANDARD, (uint32_t)key);
            assert(step.status == ZC_PENDING || step.status == ZC_COMPLETE);
            if (step.status == ZC_COMPLETE) {
                assert(n < UINT8_MAX);
                q[n++] = step.done;
                zc_reset(&c);
            }
        }
        assert(!zc_pending(&c).text[0]);
        zc_range r = zc_lex_find(l, q, n, mode == '+');
        printf("%zu\n", r.end - r.begin);
        for (size_t i = r.begin; i < r.end; ++i) print_entry(l, i);
    }
    zc_destroy(&c);
    zc_lex_close(l);
    free(buf);
    return ferror(stdin) || ferror(stdout);
}
