#include "search.h"
#include <assert.h>
#include <math.h>

// 未登錄的前詞共用同一個 ID，必定碰撞。檢查一輪搜尋能同時快取
// 八個前詞的同音詞比例，不以執行機器的速度作為測試門檻。
int main(void) {
    const zc_lexicon *lex = zc_lex_empty();
    zc_personal *p = zc_personal_new(lex);
    assert(p && zc_personal_follow(p, "a", "是"));
    const zc_syllable input[] = {{"ㄕˋ"}, {"ㄐㄧㄢ"}};
    row rows[2] = {{.longest = 2}};
    zc_decoder d = {.lex = lex, .lm = zc_lm_empty(), .personal = p, .rows = rows, .input = input};
    const zc_entry word = {.surface = "是", .bytes = 3, .length = 1, .prw = 1};
    const char *letters = "abcdefgh";
    double scores[8];
    for (int pass = 0; pass < 2; ++pass) {
        for (size_t i = 0; i < 8; ++i) {
            zc_entry left = {.surface = letters+i, .bytes = 1, .length = 1};
            double score = zc_arc_log(&d, 0, ZC_UNSEEN_ID, left, word, 0.01, 0, 0, 0);
            assert(isfinite(score));
            if (!pass) scores[i] = score;
            else assert(score == scores[i]);
        }
    }
    unsigned seen = 0;
    for (size_t i = 0; i < sizeof(d.scale)/sizeof(*d.scale); ++i) {
        if (!d.scale[i].length) continue;
        char c = d.scale[i].left.surface[0];
        assert(c >= 'a' && c <= 'h');
        seen |= 1u << (c-'a');
    }
    assert(seen == 0xff);
    zc_personal_free(p);
    return 0;
}
