#include "roots.h"

#include <string.h>

bool zc_root_code(const zc_syllable *s) {
    size_t n=0;
    while (n<sizeof(s->text) && s->text[n]>='a' && s->text[n]<='z') ++n;
    return n && n<=ZC_ROOT_KEYS && !s->text[n];
}

bool zc_reading_token(const zc_syllable *s) {
    return zc_valid(s) || zc_root_code(s);
}

const char *zc_root_preview(const char *keys, char out[3*ZC_ROOT_KEYS+1]) {
    static const char roots[]="日月金木水火土竹戈十大中一弓人心手口尸廿山女田難卜重";
    size_t n=0;
    for (; keys[n] && n<ZC_ROOT_KEYS; ++n) memcpy(out+3*n,roots+3*(keys[n]-'a'),3);
    out[3*n]=0;
    return out;
}
