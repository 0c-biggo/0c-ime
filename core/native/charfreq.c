#include "search.h"
#include "repeat.h"
#include "session.h"

#include <math.h>
#include <stdlib.h>

// 單獨打省調音節時要算回詞內的字頻（#374）。同一個字按不含聲調的讀音分開。
typedef struct {
    zc_syllable base;
    uint32_t ch;
    double top, mass;
} stat_slot;

struct zc_charfreq {
    const zc_lexicon *lex;
    const zc_lm *lm;
    double baseline;
    size_t size;
    stat_slot slots[];
};

static int compare(const void *a, const void *b) {
    float x=*(const float *)a, y=*(const float *)b;
    return (x>y)-(x<y);
}

// 資料包沒有另存平滑值。至少 5% 且超過一個詞共用眾數時才扣除。
static bool baseline(zc_charfreq *f) {
    size_t n=zc_lm_words(f->lm);
    if (n<2) return true;
    if (n>SIZE_MAX/sizeof(float)) return false;
    float *p=malloc(n*sizeof(*p));
    if (!p) return false;
    for (size_t i=0; i<n; ++i) p[i]=(float)zc_lm_uni(f->lm,(uint32_t)i);
    qsort(p,n,sizeof(*p),compare);
    size_t best=1;
    for (size_t i=0,j; i<n; i=j) {
        for (j=i+1; j<n && p[i]==p[j]; ++j) {}
        if (j-i>best && j-i>=(n+19)/20) {
            f->baseline=p[i];
            best=j-i;
        }
    }
    free(p);
    return true;
}

static stat_slot *char_slot(zc_charfreq *f, zc_entry word, zc_syllable y) {
    if (!word.bytes || word.bytes>4) return NULL;
    uint32_t ch=0;
    memcpy(&ch,word.surface,word.bytes);
    y.text[strlen(y.text)/3*3]=0;
    uint32_t hash=ch*2654435761u; // 字根碼沒有讀音可打散，先把字本身打散
    for (size_t i=0; y.text[i]; ++i) hash=(hash^(unsigned char)y.text[i])*16777619u;
    size_t i=(hash^(hash>>16))&(f->size-1);
    while (f->slots[i].top && (ch!=f->slots[i].ch || strcmp(y.text,f->slots[i].base.text)))
        i=(i+1)&(f->size-1);
    return f->slots+i;
}

static bool aligned(zc_entry e) {
    return !e.correction && zc_slice(e,0,e.length).bytes==e.bytes;
}

typedef struct { stat_slot *slot; size_t pos; double weight; } occurrence;

zc_charfreq *zc_charfreq_new(const zc_lexicon *lex, const zc_lm *lm) {
    if (!lex || !lm) return NULL;
    zc_entry e;
    size_t singles=0, size=8;
    for (size_t i=0; zc_lex_by_surface(lex,i,&e); ++i) singles+=e.length==1;
    while (size/2<singles) {
        if (size>SIZE_MAX/2) return NULL;
        size*=2;
    }
    if (size>(SIZE_MAX-sizeof(zc_charfreq))/sizeof(stat_slot)) return NULL;
    zc_charfreq *f=calloc(1,sizeof(*f)+size*sizeof(stat_slot));
    if (!f) return NULL;
    f->lex=lex;
    f->lm=lm;
    f->size=size;
    if (!baseline(f)) { free(f); return NULL; }
    // 僅留自己可作單字候選的字。先建索引，再走訪所有含這些字的詞。
    for (size_t i=0; zc_lex_by_surface(lex,i,&e); ++i) {
        zc_syllable y;
        if (e.length!=1 || !aligned(e) || !zc_lex_reading(lex,e.index,0,&y)) continue;
        stat_slot *s=char_slot(f,e,y);
        if (!s) continue;
        memcpy(&s->ch,e.surface,e.bytes);
        y.text[strlen(y.text)/3*3]=0;
        s->base=y;
        s->top=fmax(e.prw,s->top);
    }
    occurrence *seen=NULL;
    size_t cap=0;
    for (size_t i=0; zc_lex_by_surface(lex,i,&e);) {
        zc_entry word=e;
        double uni=zc_lm_uni(lm,zc_lm_entry_id(lm,word))-f->baseline;
        size_t n=0;
        do {
            if (uni<=0 || !aligned(e)) continue;
            for (size_t j=0; j<e.length; ++j) {
                zc_syllable y;
                if (!zc_lex_reading(lex,e.index,j,&y)) continue;
                stat_slot *s=char_slot(f,zc_slice(e,j,j+1),y);
                if (!s || !s->top) continue;
                // 變調或多讀音的同一個詞，每個位置、每個音只算最高權重一次。
                size_t k=0;
                while (k<n && (seen[k].slot!=s || seen[k].pos!=j)) ++k;
                if (k<n) seen[k].weight=fmax(seen[k].weight,e.prw);
                else {
                    occurrence *buf=zc_grow(seen,&cap,n+1,sizeof(*seen));
                    if (!buf) { free(seen); free(f); return NULL; }
                    seen=buf;
                    seen[n++]=(occurrence){s,j,e.prw};
                }
            }
        } while (zc_lex_by_surface(lex,++i,&e) && zc_same(word,e));
        for (size_t j=0; j<n; ++j) seen[j].slot->mass+=uni*seen[j].weight;
    }
    free(seen);
    return f;
}

void zc_charfreq_free(zc_charfreq *f) { free(f); }

bool zc_charfreq_matches(const zc_charfreq *f, const zc_lexicon *lex, const zc_lm *lm) {
    return f && f->lex==lex && f->lm==lm;
}

double zc_char_mass(const zc_charfreq *f, zc_entry word, zc_syllable y) {
    const stat_slot *s=char_slot((zc_charfreq *)f,word,y);
    return s && s->top ? s->mass : 0;
}

double zc_char_uni(const zc_decoder *d, zc_entry word, double uni) {
    if (!d->lone_bases) return uni;
    double top=0, score=0;
    size_t count=d->lone_count ? d->lone_count : 1;
    for (size_t i=0; i<count; ++i) {
        const stat_slot *s=char_slot(d->chars,word,d->lone_count ? d->lone_bases[i] : d->lone);
        if (!s || !s->top) continue;
        top=fmax(top,s->top);
        score=fmax(score,fmin(uni,d->chars->baseline)*s->top+s->mass);
    }
    if (!top) return uni;
    double value=score/top;
    return d->personal && zc_custom_count(d->personal->custom) ? fmax(value,uni) : value;
}
