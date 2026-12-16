#ifndef ZC_PERSONAL_H
#define ZC_PERSONAL_H

#include "lexicon.h"
#include "lm.h"

typedef struct zc_personal zc_personal;

// 僅供本次載入的詞庫使用。由宿主序列化同一份模型的讀寫及提供時間。
zc_personal *zc_personal_new(const zc_lexicon *lex);
void zc_personal_free(zc_personal *p);
void zc_personal_reset(zc_personal *p);
void zc_personal_advance(zc_personal *p, int64_t unix_seconds);
// 離線模擬從存檔時間續打，可另設讀音習慣加分上限。預設 3.5，設成 0 停用。
int64_t zc_personal_time(const zc_personal *p, int64_t fallback);
bool zc_personal_set_habit_lift(zc_personal *p, double limit);
// 後接詞多樣性的先驗權重，預設 1。離線評測在清理完成後才覆寫。
bool zc_personal_set_type_prior(zc_personal *p, double weight);
// 離線評測的系統詞對內插權重，預設 0.7。
bool zc_personal_set_mu(zc_personal *p, double mu);

typedef enum {
    ZC_PASSIVE, ZC_MANUAL, ZC_COMPLETION, ZC_SKIP, ZC_SUGGESTED // Tab 接受神經次選，代名詞不算明確手選
} zc_source;

typedef struct {
    size_t index; // 完整詞條的 zc_entry.index
    zc_source source;
} zc_observation;

// 一次提交依序學習。未打完、模糊音或推翻自動修正的區段傳 ZC_SKIP，
// 不學該段，也不跨過去學詞對。失敗時不改動計數與偏好。
bool zc_personal_learn(zc_personal *p, const zc_observation *path, size_t n);
// 聯想詞是唯一跨提交的詞對，不指定讀音。兩個詞面均為 NUL 結尾。
bool zc_personal_follow(zc_personal *p, const char *left, const char *word);

typedef struct {
    double uni, bi, context, total;
    double evidence, word_evidence;
} zc_usage;

// left 為 NULL 或空字串時表示句首。
double zc_personal_total(const zc_personal *p);
zc_usage zc_personal_usage(const zc_personal *p, const char *left, const char *word);

// path 是提交路徑。selected 是被路徑中長詞包住的手選區間，
// rejected 是被換掉的自動修正。start 是整句中的音節位置。
typedef struct { size_t start, index; } zc_selection;
typedef struct {
    const zc_observation *path;
    size_t count;
    const zc_selection *selected, *rejected;
    size_t selected_count, rejected_count;
    // 可提供與整句等長的已解析讀音。有效音節優先於詞條，保留輕聲擴充前的輸入與近音片段的鄰音。
    const zc_syllable *context;
    size_t context_len;
} zc_commit;

typedef struct zc_undo zc_undo;
// undo 可傳 NULL。取得的紀錄只在同一份個人資料上有效，使用後仍須 free。
bool zc_personal_commit(zc_personal *p, const zc_commit *event, zc_undo **undo);
bool zc_personal_follow_undo(zc_personal *p, const char *left, const char *word, zc_undo **undo);
bool zc_personal_remove(zc_personal *p, const char *word, bool forget, zc_undo **undo);
bool zc_personal_relearn(zc_personal *p, const char *word, zc_undo **undo);
bool zc_personal_restore(zc_personal *p, zc_undo *undo);
void zc_undo_free(zc_undo *undo);

// 支援系統詞、已晉升片語與自訂詞。索引在學習、還原或重載任一詞庫後須重新取得。
bool zc_personal_reading(const zc_personal *p, size_t index, size_t pos, zc_syllable *out);
bool zc_personal_forgotten(const zc_personal *p, const char *word);

typedef struct {
    const char *text;
    bool assisted, explicit_pick, suspicious;
} zc_english_commit;

// 一次提交只計一次同名英文詞，查詢回傳最近一次親手輸入的拼法。
typedef struct {
    char text[49];
    double confirmed, days, usage;
    bool known, suspicious;
} zc_english_info;
bool zc_personal_english(zc_personal *p, const zc_english_commit *events, size_t count);
bool zc_english_lookup(const zc_personal *p, const char *word, zc_english_info *out);
bool zc_pronoun_variant(const zc_personal *p, const char *neutral, const char *const *cues, size_t n);

typedef struct {
    double share, margin, evidence;
    size_t max_pairs, max_evidence, max_word;
} zc_prune_policy;
typedef struct {
    size_t bi, context, uni, uses, pair_evidence, word_evidence, confirmed, zhuyin_keys, seen;
    bool ran;
} zc_prune_stats;
zc_prune_policy zc_default_prune_policy(void);
// 存檔前傳入目前的語言模型，依 advance 的 UTC 日執行。policy 為 NULL 時採預設值。
bool zc_personal_prune(zc_personal *p, const zc_lm *lm, const zc_prune_policy *policy,
                       bool if_due, zc_prune_stats *stats);

#define ZC_STORE_FORMAT 8
typedef enum { ZC_STORE_OK, ZC_STORE_INVALID, ZC_STORE_NEWER, ZC_STORE_NOMEM, ZC_STORE_IO } zc_store_status;
// 只收送 JSON 位元組。讀入失敗時禁止寫回，直到成功載入另一份資料。
// save 產物由呼叫端以 free 釋放。
zc_store_status zc_personal_load(zc_personal *p, const char *data, size_t size);
zc_store_status zc_personal_save(const zc_personal *p, char **data, size_t *size);

#endif
