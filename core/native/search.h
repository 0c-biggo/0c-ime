#ifndef ZC_SEARCH_H
#define ZC_SEARCH_H

// 解碼、前綴與候選查詢共用的內部狀態。
#include "decode.h"
#include "store.h"
#include "roots.h"

bool zc_pinned(const zc_decoder *d, const blob *picked, const char *key, zc_entry word);
void zc_pin_candidates(zc_decoder *d, size_t count, const blob *picked, const char *key);

typedef struct state {
    zc_segment seg;
    uint32_t id;
    double score;
    const struct state *prev;
} state;

typedef struct {
    uint32_t id;
    zc_entry entry;
    double uni, log_weight, rest, cost;
} suffix_arc;

typedef struct {
    zc_entry character;
    const char *key;
    uint64_t serial;
    double cost;
} choice;

typedef struct {
    choice picked;
    state *items;
    size_t count, capacity;
    zc_range suffix;
    double plain, split; // 左詞沒有前後文時的後續最佳分數，split 是左詞切開較長的詞時
    size_t longest;
} row;

typedef struct {
    size_t at, length, reading;
    zc_entry left;
    double factor;
} mass_cache;

enum { MAX_UNTONED_ARCS=64 };
typedef struct {
    size_t count;
    bool sorted;
    zc_candidate items[MAX_UNTONED_ARCS];
} arc_pool;

// 本次組字的手選更正，讀音與左右鄰都相同時優先於已存紀錄。
typedef struct {
    char key[(MAX_CORRECTION+2)*sizeof(zc_syllable)];
    char word[4*MAX_CORRECTION+1];
    size_t start, length;
    zc_entry next;
    bool forgotten; // 停止學習的手選只遮住同鍵更正，不提供組字加分。
} zc_local_pick;

struct zc_decoder {
    zc_tuning tuning;
    zc_search_stats *stats; // 只在離線 N-best 評測期間借用
    const zc_local_pick *local;
    size_t local_count, local_length;
    const zc_syllable *local_input;
    arc_pool *pools;
    size_t pool_cap;
    const zc_personal *personal;
    const zc_entry *locks; // 每個音節的鎖定字，首字的 length 是鎖定範圍，其他查詢為 NULL
    const zc_syllable *input; // 僅搜尋期間使用
    zc_entry document;
    double document_weight;
    uint32_t document_id;
    bool after_number, before_number;
    uint32_t number_width, number_left, number_end; // 位數、跨數字左字、同位數單字結尾
    struct zc_charfreq *chars;
    zc_syllable lone;
    const zc_syllable *lone_bases;
    size_t lone_count;
    enum { ZC_EXACT, ZC_NEAR, ZC_SYMBOL_EDIT } candidate_mode;
    bool probe, system_only; // 混打試讀合計同字的完整詞與前綴
    const zc_reading_row *lattice;
    // 按鍵圖才有寬度表。一般組字和已收的左文每個音節都走一步。
    const uint8_t *const *widths;
    size_t max_width, arc_width, left_width;
    zc_syllable *primary;
    size_t primary_cap;
    double max_cost;
    mass_cache scale[256];
    const zc_lexicon *lex;
    const zc_lm *lm;
    row *rows;
    size_t capacity;
    const state **front;
    size_t front_cap;
    zc_segment *path;
    size_t path_cap;
    zc_candidate *candidates;
    size_t candidate_cap;
    suffix_arc *arcs;
    size_t arc_cap;
};

typedef struct {
    zc_range sys;
    const zc_syllable *input;
    size_t length, personal, custom_len;
    zc_range custom;
} matches;

// 一次只走一個詞，沿詞庫中存在的前綴深入。詞條長度欄位為 uint8_t。
typedef struct {
    size_t depth, limit, at;
    size_t end, pos[UINT8_MAX+1];
    size_t next[UINT8_MAX+1];
    double costs[UINT8_MAX+1];
    bool corrected[UINT8_MAX+1];
    zc_syllable reading[UINT8_MAX];
} zc_walk;

void zc_walk_init(zc_walk *w, const zc_decoder *d, size_t at, size_t end);
bool zc_walk_next(zc_walk *w, const zc_decoder *d, const zc_syllable *input, matches *it);
zc_decode_status zc_use_rows(zc_decoder *d, const zc_reading_row *rows, size_t n, double max_cost);

static inline size_t zc_limit(const zc_decoder *d) {
    size_t max = zc_lex_longest(d->lex);
    if (!d->personal) return max;
    size_t longest=zc_custom_longest(d->personal->custom);
    if (max<longest) max=longest;
    return d->personal->nphrases && max<MAX_PHRASE ? MAX_PHRASE : max;
}

static inline double zc_prior(const zc_decoder *d, zc_entry word, uint32_t id) {
    double uni=zc_lm_uni(d->lm,id);
    if (!d->personal || !zc_custom_has(d->personal->custom,word)) return uni;
    double floor=zc_lm_custom_floor(d->lm,word.length);
    return uni>floor ? uni : floor;
}

