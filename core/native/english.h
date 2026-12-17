#ifndef ZC_ENGLISH_H
#define ZC_ENGLISH_H

#include "personal.h"

// 桌面 words.bin（0cEN 格式 1、2）。索引借用唯讀資料直到 free，可跨輸入框共用。
typedef struct zc_english zc_english;
zc_english *zc_english_open(const void *bytes, size_t size);
size_t zc_english_count(const zc_english *d);
void zc_english_free(zc_english *dict);

typedef struct {
    const zc_english *dict;
    const zc_personal *personal; // NULL 表示只查系統詞
    bool mixed; // 混打隱藏只來自語料的短詞
} zc_english_view;

typedef struct {
    char text[49];
    unsigned distance;
    double weight;
} zc_english_candidate;

// 大千與英文共用實體鍵位。
bool zc_key_adjacent(char a, char b);

// 結果寫入 out，最多 min(limit,32) 筆，不借用詞典或個人資料。
size_t zc_english_prefix(zc_english_view view, const char *typed, size_t limit, zc_english_candidate *out);
size_t zc_english_correct(zc_english_view view, const char *typed, size_t limit, zc_english_candidate *out);
bool zc_english_has(zc_english_view view, const char *typed);
bool zc_english_suspicious(const zc_english *dict, const char *typed);
#endif
