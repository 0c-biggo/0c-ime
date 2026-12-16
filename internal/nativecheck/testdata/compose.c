#include "zhuyin.h"
#include <assert.h>
#include <stdio.h>

int main(int argc, char **argv) {
    (void)argv;
    if (argc == 2) {
        zc_syllable s;
        while (scanf("%11s", s.text) == 1) printf("%d\n", zc_legal(&s));
        return ferror(stdin) || ferror(stdout);
    }
    zc_composer c = {0};
    zc_layout layout = ZC_STANDARD;
    int k;
    while ((k = getchar()) != EOF) {
        if (k == '\n') {
            zc_reset(&c);
            layout = (zc_layout)getchar();
            continue;
        }
        zc_step step = {0};
        const char *punct = NULL;
        if (k == '\b') {
            zc_backspace(&c);
        } else {
            step = zc_press(&c, layout, (uint32_t)k);
            punct = zc_punct(layout, (uint32_t)k);
        }
        // 也比對送出之前的狀態，檢查聲調遭拒時是否仍能還原。
        printf("%d %u %s %s %s", (int)step.status, (unsigned)step.symbol,
               zc_pending(&c).text, step.done.text, punct ? punct : "");
        zc_syllable pair[2];
        if (zc_readings(layout, &step.done, pair))
            printf(" %s %s", pair[0].text, pair[1].text);
        putchar('\n');
        if (step.status == ZC_COMPLETE) zc_reset(&c);
    }
    assert(zc_press(&c, ZC_STANDARD, 0x10031).status == ZC_IGNORED);
    assert(zc_press(&c, ZC_HSU, 0).status == ZC_IGNORED);
    zc_reset(&c);
    zc_press(&c, ZC_HSU, 'm');
    assert(zc_press(&c, ZC_HSU, ' ').status == ZC_COMPLETE);
    assert(zc_backspace(&c) && !zc_backspace(&c));
    assert(!zc_valid(&(zc_syllable){"ㄓㄓ"}));
    assert(!zc_valid(&(zc_syllable){"ㄧㄐ"}));
    assert(!zc_valid(&(zc_syllable){"ㄓˉ"}));
    assert(!zc_valid(&(zc_syllable){"ㄧㄢ?"}));
    zc_syllable unterminated={"ㄐㄧㄥˇ"};
    unterminated.text[sizeof(unterminated.text)-1]='x';
    assert(!zc_valid(&unterminated));
    assert(!zc_valid(&(zc_syllable){"ㄅ\xcb"}));
    assert(!zc_valid(&(zc_syllable){"\xe3\x84\xff"}));
    assert(zc_valid(&(zc_syllable){"ㄅㄩ"}));
    zc_destroy(&c);
    return ferror(stdin) || ferror(stdout);
}
