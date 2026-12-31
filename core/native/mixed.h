#ifndef ZC_MIXED_H
#define ZC_MIXED_H

#include "english.h"
#include "decode.h"

typedef struct {
    zc_decoder *d;
    zc_layout layout; // 混打判斷以注音字符為準，排列決定按鍵對應的字符（#158）
    zc_english_view english;
    zc_syllable *left; // 連續中文，尾端多留一格試讀
    size_t n;
    bool number_before, digit_before, ascii_before, malformed_number;
    bool domain_before; // 接回游標前的字面文字後，待定按鍵位於網域中
} mixed_context;

typedef enum { AUTO, AS_TYPED, PHONETIC } mixed_choice;

// 輕聲找不到字或詞頭，但一聲有字時改用一聲。
bool zc_reachable_reading(mixed_context ctx, zc_syllable *out);
zc_syllable mixed_spelling(zc_layout layout, const char *raw, char tone);
// 這個鍵在目前排列是聲調鍵、而且是數字鍵（標準排列 3 4 6 7、倚天 41 鍵 1 2 3 4）。
bool mixed_tone_digit(zc_layout layout, char key);
// 聲母、介音、韻母各最多換一次，加聲調和結尾。
enum { MIXED_KEY_CAP=3*2+2 };
typedef enum { RETYPE_MANUAL, RETYPE_AUTO, RETYPE_SPLIT } mixed_retype;
bool mixed_retyped_reading(mixed_context ctx, const char *keys, mixed_retype mode, zc_syllable *out);
bool mixed_domain(const char *raw);
bool mixed_eten_equals(zc_layout layout, const char *raw);
bool mixed_show_phonetic(mixed_context ctx, const char *raw, mixed_choice choice, zc_syllable *out);
// 刻意保留的英文與數字不自動改錯。
typedef enum { MIXED_NO_MATCH, MIXED_KEEP, MIXED_RESOLVED } mixed_tone_result;
mixed_tone_result mixed_tone(mixed_context ctx, const char *raw, char tone, mixed_choice choice,
                             size_t *split, zc_syllable *out, bool *literal);
bool mixed_tone_candidate(mixed_context ctx, const char *raw, size_t *split, zc_syllable *out);
bool mixed_token(const char *raw);
bool mixed_keys_second(zc_layout layout, const char *keys, bool single);
#endif
