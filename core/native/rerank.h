#ifndef ZC_RERANK_H
#define ZC_RERANK_H

#include "neural.h"
#include "search.h"

typedef struct zc_score_cache zc_score_cache;
typedef struct {
    zc_syllable reading;
    char ch[5];
    size_t span;
} zc_shown;

typedef struct {
    zc_score_cache *cached;
    size_t used;
    zc_shown *shown;
    size_t capacity, length;
    zc_ranked hint;
    size_t hint_at;
    char replacement[4*ZC_SEQ_MAX+1];
} zc_ranking;

void zc_ranking_reset(zc_ranking *r);
void zc_remember_display(zc_ranking *r, const zc_syllable *input, size_t n,
                         const segment *path, size_t count);
typedef struct {
    bool known[ZC_SEQ_MAX], nine[ZC_SEQ_MAX], abbreviated[ZC_SEQ_MAX];
    bool digit_before;
} zc_reading_mask;
void zc_rerank(zc_ranking *r, const zc_rerank_options *opt, zc_decoder *d,
               const zc_reading_row *lat, const zc_syllable *input, size_t n,
               const zc_reading_mask *mask, const char *document,
               const segment *before, size_t count, size_t start, bool last, zc_path *path);
#endif
