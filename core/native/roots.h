#ifndef ZC_ROOTS_H
#define ZC_ROOTS_H

#include "zhuyin.h"

// 字根碼借用 zc_syllable 存放，一格一個字，內容是一到五個小寫字母。
// 詞庫把每個字的讀音換成字根碼，查詞、整句解碼和手選就能沿用注音的程式。
enum { ZC_ROOT_KEYS=5 };
bool zc_root_code(const zc_syllable *s);
// 解碼輸入可以是注音或字根碼。同一份詞庫只會有其中一種。
bool zc_reading_token(const zc_syllable *s);
// 把還沒收成字的碼顯示成字根，例如 op 顯示「人心」。
const char *zc_root_preview(const char *keys, char out[3*ZC_ROOT_KEYS+1]);
#endif
