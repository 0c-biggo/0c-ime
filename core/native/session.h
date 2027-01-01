#ifndef ZC_SESSION_H
#define ZC_SESSION_H

#include "decode.h"
#include "english.h"
#include "neural.h"
#include "roots.h"

// 每個輸入框獨立持有組字和選字狀態。詞庫、語言模型及個人模型由宿主維護。
typedef struct zc_session zc_session;
typedef struct {
    double margin, short_extra, per_extra, neural_extra;
} zc_auto_policy;
// 可預建唯讀字頻表供同一組詞庫和模型的輸入框共用，最後一個輸入框結束後釋放。
typedef struct zc_charfreq zc_charfreq;
zc_charfreq *zc_charfreq_new(const zc_lexicon *lex, const zc_lm *lm);
void zc_charfreq_free(zc_charfreq *f);

// 觸控鍵盤提供單一注音與相對於按中鍵的成本。呼叫結束後即可釋放。
typedef struct { const char *symbol; double cost; } zc_near_key;
typedef struct {
    double weight, penalty, max_cost; // weight > 0 才啟用，max_cost 未指定時為 8
    double missed, swap, repeat, rejoin; // 各項成本大於零才啟用
} zc_spatial_options;

// 對應 core/inputstyle.Rules。全零沿用未指定輸入樣式的行為。
typedef struct {
    unsigned version;
    enum { ZC_PUNCT_DEFAULT, ZC_PUNCT_MS, ZC_PUNCT_STANDARD, ZC_PUNCT_CHEWING } punctuation;
    enum { ZC_SHIFT_DISABLED, ZC_SHIFT_WIDTH, ZC_SHIFT_SPACE, ZC_SHIFT_SINGLE } shift_space;
    enum { ZC_LETTER_INLINE, ZC_LETTER_COMMIT, ZC_LETTER_LOWER } shift_letter;
    enum { ZC_TAB_DEFAULT, ZC_TAB_CYCLE, ZC_TAB_SEGMENT } tab;
    enum { ZC_CAND_LENGTH, ZC_CAND_GRID, ZC_CAND_NEXT } candidate_tab;
    bool caps_lower, horizontal, reopen_tone, up_cycle, space_select, enter_commit;
} zc_input_style;

// 輸入法種類，與使用者選的注音鍵盤排列無關。詞庫種類不合時 zc_session_new 回傳 NULL。
// 靈米（嘸蝦米碼表）與自訂碼表用使用者匯入的碼表，行列與大易用資料包裡的，打法同倉頡。
typedef enum {
    ZC_KIND_ZHUYIN, ZC_KIND_QUICK, ZC_KIND_CANGJIE, ZC_KIND_LINGMI, ZC_KIND_TABLE, ZC_KIND_ARRAY, ZC_KIND_DAYI, ZC_KINDS
} zc_input_kind;

// 符號選單的呼叫鍵（設定 symbol_menu_key）。全零是兩者都用，行為與沒有此設定時相同。
typedef enum {
    ZC_SYMBOL_MENU_BOTH,            // Shift＋' 與反引號都開（預設）
    ZC_SYMBOL_MENU_SHIFT_APOSTROPHE, // 只有 Shift＋'，反引號照一般按鍵
    ZC_SYMBOL_MENU_BACKTICK         // 只有反引號（既有習慣），Shift＋' 照舊打「；」
} zc_symbol_menu_key;

// symbols.txt 的內容，由宿主讀檔後借給核心：data 借用到下次呼叫 symbol_file 或 session 結束，
// 核心只在呼叫當下解析並複製需要的字串。present 為 false 表示檔案不存在；
// stamp 是宿主的版本標記（例如修改時間與大小合成），沒變時核心用解析快取、不重讀。
typedef struct {
    const char *data;
    size_t bytes;
    uint64_t stamp;
    bool present;
} zc_symbol_file;

