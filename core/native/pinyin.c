#include "pinyin.h"
#include "tokens.h"
#include <stdlib.h>
#include <string.h>

enum { MAX_LETTERS=6, MAX_ARCS=MAX_LETTERS*5 };
typedef struct {
    char key[MAX_LETTERS+1];
    zc_syllable base;
    char canonical[MAX_LETTERS+1], pair[3];
} spelling;
#include "pinyin_table.h"

static const spelling *find_spelling(const char *keys, size_t n) {
    if (!n || n>MAX_LETTERS) return NULL;
    size_t lo=0, hi=sizeof(inventory)/sizeof(*inventory);
    while (lo<hi) {
        size_t mid=lo+(hi-lo)/2;
        int cmp=strncmp(keys,inventory[mid].key,n);
        if (!cmp && !inventory[mid].key[n]) return inventory+mid;
        if (cmp>0) lo=mid+1;
        else hi=mid;
    }
    return NULL;
}

static const spelling *reverse(zc_syllable y) {
    for (size_t i=0; i<sizeof(inventory)/sizeof(*inventory); ++i)
        if (!strcmp(y.text,inventory[i].base.text)) return inventory+i;
    return NULL;
}

const char *zc_py_display(zc_syllable y, bool untoned, char out[12]) {
    zc_syllable base=y;
    int tone=zc_strip_tone(&base);
    const spelling *p=reverse(base);
    if (!p) return strcpy(out,y.text);
    strcpy(out,p->canonical);
    if (!untoned) {
        size_t len=strlen(out);
        out[len]=(char)('0'+tone);
        out[len+1]=0;
    }
    return out;
}

char zc_sp_initial(zc_syllable y) {
    zc_strip_tone(&y);
    const spelling *p=reverse(y);
    return p ? *p->pair : 0;
}

static const spelling *pair(char a, char b) {
    if (a<'a' || a>'z' || b<'a' || b>'z') return NULL;
    unsigned i=xiaohe[a-'a'][b-'a'];
    return i ? inventory+i-1 : NULL;
}

bool zc_sp_pair(char a, char b) { return pair(a,b)!=NULL; }

bool zc_sp_preview(const char *keys, size_t n, char **buf, size_t *cap) {
    if (n>SIZE_MAX/4-1) return false;
    char *out=zc_grow(*buf,cap,4*n+4,1);
    if (!out) return false;
    *buf=out;
    char first=0;
    for (size_t i=0; i<n; ++i) {
        if (keys[i]=='\'') continue;
        if (!first) {
            if (out!=*buf) *out++=' ';
            first=keys[i];
            continue;
        }
        const spelling *p=pair(first,keys[i]);
        if (p) { strcpy(out,p->key); out+=strlen(p->key); }
        else { *out++=first; *out++=keys[i]; }
        first=0;
    }
    if (first=='v' || first=='i' || first=='u') {
        *out++=first=='v' ? 'z' : first=='i' ? 'c' : 's';
        *out++='h';
    } else if (first) *out++=first;
    *out=0;
    return true;
}

typedef struct {
    size_t vowels, syllables, next;
    zc_hypothesis items[MAX_ARCS];
    uint8_t widths[MAX_ARCS];
} position;

