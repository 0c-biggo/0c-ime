#ifndef ZC_NINE_H
#define ZC_NINE_H

#include "session.h"

typedef struct {
    uint8_t count, complete;
    zc_syllable items[2*ZC_NINE_MAX];
} zc_nine_choices;

// 3 個注音位置，每鍵最多 37 個相異的注音符號。
typedef struct { uint16_t symbols[37]; size_t count; } zc_group;
typedef struct {
    zc_group keys[3];
    uint8_t count;
    int8_t anchor; // -1 可續打，0 省調，1..5 指定聲調
    bool fixed, joined;
} zc_nine_span;

typedef struct { zc_syllable y; double score, tones[6]; } zc_base_prior;
typedef struct {
    size_t count;
    zc_group keys[3];
    // 各合法音節五聲的句首機率，另存省調及作為開頭時的最大值。
    struct { double tones[6], prefix; } prior[22][4][14];
    zc_base_prior bases[22*4*14];
    size_t base_count;
} zc_nine;

zc_nine_choices zc_spell(const zc_nine *n, const zc_group *keys, size_t count, int tone, bool pending, bool tail);
bool zc_seg_active(const zc_session *s);
bool zc_seg_open(const zc_session *s);
bool zc_seg_key(zc_session *s, zc_group key);
bool zc_seg_anchor(zc_session *s, int tone);
bool zc_seg_backspace(zc_session *s);
bool zc_seg_clear(zc_session *s);
bool zc_seg_fix(zc_session *s, size_t at, const char *word, size_t length);
bool zc_seg_touches(const zc_session *s, size_t at, size_t len);
zc_decode_status zc_seg_candidates(zc_session *s, size_t a, size_t b, size_t at, size_t len, zc_candidates *list);
bool zc_seg_find(zc_session *s, size_t at, size_t len, const char *word, zc_entry *match);
bool zc_seg_select(zc_session *s, size_t at, size_t len, const zc_syllable *readings, size_t n);
bool zc_resegment(zc_session *s);
void zc_seg_snapshot(const zc_session *s, zc_snapshot *out);


zc_nine *zc_nine_new(const zc_lexicon *lex, const zc_lm *lm);
zc_nine_choices zc_nine_list(const zc_nine *nine, bool pending, int tone);
bool zc_nine_symbol(zc_session *s, const char *symbol, const char *group);
bool zc_finish_nine(zc_session *s, int tone);
bool zc_fix_nine(zc_session *s, size_t at, const char *reading);
void zc_nine_snapshot(const zc_session *s, zc_snapshot *out);
static inline bool zc_nine_pending(const zc_nine *nine) { return nine && nine->count; }

#endif