typedef struct {
    zc_input_kind kind;
    zc_personal *root_words; // 字根產品共用的詞面紀錄與自訂詞，不用這份模型解碼字根
    const zc_table *table; // 靈米以後的種類才有，借用到 session 結束
    const zc_lexicon *char_frequency; // 碼表猜字用的字頻：倉頡的詞庫，借用到 session 結束。沒有就看單獨成詞的頻率
    bool dayi_address; // 大易的 ' [ ] - \ ` 打號路街鄉鎮巷，預設是標點
    zc_layout layout;
    zc_input_style style;
    bool esc_keep_composition, space_inserts_space, advance_after_select;
    bool auto_candidates; // 組字時預覽候選，Shift＋數字選字
    bool chinese_completion_off; // 停用中文續字，保留同音改寫及英文補字
    bool right_accepts_rewrite; // 句尾 → 也接受已顯示的改字建議，預設關閉
    bool error_hint, english_autocomplete, caps_lock_english, no_learning;
    bool shift_symbol_halfwidth, all_symbols_halfwidth, ctrl_punct;
    zc_symbol_menu_key symbol_menu_key;
    // symbols.txt 的來源（與設定檔同層，宿主決定路徑）：開符號選單時呼叫，改檔下次開表生效。
    // NULL 表示不讀自訂檔，用內建目錄。symbol_host 是宿主自己的指標，核心不解讀。
    zc_symbol_file (*symbol_file)(void *host);
    void *symbol_host;
    bool disable_emoji, hide_equals; // 預設等號開啟 Emoji，第一項可選回等號
    bool mixed_input, vocab_keys; // vocab_keys 對應 Preview02 的組字加詞與反悔鍵
    const zc_english *dictionary;
    zc_charfreq *chars; // NULL 時由 engine 建一份共用，直接建立 session 則自行建表
    double document_weight; // 文件末詞和句首機率混合的權重，桌面 0.1，(0,1] 外停用
    bool document_context_off; // 忽略宿主的前文確認
    bool output_simplified; // 送出時依 tw2s 和詞條讀音轉成簡體
    bool cjk_latin_space, cjk_digit_space; // 只在送出時補漢字與半形英文、數字之間的空格
    bool mixed_with_toneless; // 觸控注音走聲調選填，實體按鍵走中英混打
    bool abbreviation; // 大千聲調選填時，單一聲母或介音可代表整個音節
    zc_spatial_options spatial;
    bool nine_segment; // 九宮格連續按鍵，自動切分音節
    bool toneless; // 大千聲調選填、全拼空白送出、小鶴雙拼逐字轉換
    unsigned fuzzy_select, fuzzy_auto; // zc_expand 的配對遮罩，auto 也提供選字
    const char *selection_keys; // 建立時複製選字鍵（每頁個數或 10 個），無效或 NULL 時用 1234567890
    unsigned candidate_columns; // 0 或 1 直排，2..5 多排，大於 5（目前傳 10，快照回報每頁個數 8、9 或 10）橫排
    bool candidate_before_cursor;
    unsigned candidate_page_size; // 8、9 或預設 10
    const zc_punctuator *punct; // 借用至 session 結束，NULL 表示停用補標點
    const zc_rerank_options *rerank; // 借用唯讀設定與字表，NULL 時只用統計解碼
    const zc_auto_policy *auto_policy; // 借用至 session 結束，NULL 使用預設近音門檻
    const zc_tuning *tuning; // 建立時複製，NULL 沿用桌面預設
    bool english_context; // 觸控混打可將組字內緊鄰的英文詞當成中文的前詞（APP#33）
} zc_options;
// 關掉只對注音有意義的選項，建立速成或倉頡輸入框時會套用。新增注音專屬選項時也要列進去。
void zc_root_options(zc_options *o);
zc_personal *zc_root_personal(const zc_lexicon *lex); // 字根用的空白個人資料，帶字根的語言模型權重

