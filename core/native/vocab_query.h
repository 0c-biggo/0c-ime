#ifndef ZC_VOCAB_QUERY_H
#define ZC_VOCAB_QUERY_H

#include "decode.h"

typedef struct zc_annotator zc_annotator;
typedef struct {
    zc_entry ch;
    zc_syllable reading;
    zc_syllable *options;
    size_t count;
    bool ambiguous;
} zc_annotated_char;
typedef struct {
    zc_annotated_char *chars;
    size_t count;
    bool unknown, exists, english;
} zc_annotation;

// 詞面由呼叫端去掉頭尾空白，字元借用原字串。結果用 zc_annotation_free 釋放。
zc_annotator *zc_annotator_new(const zc_lexicon *lex, const zc_lm *lm);
void zc_annotator_free(zc_annotator *a);
bool zc_annotate(const zc_annotator *a, const char *word, zc_annotation *out);
void zc_annotation_free(zc_annotation *out);

typedef struct {
    char *output;
    zc_entry ahead;
    size_t index, page;
    bool first, learned;
} zc_rank;
// 解碼器須已連結個人模型。output 用 free 釋放，ahead 借用詞庫或 output。
bool zc_rank_word(zc_decoder *decoder, const char *word, const char *key, zc_rank *out);
#endif
