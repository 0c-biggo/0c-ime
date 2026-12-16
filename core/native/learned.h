#ifndef ZC_LEARNED_H
#define ZC_LEARNED_H

#include "personal.h"

// 「靈犀學到的」先列晉升片語，再列手選過讀音的多字詞。陣列由呼叫端 free，
// 文字借用至下一次變更個人資料。word 的 surface 不一定以 NUL 結尾。
typedef struct {
    zc_entry word;
    const char *reading;
    uint64_t uses;
    bool phrase, custom;
} zc_learned;
bool zc_learned_list(const zc_personal *p, zc_learned **out, size_t *count);
bool zc_forgotten_list(const zc_personal *p, const char ***out, size_t *count);

typedef enum { ZC_REMOVE_LEARNED, ZC_BLOCK_LEARNED, ZC_ALLOW_LEARNED } zc_learning_op;
// 呼叫端先去除頭尾空白。整批共用一次交易，沒有改變時 *undo 為 NULL。
bool zc_learning_edit(zc_personal *p, zc_learning_op op, const char *const *words, size_t count, zc_undo **undo);
#endif
