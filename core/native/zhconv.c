#include "zhconv.h"
#include "scalar.h"
#include <stdlib.h>
#include <string.h>

typedef struct { uint32_t first; uint16_t offset, length; } mapping;
#include "zhconv.inc"

typedef struct { const mapping *rows; size_t count; } dictionary;
#define DICT(a) ((dictionary){a,sizeof(a)/sizeof(*a)})

// 同一首字內已按長度遞減排列，第一個符合的就是最長詞。
static const mapping *match(dictionary d, const uint32_t *p, size_t n) {
    size_t lo=0,hi=d.count;
    while (lo<hi) {
        size_t mid=lo+(hi-lo)/2;
        if (d.rows[mid].first<*p) lo=mid+1;
        else hi=mid;
    }
    for (; lo<d.count && d.rows[lo].first==*p; ++lo) {
        const mapping *m=d.rows+lo;
        if (m->length<=n && !memcmp(p+1,units+m->offset,(m->length-1)*sizeof(*p))) return m;
    }
    return NULL;
}

// 建表時已核對每個詞的輸出與鍵字元數相同，直接在原位置替換。第一本命中就停止。
static void convert(uint32_t *p, size_t n, dictionary first, dictionary second) {
    for (size_t i=0; i<n;) {
        const mapping *m=match(first,p+i,n-i);
        if (!m && second.count) m=match(second,p+i,n-i);
        if (!m) { ++i; continue; }
        memcpy(p+i,units+m->offset+m->length-1,m->length*sizeof(*p));
        i+=m->length;
    }
}

static void segment(uint32_t *p, size_t n) {
    convert(p,n,DICT(TWVariantsRevPhrases),DICT(TWVariants));
    convert(p,n,DICT(TSPhrases),DICT(TSCharacters));
}

// TSPhrases 的最長詞各自成段，其間連續未命中的字合成一段。
static void span(uint32_t *p, size_t n) {
    size_t start=0;
    for (size_t i=0; i<n;) {
        const mapping *m=match(DICT(TSPhrases),p+i,n-i);
        if (!m) { ++i; continue; }
        if (i>start) segment(p+start,i-start);
        segment(p+i,m->length);
        i+=m->length;
        start=i;
    }
    if (start<n) segment(p+start,n-start);
}

static char *put_scalar(char *p, uint32_t r) {
    if (r<0x80) *p++=(char)r;
    else {
        if (r>=0x10000) {
            *p++=(char)(0xf0 | (r>>18));
            *p++=(char)(0x80 | ((r>>12)&63));
        } else if (r>=0x800) *p++=(char)(0xe0 | (r>>12));
        else *p++=(char)(0xc0 | (r>>6));
        if (r>=0x800) *p++=(char)(0x80 | ((r>>6)&63));
        *p++=(char)(0x80 | (r&63));
    }
    return p;
}

char *zc_tw2s(const char *text, const uint32_t *pins, size_t count) {
    if (!text || (count && !pins)) return NULL;
    size_t bytes=strlen(text);
    if (bytes>(SIZE_MAX-1)/4) return NULL;
    uint32_t *r=malloc((bytes ? bytes : 1)*sizeof(*r));
    if (!r) return NULL;
    const char *q=text, *end=text+bytes;
    size_t n=0;
    while (q<end) {
        if (!zc_next_scalar(&q,end,r+n)) { free(r); return NULL; }
        ++n;
    }
    convert(r,n,DICT(CJK_Compatibility_Ideographs),(dictionary){0});
    size_t start=0;
    for (size_t i=0; i<n && i<count; ++i) {
        uint32_t v=pins[i];
        if (!v) continue;
        if (v>0x10ffff || (v>=0xd800 && v<=0xdfff)) { free(r); return NULL; }
        span(r+start,i-start);
        r[i]=v;
        start=i+1;
    }
    span(r+start,n-start);
    char *out=malloc(4*n+1);
    if (out) {
        char *p=out;
        for (size_t i=0; i<n; ++i) p=put_scalar(p,r[i]);
        *p=0;
    }
    free(r);
    return out;
}
