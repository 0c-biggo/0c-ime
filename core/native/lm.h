#ifndef ZC_LM_H
#define ZC_LM_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include "lexicon.h"

typedef struct zc_lm zc_lm;
#define ZC_UNSEEN_ID UINT32_MAX

// ZUINLM v2、v3。呼叫端保持資料包唯讀且有效，直到 zc_lm_close。
zc_lm *zc_lm_open(const void *data, size_t size);
// 離線管理自訂詞時可能沒有安裝資料包。空表為唯讀借用，不必關閉。
const zc_lm *zc_lm_empty(void);
void zc_lm_close(zc_lm *lm);
size_t zc_lm_words(const zc_lm *lm);
size_t zc_lm_bigrams(const zc_lm *lm);
// 檔尾 CRC32；詞庫檔 v2 內的語言模型詞 ID 只在這個值與詞庫記錄的相同時採用。空表為 0。
uint32_t zc_lm_crc(const zc_lm *lm);
// 詞條 e 的詞 ID：e 帶著有效的預建提示就直接用（不碰詞面表），否則等同 zc_lm_find(e.surface, e.bytes)。
uint32_t zc_lm_entry_id(const zc_lm *lm, zc_entry e);

// 詞面以 UTF-8 位元組長度指定。ID 僅適用於查詢時的模型。
// 未登錄回傳 ZC_UNSEEN_ID，單詞機率為 1e-8，未觀察到的詞對機率為 0。
uint32_t zc_lm_find(const zc_lm *lm, const char *word, size_t bytes);
double zc_lm_uni(const zc_lm *lm, uint32_t id);
// 含詞內用量的字頻，不分讀音。基本漢字區以外或非單字回傳 0。
double zc_lm_char_mass(const zc_lm *lm, const char *word, size_t bytes);
double zc_lm_custom_floor(const zc_lm *lm, size_t length);
double zc_lm_bi(const zc_lm *lm, uint32_t left, uint32_t right);
// 依詞面順序列舉後詞。word 借用唯讀模型的 bytes 個位元組，沒有結尾 NUL。
typedef void (*zc_successor)(void *host, const char *word, size_t bytes, double probability);
void zc_lm_successors(const zc_lm *lm, uint32_t left, zc_successor visit, void *host);
// 逐字輸入與速成共用，列舉比前綴長、至多四字的漢字詞。
void zc_lm_completions(const zc_lm *lm, const char *head, size_t bytes, size_t chars, zc_successor visit, void *host);
bool zc_lm_has_left(const zc_lm *lm, uint32_t left);

// 估計 left 之後接每個 text 的機率，填進 weight，只能互相比較。left 是同一句前面的文字，空的代表句首，只看最後八個字。
// text 可以是一個詞的開頭，不必是完整的詞。items 要依 text 的位元組順序排好，不重複。
typedef struct { const char *text; size_t bytes; double weight; } zc_lm_next;
void zc_lm_weigh(const zc_lm *lm, const char *left, size_t bytes, zc_lm_next *items, size_t count);

// left 是已確認的漢字前文加上目前候選（末 current 個位元組）。回傳含目前候選、不含已送出文字的補全與信心。
// text 借用模型內容（沒有結尾 NUL），沒有建議時為 NULL。
zc_lm_next zc_lm_complete(const zc_lm *lm, const char *left, size_t bytes, size_t current);

#endif
