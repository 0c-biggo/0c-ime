#ifndef ZC_SESSION_INTERNAL_H
#define ZC_SESSION_INTERNAL_H

#include "session.h"
#include "repeat.h"
#include "rerank.h"
#include "mixed.h"
#include "symbols.h"
#include "fuzzy.h"
#include "nine.h"
#include "spatial.h"
#include "roots.h"

// 許氏按鍵能改變先前的聲母。暫存到字面文字時把組音器連同退格歷史移交給輸入框。
typedef struct hsu_history {
    struct hsu_history *next;
    zc_composer comp;
    bool used;
} hsu_history;

// 已完成的音節與字面符號共用位置。手選詞按字鎖定，避免保留會隨詞庫改變的索引。
typedef struct {
    zc_syllable reading, locked_reading;
    zc_nine_choices nine;
    zc_nine_span seg;
    zc_touch_keys *touch;
    zc_merge merge;
    bool abbreviated;
    zc_syllable taken;
    // 候選與試打會覆寫搜尋空間，保留已顯示路徑的近音診斷。
    zc_syllable auto_match;
    bool auto_selected;
    double auto_gain, auto_threshold;
    bool untoned, near_lock, changed, stable;
    char literal[16], fixed[5];
    size_t span, reject, rejected_len;
    size_t next_index; // 基準路徑中緊鄰手選詞的完整詞條，0 表示沒有，其他為 index+1
    bool local_match, segmentation;
    zc_source source;
    bool tracked, assisted, explicit_pick, suggested, retyped;
    char keys[MIXED_KEY_CAP];
    enum { KEY_DEFAULT, KEY_PICKED, KEY_APPLIED, KEY_DECLINED } zhuyin_key;
    char literal_key[8], extra_key;
    // 原樣注音逐字佔格。只在起點保留原讀音、字數與可否接回後續讀音。
    uint8_t width;
    bool unfinished, prefix;
    hsu_history *history;
    int boundary; // 詞被字面文字切開，-1 / 1 表示分隔符在左 / 右
} cell;

typedef struct {
    char *word;
    size_t at, length;
    bool raw, physical, custom, corrected;
    zc_syllable *readings;
    size_t reading_count;
    char *note, *display;
    size_t id;
    double order; // 字根候選的字頻
} option;

enum { FACES, KAOMOJI, FIRST_SYMBOL };

enum { ZC_PREDICTIONS=8, ZC_CONTEXT_WORD=8 };
typedef struct {
    char word[4*ZC_CONTEXT_WORD+1];
    char text[4*ZC_SEQ_CONTEXT+1]; // 神經選字與字根猜字看的前文，可含標點
} zc_document;

enum { ZC_TAIL_BYTES=48, ZC_TAIL_HISTORY=16 };
typedef struct {
    size_t start, length, saved;
    char word[ZC_TAIL_BYTES+1];
    zc_composer comp;
    zc_touch_keys *pending;
    bool symbol_pending;
    cell cells[];
} zc_tail;

