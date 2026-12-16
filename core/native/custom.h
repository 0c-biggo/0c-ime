#ifndef ZC_CUSTOM_H
#define ZC_CUSTOM_H

#include "personal.h"

// 自訂詞彙 vocab.json，與個人學習及模型字表分開。
typedef struct zc_custom zc_custom;
enum { ZC_CUSTOM_FORMAT=1, ZC_CUSTOM_LENGTH=32, ZC_CUSTOM_READINGS=4, ZC_CUSTOM_WORDS=10000 };

zc_store_status zc_custom_load(const char *data, size_t size, zc_custom **out);
zc_store_status zc_custom_save(const zc_custom *v, char **data, size_t *size);
// 常駐服務另依 Go VocabSnapshot 的規則將空的詞表、讀音和批次存成空陣列。
zc_store_status zc_custom_save_snapshot(const zc_custom *v, char **data, size_t *size);
void zc_custom_free(zc_custom *v);
// 宿主保留詞庫直到解除連結。重設或重載 user.json 不影響自訂詞。
void zc_personal_set_custom(zc_personal *p, const zc_custom *v);
// 詞庫修改為整批操作。文字及讀音皆為 NUL 結尾，呼叫期間須保持有效。
enum { ZC_CUSTOM_BATCH=500, ZC_CUSTOM_HISTORY=50, ZC_CUSTOM_PHRASES=200, ZC_CUSTOM_PHRASE_LENGTH=1000 };
typedef enum {
    ZC_CUSTOM_ADD, ZC_CUSTOM_REMOVE, ZC_CUSTOM_SET_READINGS, ZC_CUSTOM_UNDO,
    ZC_CUSTOM_PHRASE_ADD, ZC_CUSTOM_PHRASE_REMOVE, ZC_CUSTOM_PHRASE_MOVE
} zc_custom_op;
typedef struct {
    const char *word;
    const char *const *readings;
    size_t count;
    uint64_t id; // 刪片語
} zc_custom_item;
typedef struct {
    zc_custom_op op;
    const zc_custom_item *items;
    size_t count;
    const char *source;
    int64_t time;
    uint64_t id; // 復原的批次編號或移動的片語編號
    int64_t to;
    const char *const *expect; // 修改讀音前核對原值。NULL 表示不檢查，空陣列仍須檢查。
    size_t expected;
} zc_custom_request;
typedef struct {
    const char *error; // 對應 core/vocab 錯誤代碼，成功為 NULL
    int item, limit, left;
    size_t attempted; // 超過上限時，合併後的讀音數或將新增的詞數
    bool changed;
    uint64_t batch;
} zc_custom_result;

// 原詞庫可傳 NULL 表示空白。只有成功且有變動時才回傳新版，由呼叫端釋放。
zc_custom_result zc_custom_edit(const zc_custom *v, const zc_custom_request *req, zc_custom **next);
// 與打字學習同步更新。新版由個人模型持有，直到下次修改、換詞庫或釋放模型。
zc_custom_result zc_personal_edit_custom(zc_personal *p, const zc_custom_request *req);
// 離線評測將另一份詞庫的有效詞依原順序分批加入，逐批套用手動學習。
bool zc_personal_replay_custom(zc_personal *p, const zc_custom *source);
const zc_custom *zc_personal_custom(const zc_personal *p);

uint64_t zc_custom_version(const zc_custom *v);
size_t zc_custom_count(const zc_custom *v);
size_t zc_custom_stored(const zc_custom *v); // 包含未被索引的無效或超量詞條
size_t zc_custom_longest(const zc_custom *v);
bool zc_custom_has(const zc_custom *v, zc_entry word);
bool zc_custom_has_reading(const zc_custom *v, zc_entry word, const char *key);

// 依完整詞長、讀音、檔案順序排列。指定 length=n 即精確查詢。
// 詞面與讀音借用自訂詞庫，index 是這份索引內的位置。
zc_range zc_custom_find(const zc_custom *v, const zc_syllable *s, size_t n, size_t length);
bool zc_custom_entry(const zc_custom *v, size_t index, zc_entry *out, const zc_syllable **reading);
bool zc_custom_has_prefix(const zc_custom *v, const zc_syllable *s, size_t n);

// 混打比對區分大小寫，英文補全不分大小寫，依長度及檔案順序列出。
bool zc_custom_english(const zc_custom *v, const char *raw, bool prefix);
size_t zc_custom_suggest(const zc_custom *v, const char *raw, const char **out, size_t capacity);
#endif
