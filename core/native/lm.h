#ifndef ZC_LM_H
#define ZC_LM_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

typedef struct zc_lm zc_lm;
#define ZC_UNSEEN_ID UINT32_MAX

// ZUINLM v2、v3。呼叫端保持資料包唯讀且有效，直到 zc_lm_close。
zc_lm *zc_lm_open(const void *data, size_t size);
// 離線管理自訂詞時可能沒有安裝資料包。空表為唯讀借用，不必關閉。
const zc_lm *zc_lm_empty(void);
void zc_lm_close(zc_lm *lm);
size_t zc_lm_words(const zc_lm *lm);
size_t zc_lm_bigrams(const zc_lm *lm);

// 詞面以 UTF-8 位元組長度指定。ID 僅適用於查詢時的模型。
// 未登錄回傳 ZC_UNSEEN_ID，單詞機率為 1e-8，未觀察到的詞對機率為 0。
uint32_t zc_lm_find(const zc_lm *lm, const char *word, size_t bytes);
double zc_lm_uni(const zc_lm *lm, uint32_t id);
double zc_lm_custom_floor(const zc_lm *lm, size_t length);
double zc_lm_bi(const zc_lm *lm, uint32_t left, uint32_t right);
// 依詞面順序列舉後詞。word 借用唯讀模型的 bytes 個位元組，沒有結尾 NUL。
typedef void (*zc_successor)(void *host, const char *word, size_t bytes, double probability);
void zc_lm_successors(const zc_lm *lm, uint32_t left, zc_successor visit, void *host);
bool zc_lm_has_left(const zc_lm *lm, uint32_t left);

#endif