struct zc_session {
    zc_tail *tails[ZC_TAIL_HISTORY];
    size_t tail_count;
    bool document_enabled, digit_left;
    bool document_joined; // confirmed 是這段組字緊接著的字，外殼還沒核對（zc_join_document）
    zc_document confirmed, pending;
    uint64_t request_id, pending_id;
    char *predictions[ZC_PREDICTIONS];
    size_t prediction_count;
    char predicted_left[4*ZC_CONTEXT_WORD+1];
    zc_personal *model;
    zc_decoder *d;
    zc_options opt;
    zc_composer comp, retype;
    bool may_retype;
    struct {
        zc_composer comp;
        char latin[65];
        mixed_choice choice;
        size_t assisted;
    } toggle;
    zc_undo *undo;
    bool english, paused, privacy, caps, caps_english, tone_done, dropped, blocked;
    bool dirty, dismissed, space_commit, local_blocked, learning_cleared;
    uint64_t generation, revision;
    uint32_t tone;
    zc_syllable refused_symbol, retry_symbol;
    char refused, tone_key;
    bool py_toneless, symbol_pending;
    char *english_left;
    size_t english_left_cap;
    char *py, *py_preview, sp_keys[2];
    size_t py_n, py_cap, py_preview_cap, sp_at;
    char latin[65], accepted[65], suffix[120];
    // 聲調選填不開混打，只需保留可能構成自訂英文詞的最近 32 鍵。
    char run_keys[ZC_CUSTOM_LENGTH+1];
    size_t run_start[ZC_CUSTOM_LENGTH], run_count;
    enum { NORMAL_MENU, ENGLISH_MENU, MIXED_MENU, SYLLABLE_MENU, PALETTE_MENU, SYMBOL_MENU } menu_kind;
    int tab;
    bool palette_commit, palette_changed;
    zc_range kaomoji;
    mixed_choice choice;
    zc_syllable phonetic, tone_candidate, hint;
    size_t tone_at, tone_count, retyped_count;
    zc_syllable retyped; // 混打清單中，原有帶聲調候選之後的改錯候選
    zc_syllable trial[2];
    char replacement[49];
    size_t assisted;
    cell *cells;
    size_t n, cursor, capacity;
    zc_syllable *input;
    zc_entry *locks;
    zc_local_pick *local;
    size_t local_cap;
    zc_reading_row *rows;
    zc_variants *variants;
    zc_hypothesis *hypotheses;
    size_t variant_stride;
    zc_nine *nine;
    zc_touch_keys *touch_keys, *pending_keys;
    hsu_history *histories;
    zc_syllable lone_bases[64];
    bool pending_initial, merge_dirty;
    zc_nine_segment *segments;
    bool segment_dirty;
    zc_session *touch_preview;
    zc_range *corrected;
    bool appended, auto_changed;
    segment *path;
    size_t count;
    char *preedit, *commit, *suggestion;
    char **verbatim;
    size_t verbatim_count, verbatim_cap;
    size_t byte_cap, pending_bytes, style_cap;
    zc_preedit_segment *styles;
    option *menu;
    size_t options, highlight, menu_cap;
    char keys[11], *title;
    bool full_width, symbol_prefix, style_grid, keep_cycle;
    struct {
        option *menu;
        size_t count, cap, split, index;
        int kind;
        bool before;
    } cycle;
    bool root_changed, root_hint, root_hint_stale;
    bool root_failed; // 碼表沒有這個碼，而且已經按過空白
    uint64_t now_ms; // 這次請求的時間（zc_request.at_ms）
    uint64_t erased_at; // 上一次用 Backspace 刪字根的時間，中間有別的操作就歸零
    size_t spare_erases; // 連按清掉整個碼時多清了幾個字根，接著連按的 Backspace 最多這麼多次不動作
    bool root_after_guess; // 正在打的碼接在自動送出的猜測後面
    bool root_choosing; // 按過空白，正在同碼的字裡選
    bool root_quick; // 列出的是行列的簡碼
    zc_syllable root_recalled; // 用 * 查到的字的碼，字送出後提示
    bool passive_menu; // 組字時自動列出的候選，除選字與翻頁鍵外照常打字
    size_t split; // 多字詞後接單字清單的起點
    bool before;
    unsigned display_columns;
    zc_syllable *completion;
    size_t completion_start, completion_count, completion_cap;
    size_t suffix_offset, rewrite_offset;
    size_t repair_length;
    zc_syllable repair_reading[8];
    struct zc_repair_undo *repair_undo;
    bool preview, picking, marking;
    bool arrived; // 剛用 → 回到句尾。連按或按住的 → 不接受提示，按了別的鍵才恢復
    size_t anchor;
    char *notice;
    bool allow_rerank, can_rank, neural_suggestion;
    zc_ranking ranking;
};

