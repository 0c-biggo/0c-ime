#ifndef ZC_REPEAT_H
#define ZC_REPEAT_H

#include "search.h"
#include "adapt.h"
#include <string.h>

static inline bool zc_same(zc_entry a, zc_entry b) {
    return a.bytes == b.bytes && (!a.bytes || !memcmp(a.surface, b.surface, a.bytes));
}

// 一個音節對的讀音、詞條與是否存在較強的非詞組合，多個前詞及疊字共用。
typedef struct {
    zc_entry entry;
    uint32_t id;
    double cost, uni, prior;
} zc_repeat_arc;
typedef struct {
    zc_repeat_arc *arcs;
    size_t count, capacity;
} zc_repeat_list;
typedef struct {
    bool ready, failed;
    size_t mid, end; // 按鍵圖的兩個音節切點，一般音節格為 0
    zc_repeat_list first, second, words;
    double word;
    zc_entry competitor;
    unsigned alternatives;
} zc_repeat;

void zc_repeat_free(zc_repeat *r);
// 只用於相同單字連打或 AABB 長詞的前兩字。at 為兩音節的起點。
double zc_cap_repeat(zc_repeat *r, zc_decoder *d, const zc_syllable *input,
                     size_t at, const state *prev, zc_entry display, double score, bool *capped);
#endif