// 同一段若本身是完整拼音就不拆開。其餘列舉所有切法，同時計算無路徑時的退路。
// 退路先減少沒打隔音符號的 a、o、e，再取音節最少、前面最長的切法。
static bool chunk(position *pos, zc_reading_row *rows, const char *letters, size_t a,
                  size_t b, size_t n, int tone, bool *ambiguous) {
    bool whole=find_spelling(letters+a,b-a)!=NULL;
    *ambiguous |= !whole;
    for (size_t i=b; i-->a;) {
        if (whole && i!=a) continue;
        position *x=pos+i;
        rows[i].items=x->items;
        for (size_t j=whole ? b : i+1; j<=b && j-i<=MAX_LETTERS; ++j) {
            const spelling *p=find_spelling(letters+i,j-i);
            if (!p) continue;
            zc_hypothesis variants[ZC_MAX_READINGS];
            zc_expand(ZC_PINYIN,p->base,true,0,variants);
            int t=j==n ? tone : 0;
            for (int k=t ? t-1 : 0; k<(t ? t : 5); ++k) {
                size_t index=rows[i].count++;
                x->items[index]=variants[k];
                x->widths[index]=(uint8_t)(j-i);
            }
            rows[i].untoned |= !t;
            if (j<b && !pos[j].next) continue;
            size_t vowels=j==b ? 0 : pos[j].vowels+(strchr("aoe",letters[j])!=NULL);
            size_t syllables=j==b ? 1 : 1+pos[j].syllables;
            if (!x->next || vowels<x->vowels || (vowels==x->vowels && syllables<=x->syllables)) {
                x->vowels=vowels;
                x->syllables=syllables;
                x->next=j;
            }
        }
    }
    return pos[a].next!=0;
}

zc_decode_status zc_py_split(zc_decoder *d, const zc_reading_row *left, const zc_entry *locks,
        size_t off, bool double_keys, const char *keys, size_t n, int tone,
        zc_syllable *out, size_t *count) {
    if (!d || !keys || !n || tone<0 || tone>5 || !out || !count ||
        (off && (!left || !locks))) return ZC_DECODE_INVALID;
    *count=0;
    if (double_keys) {
        char first=0;
        for (size_t i=0; i<n; ++i) {
            if (keys[i]=='\'') continue;
            if (!first) { first=keys[i]; continue; }
            const spelling *p=pair(first,keys[i]);
            if (!p) return ZC_NO_PATH;
            out[(*count)++]=p->base;
            first=0;
        }
        if (first || !*count) return ZC_NO_PATH;
    } else {
        if (n>SIZE_MAX-off) return ZC_DECODE_NO_MEMORY;
        zc_decode_status status=ZC_DECODE_NO_MEMORY;
        char *letters=malloc(n);
        position *pos=calloc(n,sizeof(*pos));
        zc_reading_row *rows=calloc(off+n,sizeof(*rows));
        const uint8_t **widths=calloc(off+n,sizeof(*widths));
        size_t *next=calloc(off+n,sizeof(*next));
        zc_entry *fixed=calloc(off+n,sizeof(*fixed));
        if (!letters || !pos || !rows || !widths || !next || !fixed) goto done;
        size_t length=0;
        for (size_t i=0; i<n; ++i) if (keys[i]!='\'') letters[length++]=keys[i];
        bool ambiguous=false;
        status=ZC_NO_PATH;
        for (size_t a=0, b=0, i=0; i<=n; ++i) {
            if (i<n && keys[i]!='\'') { ++b; continue; }
            if (b>a && !chunk(pos,rows+off,letters,a,b,length,tone,&ambiguous)) goto done;
            a=b;
        }
        if (!length) goto done;
        if (ambiguous) {
            if (off) {
                memcpy(rows,left,off*sizeof(*left));
                memcpy(fixed,locks,off*sizeof(*locks));
            }
            for (size_t i=0; i<length; ++i) widths[off+i]=pos[i].widths;
            d->locks=fixed;
            status=zc_graph_cuts(d,rows,widths,MAX_LETTERS,off+length,next);
            d->locks=NULL;
            if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) goto done;
        }
        for (size_t i=0; i<length;) {
            size_t j=status==ZC_DECODE_OK ? next[off+i]-off : pos[i].next;
            const spelling *p=find_spelling(letters+i,j-i);
            if (!p) { status=ZC_NO_PATH; goto done; }
            out[(*count)++]=p->base;
            i=j;
        }
        status=ZC_DECODE_OK;
done:
        free(fixed); free(next); free(widths); free(rows); free(pos); free(letters);
        if (status!=ZC_DECODE_OK) return status;
    }
    if (tone) {
        zc_hypothesis variants[ZC_MAX_READINGS];
        zc_expand(ZC_PINYIN,out[*count-1],true,0,variants);
        out[*count-1]=variants[tone-1].reading;
    }
    return ZC_DECODE_OK;
}
