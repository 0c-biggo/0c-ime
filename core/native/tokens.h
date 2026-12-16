#ifndef ZC_TOKENS_H
#define ZC_TOKENS_H

#include "neural.h"
#include "scalar.h"

enum { PAD=0, BOS=1, SEP=2, OUT=3, UNK=4, TASK=7, BASE_OFFSET=2, CHAR_OFFSET=8, TARGET_OFFSET=6 };
int64_t zc_char_id(const zc_vocab *v, uint32_t scalar);
int64_t zc_base_id(const zc_vocab *v, const char *base);

int zc_strip_tone(zc_syllable *s);
bool zc_expand_neutral(const zc_sequence *p, zc_syllable last);
#endif