typedef enum {
    ZC_KEY, ZC_VIEW, ZC_CANCEL, ZC_COMMIT, ZC_TOGGLE, ZC_MODE, ZC_CAPS_LOCK, ZC_PAUSE,
    ZC_UNDO_LEARN, ZC_SELECT, ZC_MOVE, ZC_CANDIDATES, ZC_PAGE, ZC_DISPLAY, ZC_CLOSE, ZC_ACCEPT,
    ZC_SYMBOL, ZC_NINE_READING, ZC_BACKSPACE, ZC_FIX, ZC_CONTEXT, ZC_PREDICT,
    ZC_FORGET, ZC_UNLEARN, ZC_LITERAL, ZC_ACCEPT_COMPLETION, ZC_UNHANDLED
} zc_action;

typedef struct {
    zc_action action;
    // LITERAL 用 length 指定尾端打過的音節數。它和 ACCEPT_COMPLETION、指定整句的 COMMIT 都以 key 傳入文字。
    const char *key; // 可見 ASCII、空白，或 proto.KeyEnter 等按鍵名稱
    size_t index;    // SELECT 候選 ID、MOVE 音節位置、CANDIDATES 詞長、PAGE 頁碼或 DISPLAY 欄數
    bool on, private_input;
    const char *group; // SYMBOL 的九宮格鍵組。空時 key 是直接輸入的注音符號。
    size_t length; // FIX 用 index、length 指定音節範圍，key 是詞面。NINE_READING 用 index、key 指定讀音，length 可指定鍵數。
    const zc_near_key *neighbors;
    size_t near_count;
    bool context_enabled; // ZC_CONTEXT 宣告外殼支援確認。on=false 清除前文
    uint64_t context_id; // on=true 時回傳前一次提交的確認碼
    bool digit_known, digit_before; // 外殼可在未組字時告知游標前是否為半形數字
    bool restore; // ZC_TOGGLE 立即切回注音，外殼已確認中間沒有其他操作
} zc_request;

enum { ZC_NINE_MAX=12 };
typedef struct {
    size_t at, current, count;
    bool pending;
    size_t key;
    uint8_t keys[3*ZC_NINE_MAX];
    zc_syllable readings[3*ZC_NINE_MAX]; // 依常用程度，同分依鍵組內的順序
} zc_nine_readings;

typedef struct {
    size_t at, key, keys;
    zc_syllable reading;
    bool anchor, fixed, partial;
} zc_nine_segment;

typedef struct {
    size_t start, length; // 組字區內的 Unicode 字元位置，text 為 NULL 時沒有提示
    const char *text;
} zc_hint;

typedef struct {
    const char *style;
    size_t bytes; // 依序取用 preedit 的 UTF-8 位元組，每段沒有結尾 NUL
    bool unfinished; // 失焦提交時不照畫面送出
} zc_preedit_segment;

typedef struct {
    const char *preedit, *commit, *suggestion;
    const zc_preedit_segment *preedit_segments;
    size_t preedit_count;
    bool english_autocomplete, english_pending, english_can_start;
    size_t cursor, utf16;
    uint64_t revision, context_id; // 本次提交可確認時才附 context_id
    bool handled, composing, english, bell, paused, caps_lock, caps_english, output_simplified, full_width;
    size_t page, pages, start, length, count, first_id;
    int highlight; // 反白的候選在這一頁的位置，-1 是沒有
    const char *kind; // emoji、kaomoji、phrases、start，其他為 NULL
    size_t ids[10]; // 選取用的固定 ID，first_id 僅代表本頁在清單中的起點
    const char *items[10], *notes[10], *labels[10];
    char keys[10]; // 每項的 ASCII 選字鍵，英文補全為 0；空白是空白鍵，'\1' 表示現在按不到
    const char *title;
    unsigned columns;
    bool step_keys; // 可用 j／k 移到相鄰詞
    bool preview; // 注音組字時預覽候選，保留原有注音鍵與補全操作
    bool auto_listed; // 速成打完字自動列出、還沒在選字：空白翻頁，方向鍵照舊移動游標
    const zc_range *corrected; // 自動修正區段，Unicode 字元位置 [begin,end)
    size_t corrected_count;
    zc_range marked; // 組字加詞的標示範圍 [begin,end)，優先於 corrected
    const char *notices[2]; // 操作結果與標示中的提示
    size_t notice_count;
    bool vocab_changed, forgot, personal_changed;
    zc_syllable pending;
    const zc_nine_segment *nine_segments;
    size_t nine_count;
    zc_nine_readings nine; // count 為 0 時沒有可選讀音
    zc_hint reading_hint, suggestion_edit;
    bool suggestion_right; // 用 → 接受提示，不是 Tab
} zc_snapshot;

