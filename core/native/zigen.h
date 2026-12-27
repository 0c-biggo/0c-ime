#ifndef ZC_ZIGEN_H
#define ZC_ZIGEN_H

#include "session_internal.h"

// 速成與倉頡專屬的收碼和候選。session.c 只依 opt.kind 分派到這裡，其餘編輯行為與注音共用。
// 速成在 zigen.c；倉頡和使用者匯入的碼表都是一次打一個字，在 cangjie.c。
static inline bool zc_by_char(zc_input_kind kind) { return kind>=ZC_KIND_CANGJIE; }

typedef enum {
    ZC_ROOT_ERROR, // 配置失敗
    ZC_ROOT_DONE,
    ZC_ROOT_MENU, // 交給候選選單，*key 已換成選單認得的按鍵
    ZC_ROOT_NEXT, // 已收下前一個字，先送出再用同一鍵開始下一個
    ZC_ROOT_PASS  // 照一般按鍵處理
} zc_root_result;
zc_root_result zc_root_key(zc_session *s, const char **key, zc_snapshot *out);

// 收下還沒打完的碼。沒有字時，速成的 strict 響鈴並退回最後一鍵，其餘照字母送進組字。
bool zc_root_close(zc_session *s, bool strict, zc_snapshot *out);
// 速成候選的順序固定，只看字頻，不隨前文改變。罕用字排在最後。
bool zc_root_candidates(zc_session *s, size_t at, size_t len);

zc_root_result zc_cangjie_key(zc_session *s, const char **key, zc_snapshot *out);
bool zc_cangjie_close(zc_session *s);
bool zc_cangjie_suggest(zc_session *s);
bool zc_root_suggest(zc_session *s, const char *candidate);
bool zc_root_learn(zc_session *s);
bool zc_cangjie_accept(zc_session *s);
bool zc_cangjie_pick(zc_session *s, size_t id);
const char *zc_root_title(const zc_session *s); // 候選窗的標題，沒有時是 NULL
bool zc_root_recall(zc_session *s, zc_snapshot *out); // 用 * 查到的字送出後，提示它的字根與按鍵
// 碼表列出的字：row 是這一頁的第幾項，現在按不到的標成 '\1'；還要按空白才開始選時不反白。
char zc_table_label(const zc_session *s, size_t id, size_t row);
bool zc_table_waiting(const zc_session *s);
bool zc_turns_page(const zc_session *s, const char *k); // 選單裡這個鍵是不是翻頁（session.c）

bool zc_direct_key(const zc_options *o, char key); // 大易沒在打字時直接送標點或地址的鍵

bool zc_root_append(zc_session *s, char key);
const char *zc_menu_digit(const char *k); // 選字的數字鍵，含數字鍵盤，其他回傳 NULL
#endif
