#ifndef ZC_STORE_H
#define ZC_STORE_H

#include "adapt.h"
#include "custom.h"
#include "system_lex.h"
#include <stdlib.h>
#include <string.h>

// 對應 personal.Store 的各張表。DIVERSITY 為衍生索引，EXTRA 保存其他模組的 JSON。
typedef enum {
    UNI, BI, CTX, USES, TOTAL, UNI_RD, BI_RD, WORD_EV, PAIR_EV, CONFIRMED,
    PICKED, SEEN, PHRASES, ORDER, TOMBS, READINGS, REJECTS, CORRECTIONS,
    ENGLISH, PRONOUNS, ZHUYIN_KEYS, EXTRA, DIVERSITY, TABLES
} field;

enum { HOUR = 3600, DAY = 24*HOUR, MAX_CORRECTION = 8, MAX_PHRASE = 4 };
typedef struct {
    double recent, lasting, today;
    int64_t updated, day;
} evidence;

typedef struct {
    evidence usage;
    int64_t updated;
    uint64_t serial;
    char word[4*MAX_CORRECTION+1];
    // 結尾依序接更正鍵、LeftWord、RightWord，都含 NUL。
} correction;

// 讀音計數以讀音鍵保存，索引只是當前詞庫的快取。offset 是本筆含讀音字串的總長。
typedef struct { double count; size_t index, offset; } rd_count;

// 交易期間不可就地改寫，交易第一次改動時留下舊值。字串與清單含結尾 NUL。
typedef struct {
    size_t n;
    _Alignas(uint64_t) char data[];
} blob;
typedef struct node {
    struct node *chain, *next, *prev;
    uint32_t hash;
    bool dirty;
    blob *v;
    char key[];
} node;
typedef struct {
    node **buckets, *head;
    size_t capacity, used;
} table;

typedef struct {
    zc_entry entry;
    zc_syllable input[MAX_PHRASE];
} phrase;

typedef struct {
    size_t start, end;
    zc_entry e;
    char *word;
    zc_source source;
    bool blocked, partial, suggested;
} segment;

typedef struct {
    double confirmed, days, usage;
    int64_t updated, day;
    unsigned daily;
    bool suspicious;
    char text[49];
} english_record;

typedef struct {
    double variant, neutral, manual_variant, manual_neutral;
    int last;
    uint64_t updated;
} pronoun_count;

typedef struct { const char *key; pronoun_count count; } cue;
typedef struct { pronoun_count count; size_t offset; } saved_cue;
typedef struct {
    pronoun_count all;
    uint64_t serial;
    size_t n;
    bool has_cues;
    saved_cue cues[]; // 後接 NUL 結尾的線索，offset 相對於 habit 開頭。
} habit;

const char *zc_palette_find(const char *word, bool symbols, int *tab, size_t *index);
bool english(const char *w, char normalized[49]);
bool bound_english(zc_personal *p);
bool save_habit(zc_personal *p, const char *key, const habit *h, cue *items, size_t n);
bool probe_pronoun(const zc_personal *p, const segment *path, size_t n, size_t at, size_t len, char *word);
bool learn_pronouns(zc_personal *p, const segment *path, size_t n);
bool show_pronouns(const zc_personal *p, segment *path, size_t n, const zc_entry *locks);

// 只保存指向固定目錄的字串。選單紀錄不參與一般詞彙學習的復原。
enum { EMOJI_LIMIT=64, SYMBOL_LIMIT=10 };
typedef struct { const char *word; double score; int64_t at; } recent_item;
typedef struct { recent_item items[EMOJI_LIMIT]; size_t count; } recent_list;
typedef struct change change;
struct zc_personal {
    const zc_lexicon *lex;
    const zc_custom *custom;
    zc_custom *owned_custom; // 宿主提供的初始詞庫仍由宿主釋放
    table fields[TABLES];
    recent_list emoji, symbols;
    const char *palette_tab;
    phrase *phrases;
    size_t nphrases;
    uint64_t serial, generation, revision;
    double habit_lift, type_prior, mu; // 模型參數，不寫入 user.json
    double start_mu; // 句首另用的 mu，字根才有。0 是不分
    int64_t now, pruned_day;
    int64_t wall_time; // 宿主最近提供的秒數，批次時間不沿用學習的整點時間
    bool time_set, writing, failed;
    zc_store_status blocked;
    change *journal;
};

