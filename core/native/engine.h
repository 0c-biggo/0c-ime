#ifndef ZC_ENGINE_H
#define ZC_ENGINE_H

#include "session.h"
#include "custom.h"
#include "learned.h"
#include "vocab_query.h"

// 由宿主序列化所有呼叫。模型、詞典和推論回呼借用到 engine 釋放為止。
typedef struct zc_engine zc_engine;
typedef struct {
    zc_options session;
    bool shared_mode, start_english;
    // 開啟該種類的第一個輸入框時才呼叫，借用到 engine 釋放為止。沒有資料時回傳 NULL。
    const zc_lexicon *(*root_lexicon)(void *host, zc_input_kind kind);
    // 使用者匯入的碼表，同上。失敗時每次開新的輸入框都再問一次，匯入之後不必重新啟動。
    const zc_table *(*table)(void *host, zc_input_kind kind);
    void *host;
} zc_engine_options;

zc_engine *zc_engine_new(zc_personal *model, const zc_lm *lm, zc_engine_options options);
void zc_engine_free(zc_engine *e);
bool zc_engine_initial_english(const zc_engine *e);
const zc_options *zc_engine_settings(const zc_engine *e); // 由引擎持有，供宿主回報目前設定
// 失敗回傳 0，關閉後不重用 ID。每個輸入框各有種類，中英共用模式和簡體輸出不分種類。
uint64_t zc_engine_open(zc_engine *e, zc_input_kind kind);
zc_input_kind zc_engine_kind(const zc_engine *e, uint64_t id);
bool zc_engine_close(zc_engine *e, uint64_t id);
size_t zc_engine_sessions(const zc_engine *e, size_t *composing);
// 未知或已關閉的 ID 回傳 false。快照和 zc_handle 一樣借用該輸入框的空間。
bool zc_engine_handle(zc_engine *e, uint64_t id, zc_request request, zc_snapshot *out);
// 清空所有輸入框共用的學習資料。保留當下畫面，清除前已在組字的內容送出時不學。
void zc_engine_reset_personal(zc_engine *e);
const zc_custom *zc_engine_custom(const zc_engine *e); // 借用到下一次修改詞庫
// 管理指令使用宿主最近提供的 Unix 秒數。空白來源預設為 manual。
zc_custom_result zc_engine_edit_custom(zc_engine *e, zc_custom_request request);
const zc_personal *zc_engine_personal(const zc_engine *e);
// 與輸入框的撤銷分開。只在記憶體保留最近 20 批，超過 600 秒或清除學習時丟棄。
bool zc_engine_learning(zc_engine *e, zc_learning_op op, const char *const *words, size_t count, uint64_t *id);
bool zc_engine_learning_undo(zc_engine *e, uint64_t id);
void zc_engine_expire_learning(zc_engine *e);
// 宿主序列化查詢。標音的詞頻表和排名的搜尋空間在第一次使用時才建立。
bool zc_engine_annotate(zc_engine *e, const char *word, zc_annotation *out);
bool zc_engine_rank(zc_engine *e, const char *word, const char *reading, zc_rank *out);
bool zc_engine_output_simplified(const zc_engine *e);
void zc_engine_set_output_simplified(zc_engine *e, bool enabled);
#endif