matches zc_matches(const zc_decoder *d, const zc_syllable *input, size_t len);
bool zc_next(const zc_decoder *d, matches *it, zc_entry *e);
bool zc_next_phrase(const zc_decoder *d, matches *it, bool prefix, zc_entry *e);

static inline bool zc_context(const zc_decoder *d, uint32_t id, zc_entry e) {
    return (d->document_weight && e.bytes==3 && !memcmp(e.surface,"<s>",3)) ||
           zc_lm_has_left(d->lm,id) || zc_has_context(d->personal,e);
}

bool zc_walk_allowed(const zc_decoder *d, const zc_walk *w, zc_entry e);
bool zc_allowed(const zc_decoder *d, size_t at, size_t n, zc_entry e);
bool zc_has_untoned(const zc_decoder *d, size_t n);
size_t zc_match_correction(const zc_decoder *d, const char *key, size_t at, size_t n);
void zc_context_key(char *out, const zc_syllable *s, size_t n, size_t i, size_t j);
void zc_number_choices(zc_decoder *d, const zc_syllable *input, size_t n);
void zc_choices(const zc_decoder *d, const zc_syllable *input, size_t n, row *rows);
double zc_penalty(const row *rows, size_t start, size_t len, zc_entry e);
void zc_prepare_mass(zc_decoder *d, const zc_syllable *input, size_t n);
bool zc_charfreq_matches(const struct zc_charfreq *f, const zc_lexicon *lex, const zc_lm *lm);
// 字在所有詞裡的合計機率。y 是這個字的讀音或字根碼。
double zc_char_mass(const struct zc_charfreq *f, zc_entry word, zc_syllable y);
double zc_char_uni(const zc_decoder *d, zc_entry word, double uni);
void zc_context_completion(const zc_decoder *d, zc_entry word, uint32_t id, double uni,
                          double *prior, double *evidence);
double zc_score_log(double p);
double zc_word_prob(const zc_decoder *d, zc_entry left, zc_entry word, double uni, double bi,
                    bool specific, double *prior);
double zc_local_score(const zc_decoder *d, size_t at, zc_entry left, zc_entry word, double score);
double zc_arc_log(zc_decoder *d, size_t at, uint32_t left_id, zc_entry left,
                   zc_entry word, double uni, double bi, double log_weight, double cost);

void *zc_grow(void *buf, size_t *capacity, size_t need, size_t width);
size_t zc_frontier(zc_decoder *d, const row *r, size_t beam);
zc_decode_status zc_forward(zc_decoder *d, const zc_syllable *input, size_t n, size_t stop,
                            const char *left, size_t beam);
// 最佳路徑和 N-best 共用詞庫列舉、省調裁切及前綴彙總。
zc_decode_status zc_graph_begin(zc_decoder *d, const zc_reading_row *rows,
        const uint8_t *const *widths, size_t max_width, size_t n);
void zc_graph_end(zc_decoder *d);
zc_decode_status zc_graph_cuts(zc_decoder *d, const zc_reading_row *rows,
        const uint8_t *const *widths, size_t max_width, size_t n, size_t *next);
typedef bool (*zc_word_visit)(void *ctx, zc_entry e, double cost, size_t end);
bool zc_visit_words(zc_decoder *d, const zc_syllable *input, size_t n, size_t at,
                    zc_word_visit visit, void *ctx);
size_t zc_all_frontier(zc_decoder *d, const row *r, size_t beam, bool all);
// 僅計入搜尋自身的配置，略過呼叫端輸出及計時工具。
static inline void *zc_search_grow(const zc_decoder *d, void *buf, size_t *cap, size_t need, size_t width) {
    size_t old=*cap;
    void *p=zc_grow(buf,cap,need,width);
    if (d->stats && *cap!=old) d->stats->allocated_bytes+=*cap*width;
    return p;
}

typedef enum { ZC_TOP_STATES, ZC_ALL_STATES, ZC_TARGET_STATES } zc_state_order;
bool zc_sorted_states(zc_decoder *d, const row *r, zc_state_order order);
typedef void (*zc_tail_visit)(void *ctx, const state *prev, zc_segment g, double score, bool capped);
bool zc_finish_prefix(zc_decoder *d, const zc_syllable *input, size_t n, state *winner,
                      size_t first, zc_state_order order, zc_tail_visit visit, void *ctx);

// 從不含結尾 NUL 的 UTF-8 詞面取字，不切斷多位元組字元。
static inline zc_entry zc_slice(zc_entry e, size_t start, size_t end) {
    size_t begin = 0, pos = 0;
    for (size_t i = 0; i < end; ++i) {
        if (pos == e.bytes) return (zc_entry){0};
        if (i == start) begin = pos;
        ++pos;
        while (pos < e.bytes && (e.surface[pos] & 0xc0) == 0x80) ++pos;
    }
    return (zc_entry){.surface = e.surface+begin, .index = SIZE_MAX,
                      .bytes = pos-begin, .length = (uint8_t)(end-start)};
}

#endif
