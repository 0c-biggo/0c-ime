#ifndef ZC_ADAPT_H
#define ZC_ADAPT_H

#include "personal.h"
#include "lm.h"

#define ZC_MU 0.7
static inline double zc_system_prob(double uni, double bi) {
    return ZC_MU * bi + (1.0 - ZC_MU) * uni;
}

static inline zc_entry zc_bos(void) {
    return (zc_entry){.surface = "<s>", .bytes = 3};
}

double zc_kappa(const zc_personal *p, zc_entry left);
bool zc_adapted(const zc_personal *p);
void zc_adjust(const zc_personal *p, zc_entry *e);
bool zc_has_context(const zc_personal *p, zc_entry left);
bool zc_observed(const zc_personal *p, zc_entry left, zc_entry word);
double zc_evidence(const zc_personal *p, zc_entry left, zc_entry word);
// reading 為真時只計入這個讀音的觀察。prior 保留相同分母但不計入個人觀察。
double zc_probability(const zc_personal *p, zc_entry left, zc_entry word,
                      double uni, double bi, bool reading, double *prior);
double zc_reading_lift(const zc_personal *p, const zc_lm *lm, const zc_syllable *input,
                       zc_entry e);
#endif
