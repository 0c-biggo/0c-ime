#ifndef ZC_LEXICON_H
#define ZC_LEXICON_H

#include "zhuyin.h"

typedef struct zc_lexicon zc_lexicon;
typedef struct { size_t begin, end; } zc_range; // [begin, end)
typedef struct {
    const char *surface; // 借用資料包或個人模型，不保證有結尾 NUL
    size_t index; // 完整詞條在目前詞庫中的位置，切片與前綴為 SIZE_MAX
    size_t bytes;
    float prw;
    uint8_t length; // 音節數
    bool correction, rare;
    bool exact_span; // 只用於解碼鎖，指定斷詞時不得把它併入更長的詞
    // 詞庫檔 v2 預建的語言模型詞 ID（ID＋1，0＝沒有）。只有 surface／bytes 仍與 hint_surface／hint_bytes 相同時有效，
    // 所以切片、改寫詞面的副本自動失效（見 zc_lm_entry_id）。
    uint32_t lm_hint;
    uint16_t hint_bytes;
    const char *hint_surface;
} zc_entry;

// 讀取 core/lexicon.Compact.Encode 的 ZUINLEX v1。呼叫端保持資料有效且唯讀，
// 直到所有查詢和 zc_lex_close 結束。格式錯誤或配置失敗回傳 NULL。
zc_lexicon *zc_lex_open(const void *data, size_t size);
// 離線管理自訂詞時可能沒有安裝資料包。空表為唯讀借用，不必關閉。
const zc_lexicon *zc_lex_empty(void);
void zc_lex_close(zc_lexicon *lex);
size_t zc_lex_count(const zc_lexicon *lex);
size_t zc_lex_longest(const zc_lexicon *lex);
// 詞庫檔 v2 記錄的配對語言模型 CRC32（v1 為 0）。以 zc_lex_pair 告知實際載入的語言模型，不符就不提供 lm_hint。
uint32_t zc_lex_lm_crc(const zc_lexicon *lex);
void zc_lex_pair(zc_lexicon *lex, uint32_t lm_crc, size_t lm_words);
bool zc_lex_roots(const zc_lexicon *lex); // 讀音欄是字根碼

// 查詢結果依原本的儲存順序，可直接用 zc_lex_entry 走訪，沒有每鍵配置。
zc_range zc_lex_find(const zc_lexicon *lex, const zc_syllable *reading, size_t n, bool prefix);
bool zc_lex_entry(const zc_lexicon *lex, size_t index, zc_entry *out);
bool zc_lex_reading(const zc_lexicon *lex, size_t index, size_t pos, zc_syllable *out);

// 依詞面查最高讀音權重，另回報是否有其他非次要讀音（#375）。
float zc_lex_tiers(const zc_lexicon *lex, zc_entry word, bool *lower);

// 依詞面排序的下界及逐筆走訪。
size_t zc_lex_first_surface(const zc_lexicon *lex, zc_entry word);
bool zc_lex_by_surface(const zc_lexicon *lex, size_t pos, zc_entry *e);
bool zc_lex_has(const zc_lexicon *lex, zc_entry word);
#endif