bool zc_needs_charfreq(const zc_options *o); // 單獨打不含聲調的音節時要用詞內字頻
bool zc_repair_hint(zc_session *s, size_t start);
bool zc_accept_repair(zc_session *s);
bool zc_undo_repair(zc_session *s);
void zc_forget_repair(zc_session *s);
bool zc_ms_raw(char key);

// 單鍵設定與「所有符號鍵打半形」共用組字與閒置放行規則。只看實際按出的字元，' 仍可用於切字或倚天的 ㄘ。
static inline bool zc_keycap_halfwidth(const zc_options *o, char key) {
    return o->all_symbols_halfwidth || (key=='\\' && o->halfwidth_backslash) ||
           (key=='_' && o->halfwidth_underscore) || (key=='"' && o->halfwidth_double_quote);
}

bool zc_change_segmentation(zc_session *s);
bool zc_lock_word(zc_session *s, size_t at, size_t length, const char *word, zc_source source);
void zc_cut_tail(zc_session *s, size_t start);
void zc_clear_tails(zc_session *s);
bool zc_literal_tail(zc_session *s, size_t length, const char *word, zc_snapshot *out);
bool zc_undo_tail(zc_session *s);
void zc_touch_finish(zc_session *s, cell *c);
bool zc_reserve(zc_session *s, size_t cells); // 插入前先要到足夠的格數，zc_insert_cell 不檢查
void zc_insert_cell(zc_session *s, cell c);
void zc_erase_cell(zc_session *s, size_t at);
bool zc_layout_rows(zc_session *s, size_t a, size_t b, size_t lo, size_t hi, unsigned fuzzy, bool automatic);
void zc_unlock_reading(zc_session *s, size_t at);
void zc_close_menu(zc_session *s);
bool zc_offer(zc_session *s, zc_entry e, size_t at, size_t len, bool raw);
bool zc_open_palette(zc_session *s, bool symbols, size_t at, size_t length);
bool zc_open_symbol_at(zc_session *s, const char *word, size_t at, size_t length);
bool zc_cycle_palette(zc_session *s, int step);
bool zc_palette_title(zc_session *s, zc_snapshot *out);
bool zc_phrase_tab(const zc_session *s);
void zc_clear_predictions(zc_session *s);
bool zc_predict(zc_session *s);
void zc_prediction_snapshot(zc_session *s, zc_snapshot *out);
const char *zc_english_left(zc_session *s, size_t start);
void zc_document_scoring(zc_session *s, size_t start);
void zc_document_text(const zc_session *s, const char *text, zc_document *next);
void zc_clear_document(zc_session *s);
void zc_confirm_document(zc_session *s, zc_request r, bool composing);
void zc_document_tail(zc_session *s, zc_document *out);
void zc_offer_document(zc_session *s, zc_document next);
void zc_join_document(zc_session *s);
void zc_leave_document(zc_session *s);
bool zc_output(zc_session *s, bool punctuate, zc_document *next);
bool zc_space_commit(zc_session *s);
bool zc_resolve_segment(zc_session *s, segment g, bool for_output, zc_syllable *out);
void zc_clear_verbatim(zc_session *s);
void zc_remember_palette(zc_session *s, const char *word);
bool zc_close_private_palette(const zc_session *s);
size_t zc_literal_start(const cell *cells, size_t n, size_t pos);
size_t zc_literal_end(const cell *cells, size_t n, size_t pos);

zc_syllable zc_lone_key(const zc_session *s, size_t at);
bool zc_prefer_key(zc_session *s, zc_syllable *y);
bool zc_learn_keys(zc_session *s);
bool zc_notice(zc_session *s, zc_snapshot *out, const char *fmt, ...);
bool zc_preedit_snapshot(zc_session *s, zc_snapshot *out);
bool zc_mark_snapshot(zc_session *s, zc_snapshot *out);
bool zc_add_mark(zc_session *s, zc_snapshot *out, size_t lo, size_t hi, char *word);
bool zc_forget_option(zc_session *s, zc_snapshot *out, const char *word, bool english_word);

#endif
