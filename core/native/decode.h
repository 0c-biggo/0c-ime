#ifndef ZC_DECODE_H
#define ZC_DECODE_H

#include "lexicon.h"
#include "lm.h"
#include "personal.h"

typedef struct zc_decoder zc_decoder;
// 離線逐鍵評測。beam 為 0 時不限，continuation 為 0 時長詞不打折。
typedef struct {
    size_t beam;
    double continuation, min_conf, attention_cost, min_rewrite_conf;
    bool separate_continuation, rewrite_prefix;
} zc_tuning;
typedef struct {
    size_t start, end; // 音節位置 [start, end)
    zc_entry entry;
    bool partial; // 前綴只提供已打部分的 surface、bytes、length，不代表完整詞條
    size_t reading_index; // 實際走過的詞條，前綴只取該詞的前 end-start 音節
} zc_segment;

typedef struct {
    const zc_segment *segments;
    size_t count;
    double score; // 整條路徑的自然對數分數
} zc_path;

typedef enum {
    ZC_DECODE_OK, ZC_NO_PATH, ZC_DECODE_INVALID, ZC_DECODE_NO_MEMORY
} zc_decode_status;

// 每個輸入框持有一份可重用的搜尋空間，借用的詞庫和模型須比它長壽。
zc_decoder *zc_decoder_new(const zc_lexicon *lex, const zc_lm *lm);
void zc_decoder_free(zc_decoder *d);

// 逐條交付不同文字的前 k 條路徑。借用的分段僅在回呼期間有效。
// 評測可超過神經模型的輸入窗，搜尋、重複文字合併與排序仍共用同一實作。
typedef bool (*zc_path_visitor)(void *ctx, zc_path path, bool nonword_repeat, bool weak_prefix);
// 借用同一份詞庫上的個人模型。傳入 NULL 取消，釋放模型前須先解除或釋放解碼器。
bool zc_decoder_set_personal(zc_decoder *d, const zc_personal *p);

// 每一位置一個確定讀音，整句完整詞最佳路徑。left 為 NUL 結尾前詞，
// NULL 或空字串代表句首。beam 是有上下文的狀態數上限，0 不限，桌面預設 8。
// 結果有效至下次搜尋、更新個人模型或釋放 d。無解時 count 為 0、score 為負無限大。
zc_decode_status zc_decode_exact(zc_decoder *d, const zc_syllable *input, size_t n,
                                 const char *left, size_t beam, zc_path *out);

// 每列至少一個不重複的讀音，除整列為觸控合併讀音外，首項為成本 0 的原音。其他成本為非負自然對數。
// max_cost 是每個詞可累計的成本上限（0 不限），prefix 開啟句尾長詞預測。
typedef struct {
    const zc_hypothesis *items;
    size_t count;
    bool untoned; // 省調展開，整句搜尋可裁切，選字仍列出全部
    bool abbreviated; // 含未完成的尾音展開，整句搜尋另取前 24 個
    zc_range corrected; // 觸控修正讀音的索引範圍，後方還可有模糊音
} zc_reading_row;

zc_decode_status zc_decode_lattice(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                   const char *left, size_t beam, double max_cost,
                                   bool prefix, zc_path *out);

// 離線召回評測。使用空白個人模型與確定讀音，unpruned 解除 Beam 和 TopB，保留 TopM。
typedef struct {
    size_t scored_extensions, retained_prefixes, pruned_contexts;
    uint64_t allocated_bytes; // 搜尋工作區要求配置的位元組，含重新配置，不含回呼端
} zc_search_stats;
typedef struct { bool surface_segmentable, reading_reachable; } zc_reachability;

zc_decode_status zc_recall_nbest(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                 size_t k, bool unpruned, zc_search_stats *stats,
                                 zc_path_visitor visit, void *ctx);
// 另行限制目標文字，沒有可評分路徑時不呼叫 visit。text 是 n 個字的 UTF-8 字串。
zc_decode_status zc_audit_target(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                 const char *text, zc_reachability *out,
                                 zc_path_visitor visit, void *ctx);

// 離線前文診斷。允許較長的完整詞包含指定詞面，句尾前綴不能覆蓋它。
zc_decode_status zc_decode_constrained(zc_decoder *d, const zc_syllable *input, size_t n,
                                        size_t start, size_t length, const char *word,
                                        bool prefix, zc_path *out);

// 空白個人模型、確定讀音的分數拆解。前綴依完整詞去重後逐一交付。
typedef bool (*zc_contribution_visitor)(void *ctx, zc_entry word, double probability,
                                         double continuation, double mass);
bool zc_explain_segment(const zc_decoder *d, const zc_syllable *input, zc_entry left,
                         zc_segment segment, zc_contribution_visitor visit, void *ctx,
                         double *log_score);

// 使用桌面預設的句尾前綴規則，完整詞與尚未打完的長詞分開競爭。
zc_decode_status zc_decode_prefix(zc_decoder *d, const zc_syllable *input, size_t n,
                                  const char *left, size_t beam, zc_path *out);

typedef struct {
    zc_entry entry;
    size_t index; // 接有個人模型時，用 zc_personal_reading 讀取完整讀音
    double confidence;
    double mass; // 跨分段補全比較用的系統先驗，較長的延伸詞預設乘 0.5
} zc_completion;

// input 是要補全的尾段。left、display 只讀 surface、bytes。left 為 NULL 表示句首。
// 指定 display 時找目前字面的最佳完整詞（可能剛好等長）。display 為 NULL 時
// 尋找同音的較長詞，至少要打兩個音節。沒有符合的詞回傳 false。保留原解碼路徑。
bool zc_complete(const zc_decoder *d, const zc_syllable *input, size_t n,
                 const zc_entry *left, const zc_entry *display, zc_completion *out);

// 傳入整句及尾段起點，讓更正與補全證據可核對左鄰音節。
bool zc_complete_at(const zc_decoder *d, const zc_syllable *input, size_t n, size_t start,
                    const zc_entry *left, const zc_entry *display, zc_completion *out);

typedef struct {
    zc_entry entry;
    double score;
    double cost; // 這個候選實際使用的讀音成本
} zc_candidate;

typedef struct {
    const zc_candidate *items;
    size_t count;
} zc_candidates;

// 依已輸入的左右文排序 [start,end) 的候選。沒有符合詞條時成功回傳空清單。
// 與 zc_path 一樣，結果借用解碼器的空間，只能用到下次搜尋之前。
zc_decode_status zc_candidates_in_context(zc_decoder *d, const zc_syllable *input, size_t n,
                                          const char *left, size_t beam, size_t start,
                                          size_t end, zc_candidates *out);

zc_decode_status zc_candidates_lattice(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                       const char *left, size_t beam, double max_cost,
                                       size_t start, size_t end, zc_candidates *out);
#endif
