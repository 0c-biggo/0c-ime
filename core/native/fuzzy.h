#ifndef ZC_FUZZY_H
#define ZC_FUZZY_H

#include "search.h"
#include "session.h"

#define ZC_MAX_NEAR_COST 2.400000001

// 原音及同鍵讀音排在前面，後面才是容許自動套用的近音。
typedef struct {
    zc_hypothesis *items;
    size_t exact, wide;
    bool required, selected;
    double gain, threshold; // 只有 selected 時可讀，供 CLI 與評測說明判定依據
} zc_variants;

bool zc_original(const zc_variants *v, zc_syllable y);
// 只給組字時選擇顯示路徑。不同區段可能來自不同輪搜尋，結果不提供整句分數。
// out 傳入原音顯示路徑，stat 在神經重排前保留原音統計首選。
zc_decode_status zc_auto_path(zc_decoder *d, zc_reading_row *rows, zc_variants *v, size_t n,
                              const zc_auto_policy *policy, const zc_path *stat, zc_path *out);
#endif