static inline double zc_mu(const zc_personal *p) {
    return p ? p->mu : ZC_MU;
}

static inline double zc_model_prob(const zc_personal *p, double uni, double bi) {
    double mu=zc_mu(p);
    return mu*bi+(1-mu)*uni;
}

// 詞庫修改沿用同一份 journal，完成整批後才呼叫 finish。
bool zc_unlearn(zc_personal *p, const char *word, bool forget);
bool zc_learn_custom(zc_personal *p, const char *word, const char *key, zc_syllable *s, size_t n);

// 候選顯示後詞條被刪除時，由組字提供已手選的詞面與完整讀音。manual 與 path 等長。
bool zc_commit_resolved(zc_personal *p, const zc_commit *ev, const zc_entry *manual, zc_undo **undo);

static inline zc_entry text(const char *s) {
    return (zc_entry){.surface=s, .bytes=strlen(s)};
}
static inline const char *str(const blob *v) { return v ? v->data : ""; }
static inline double number(const blob *v) {
    double x = 0;
    if (v) memcpy(&x, v->data, sizeof x);
    return x;
}
static inline uint64_t integer(const blob *v) {
    uint64_t x = 0;
    if (v) memcpy(&x, v->data, sizeof x);
    return x;
}

const blob *lookup(const zc_personal *p, field f, zc_entry a, zc_entry b);
static inline const blob *get(const zc_personal *p, field f, const char *k) {
    return lookup(p, f, text(k), (zc_entry){0});
}
static inline const blob *wordval(const zc_personal *p, field f, zc_entry w) {
    return lookup(p, f, w, (zc_entry){0});
}

void scale_counts(zc_personal *p, double factor);
bool putval(zc_personal *p, field f, const char *k, const void *data, size_t n);
static inline bool drop(zc_personal *p, field f, const char *k) {
    return putval(p,f,k,NULL,0);
}
static inline bool setnum(zc_personal *p, field f, const char *k, double x) {
    return putval(p,f,k,&x,sizeof x);
}
static inline bool setint(zc_personal *p, field f, const char *k, uint64_t x) {
    return putval(p,f,k,&x,sizeof x);
}
static inline bool addnum(zc_personal *p, field f, const char *k, double x) {
    return setnum(p,f,k,number(get(p,f,k))+x);
}
bool append_unique(zc_personal *p, field f, const char *key, const char *word);
bool erase_item(zc_personal *p, field f, const char *key, const char *word);
bool rebuild_phrases(zc_personal *p);
bool finish(zc_personal *p, uint64_t serial, zc_undo **undo);
void clear_personal(zc_personal *p);
bool entry_at(const zc_personal *p, size_t i, zc_entry *e);
size_t parse_key(const char *key, zc_syllable *input, size_t cap);
size_t entry_index(const zc_personal *p, const char *word, const char *rk);
bool reading_key(const zc_personal *p, size_t index, char *key);
bool add_reading(zc_personal *p, field f, const char *k, const char *rk, double weight);
evidence decayed(evidence e, int64_t now);
evidence accumulated(evidence e, int64_t now, double weight);
evidence usage(const blob *v);
bool observe(zc_personal *p, const char *left, const char *w, double weight, bool counts);
bool note_reading(zc_personal *p, const char *left, const char *word, zc_entry e, const char *rk, double weight);
bool manual_pick(zc_personal *p, const char *word, const char *rk, size_t len);
bool confirm_pick(zc_personal *p, const char *w, const char *rk, const zc_syllable *s, size_t len, bool manual);
bool is_manual(const zc_personal *p, zc_entry e);
bool is_rejected(const zc_personal *p, zc_entry e);
char *join(const char *a, const char *sep, const char *b);

#endif
