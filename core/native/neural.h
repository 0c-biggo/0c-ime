#ifndef ZC_NEURAL_H
#define ZC_NEURAL_H

#include "decode.h"

// 兩種模型的 vocab.json。建立時複製索引，不借用輸入資料。
typedef struct zc_vocab zc_vocab;
zc_vocab *zc_vocab_new(const void *json, size_t bytes);
void zc_vocab_free(zc_vocab *v);

enum { ZC_PUNCT_CLASSES = 7, ZC_PUNCT_WINDOW = 128, ZC_PUNCT_MAX = 256 };
// 每窗包含 BOS 與任務 token。宿主填入 n × 7 的逐列機率，所有窗口共用一次提交的時限。
typedef bool (*zc_punct_score)(void *host, const int64_t *ids, size_t n, float *probs);
typedef struct {
    const zc_vocab *vocab;
    unsigned window, stride;
    double threshold;
    zc_punct_score score;
    void *host;
    bool (*begin)(void *host); // 可選，第一窗之前只呼叫一次，設定整段共用的期限
} zc_punctuator;

// 成功插入標點時回傳新字串，由呼叫者 free。無須插入或任一窗失敗時回傳 NULL，照送原文。
char *zc_punctuate(const zc_punctuator *p, const char *text);

enum { ZC_SEQ_MAX = 32, ZC_SEQ_CANDIDATES = 16, ZC_SEQ_CONTEXT = 64 };

// 供神經重排使用的整句路徑。文字與分段由呼叫端持有，詞條借用詞庫與個人模型。
typedef struct {
    char text[4*ZC_SEQ_MAX+1];
    double score;
    zc_segment segments[ZC_SEQ_MAX];
    size_t count;
    bool nonword_repeat, weak_prefix;
} zc_ranked;

zc_decode_status zc_visit_nbest(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                const char *left, size_t beam, double max_cost, bool prefix,
                                size_t k, zc_path_visitor visit, void *ctx);

// 每個前詞狀態保留 k 種不同的顯示文字。最多 32 個音節，out 至少 k 項（1..16）。
// 無解時成功回傳空清單。呼叫後可繼續查詢，更新個人模型前須讀完借用的詞條。
zc_decode_status zc_nbest_lattice(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                 const char *left, size_t beam, double max_cost, bool prefix,
                                 size_t k, zc_ranked *out, size_t *count);

typedef struct {
    const char *text;
    zc_path path;
} zc_seq_candidate;
typedef struct {
    const char *context; // UTF-8，至多取末 64 字
    const zc_syllable *reading;
    size_t length;
    const bool *tone_known; // NULL 表示全部已知
    size_t tone_count;
    const zc_seq_candidate *candidates;
    size_t count;
    bool allow_partial, text_only, digit_before;
} zc_seq_request;

// 輸入對應 qsel_score_packed。每個分支各有 count 列，宿主回傳實際填入的列數，失敗回傳 0。
typedef size_t (*zc_seq_score)(void *host, const void *packed, size_t bytes, float *scores, size_t rows);
typedef struct {
    const zc_vocab *vocab;
    bool allow_partial, unknown_tones, text_mode, neutral_expand;
    bool text_any_length; // 觸控模型明確支援多字文字評分時，允許九宮格跨拼法選字
    const zc_syllable *neutral;
    size_t neutral_count;
    zc_seq_score score;
    void *host;
} zc_sequence;

// 桌面融合設定。無前文時權重上限為 1，三音節內上限為 0.5。
// 輕聲擴充另取一組統計候選，neutral_penalty 為 0 時停用。
typedef struct {
    zc_sequence model;
    double weight, margin, text_weight, text_margin, hint_gap, neutral_penalty;
    size_t context_runes; // 0 不傳前文，最多 ZC_SEQ_CONTEXT 字
    bool digit_context; // 沒有文字前文時可接受前一字為數字的提示
    // 離線逐音節評測只觀察模型字表過濾前的請求，不評分。借用資料在回呼結束時失效。
    void (*observe)(void *host, const zc_seq_request *request);
} zc_rerank_options;

// 評分成功時寫入 count 個分數，輕聲與原音分支取較高者。失敗時不動 scores。
bool zc_score_sequence(const zc_sequence *p, const zc_seq_request *r, double *scores);

typedef struct {
    size_t winner, second; // 無提示時 second 為 SIZE_MAX
    double gap, gain; // 勝者領先次佳、領先統計首選的分數
} zc_decision;
// 統計首選固定為第 0 項。可用 vetoed 排除其他候選。分數無效時保留原首選。
zc_decision zc_decide(const zc_seq_candidate *rows, size_t count, const double *scores,
                      double weight, double margin, const bool *vetoed);

#endif
