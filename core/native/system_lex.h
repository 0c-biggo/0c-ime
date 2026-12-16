#ifndef ZC_SYSTEM_LEX_H
#define ZC_SYSTEM_LEX_H

#include "lexicon.h"

// 個人模型使用的系統詞庫視圖。額外的輕聲語氣詞接在資料包之後、個人片語之前。
// 原始詞庫 API 保持不變，資料包工具仍能直接核對原始索引。
size_t zc_system_count(const zc_lexicon *l);
zc_range zc_system_find(const zc_lexicon *l, const zc_syllable *s, size_t n, bool prefix);
bool zc_system_entry(const zc_lexicon *l, size_t i, zc_entry *out);
bool zc_system_reading(const zc_lexicon *l, size_t i, size_t pos, zc_syllable *out);
#endif