// 依 ctrl_punct 的對照順序列出可送進引擎的 Ctrl＋標點。
#define ZC_CTRL_PUNCT_KEYS ",.';?!:()"

// 讀取設定中的 rules 物件，僅成功時更改 style 和 candidate_page_size。
bool zc_apply_style(zc_options *options, const char *json, size_t bytes);
typedef struct {
    char idle[121], full_width[95];
    bool tone_mark;
} zc_idle_keys;
zc_idle_keys zc_style_keys(const zc_options *options);

// 比較句首輸入與鎖定參考詞的分數，不改變輸入框或把參考詞加入候選。無路徑為負無限大。
bool zc_session_compare(const zc_session *s, const zc_reading_row *rows, size_t n,
                        const char *const *words, size_t count, double *output, double *reference);
zc_session *zc_session_new(zc_personal *model, const zc_lm *lm, zc_options options);
void zc_session_free(zc_session *s);
// 包含開啟中的候選選單，不觸發重新解碼或改變快照。
bool zc_session_composing(const zc_session *s);
// 離線評測用。依目前已確認前文與學習狀態，獨立解碼給定的完整讀音，不提交或學習。
zc_decode_status zc_session_nbest(zc_session *s, const zc_reading_row *rows, size_t n,
                                  size_t k, zc_path_visitor visit, void *ctx);
// 全域設定切換時，宿主在各輸入框套用，不改動當下的組字或候選。
void zc_set_output_simplified(zc_session *s, bool enabled);
void zc_set_document_weight(zc_session *s, double weight);
// 回傳合併前的音節數（最多三個），超出組字範圍回傳 0。
size_t zc_typed_at(const zc_session *s, size_t at, zc_syllable out[3]);
// at 是組字中的音節位置。超出範圍時分別回傳空字串、空清單。
zc_syllable zc_reading_at(const zc_session *s, size_t at);
zc_nine_readings zc_nine_at(const zc_session *s, size_t at);
// 依位置列出目前自動近音修正的音節，詞首附上顯示文字。selected 區分主動修正與必須換音，門檻可以是零。
// 不觸發解碼，不改變學習與快照。回呼只在本次查詢期間借用文字和讀音。
typedef bool (*zc_auto_visitor)(void *ctx, size_t at, const char *word, const char *typed,
                                const char *matched, bool selected, double gain, double threshold);
bool zc_visit_auto(const zc_session *s, zc_auto_visitor visit, void *ctx);
// 非同步分數就緒時重算。顯示後模型已變、開著候選或有手選等情況回傳 false，保留畫面。
// 成功後以 ZC_VIEW 讀取快照。與 zc_handle 在同一輸入執行緒呼叫。
bool zc_rescore(zc_session *s);
// 快照內的字串借用 session 的空間，到下一次 handle、rescore 或 free 為止。
// 回傳 false 表示請求無效或配置失敗。是否交還應用程式看快照的 handled。
bool zc_handle(zc_session *s, zc_request request, zc_snapshot *out);
// 查詢待定音節的候選，不收進組字。結果借用至下次預覽、handle 或 free。
bool zc_preview_pending(zc_session *s, zc_snapshot *out);
#endif
