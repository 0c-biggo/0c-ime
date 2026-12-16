#include "vocab_query.h"
#include "custom_internal.h"
#include "repeat.h"
#include "scalar.h"
#include <math.h>

bool zc_rank_word(zc_decoder *d, const char *word, const char *key, zc_rank *out) {
    *out=(zc_rank){0};
    const zc_personal *p=d->personal;
    if (!p) return false;
    out->learned=integer(lookup(p,READINGS,text(word),text(key)))!=0;
    size_t n=zc_custom_han_length(word);
    zc_syllable input[ZC_CUSTOM_LENGTH];
    if (!n || !zc_custom_parse(key,input,n)) return true;
    char normalized[sizeof(input)]={0};
    for (size_t i=0; i<n; ++i) {
        if (i) strcat(normalized," ");
        strcat(normalized,input[i].text);
    }
    zc_path path;
    zc_decode_status status=zc_decode_exact(d,input,n,NULL,8,&path);
    if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) return false;
    size_t bytes=0;
    for (size_t i=0; i<path.count; ++i) bytes+=path.segments[i].entry.bytes;
    char *output=malloc(bytes+1);
    if (!output) return false;
    char *end=output;
    for (size_t i=0; i<path.count; ++i) {
        zc_entry e=path.segments[i].entry;
        memcpy(end,e.surface,e.bytes);
        end+=e.bytes;
    }
    *end=0;
    zc_candidates list;
    if (zc_candidates_in_context(d,input,n,NULL,8,0,n,&list)!=ZC_DECODE_OK) {
        free(output);
        return false;
    }
    zc_pin_candidates(d,list.count,NULL,normalized);
    out->output=output;
    out->first=!strcmp(output,word);
    for (size_t i=0; i<list.count; ++i) {
        if (zc_same(list.items[i].entry,text(word))) {
            out->index=i+1;
            out->page=i/9+1;
            break;
        }
        if (!out->first && !i) out->ahead=list.items[i].entry;
    }
    // 候選首位仍可能輸給整句解碼的另一種切詞。
    if (!out->first && out->index==1) out->ahead=text(output);
    return true;
}

// 只需累加單字表裡出現過的字音。多字詞的詞頻用來排序同權重的讀音和提示破音字。
typedef struct {
    zc_entry ch;
    zc_syllable reading;
    double mass;
} support;

struct zc_annotator {
    const zc_lexicon *lex;
    const zc_lm *lm;
    size_t size;
    support slots[];
};

static size_t support_index(const zc_annotator *a, zc_entry ch, zc_syllable reading) {
    uint32_t h=2166136261u;
    for (size_t i=0; i<ch.bytes; ++i) h=(h^(unsigned char)ch.surface[i])*16777619u;
    for (size_t i=0; reading.text[i]; ++i) h=(h^(unsigned char)reading.text[i])*16777619u;
    size_t at=h%a->size;
    while (a->slots[at].ch.bytes && (!zc_same(a->slots[at].ch,ch) ||
           strcmp(a->slots[at].reading.text,reading.text))) at=(at+1)%a->size;
    return at;
}

zc_annotator *zc_annotator_new(const zc_lexicon *lex, const zc_lm *lm) {
    if (!lex || !lm) return NULL;
    size_t count=zc_lex_count(lex), singles=0;
    zc_entry e;
    for (size_t i=0; i<count; ++i)
        if (zc_lex_entry(lex,i,&e) && !e.correction && e.length==1) ++singles;
    if (singles>((SIZE_MAX-sizeof(zc_annotator))/sizeof(support)-1)/2) return NULL;
    size_t size=2*singles+1;
    zc_annotator *a=calloc(1,sizeof(*a)+size*sizeof(support));
    if (!a) return NULL;
    a->lex=lex;
    a->lm=lm;
    a->size=size;
    for (int pass=0; pass<2; ++pass) {
        for (size_t i=0; i<count; ++i) {
            if (!zc_lex_entry(lex,i,&e) || e.correction || !e.length || (e.length>1)!=pass ||
                zc_slice(e,0,e.length).bytes!=e.bytes) continue;
            double mass=pass ? zc_lm_uni(lm,zc_lm_find(lm,e.surface,e.bytes)) : 0;
            for (size_t j=0; j<e.length; ++j) {
                zc_syllable y;
                if (!zc_lex_reading(lex,i,j,&y)) { free(a); return NULL; }
                zc_entry ch=zc_slice(e,j,j+1);
                support *s=a->slots+support_index(a,ch,y);
                if (!pass) *s=(support){ch,y,0};
                else if (s->ch.bytes) s->mass+=mass;
            }
        }
    }
    return a;
}

void zc_annotator_free(zc_annotator *a) { free(a); }

void zc_annotation_free(zc_annotation *out) {
    for (size_t i=0; i<out->count; ++i) free(out->chars[i].options);
    free(out->chars);
    *out=(zc_annotation){0};
}

typedef struct { zc_syllable y; double weight, mass; } reading_option;

static void top_two(double top[2], double x) {
    if (x>top[0]) { top[1]=top[0]; top[0]=x; }
    else if (x>top[1]) top[1]=x;
}

static bool options(const zc_annotator *a, zc_annotated_char *c) {
    size_t start=zc_lex_first_surface(a->lex,c->ch), end=start;
    zc_entry e;
    while (zc_lex_by_surface(a->lex,end,&e) && zc_same(e,c->ch)) ++end;
    if (start==end) return true;
    reading_option *items=calloc(end-start,sizeof(*items));
    if (!items) return false;
    size_t n=0;
    for (size_t i=start; i<end; ++i) {
        if (!zc_lex_by_surface(a->lex,i,&e) || e.correction || e.length!=1) continue;
        zc_syllable y;
        if (!zc_lex_reading(a->lex,e.index,0,&y)) { free(items); return false; }
        double mass=a->slots[support_index(a,c->ch,y)].mass;
        // 保持詞庫順序作最後的平手判定。
        size_t j=n++;
        while (j && (items[j-1].weight<e.prw || (items[j-1].weight==e.prw && items[j-1].mass<mass))) {
            items[j]=items[j-1];
            --j;
        }
        items[j]=(reading_option){y,e.prw,mass};
    }
    if (n && !(c->options=calloc(n,sizeof(*c->options)))) { free(items); return false; }
    double weight[2]={0}, mass[2]={0};
    for (size_t i=0; i<n; ++i) {
        const char *key=items[i].y.text;
        size_t j=0;
        while (j<c->count && strcmp(c->options[j].text,key)) ++j;
        if (j<c->count) continue;
        c->options[c->count++]=items[i].y;
        // 同一個音的輕聲變體仍可選，但不單獨觸發破音字提示。
        size_t base=strlen(key)/3*3;
        if (!strcmp(key+base,"˙")) {
            for (j=0; j<n; ++j) {
                const char *other=items[j].y.text;
                if (i!=j && strlen(other)/3*3==base && !memcmp(key,other,base)) break;
            }
            if (j<n) continue;
        }
        top_two(weight,items[i].weight);
        top_two(mass,items[i].mass);
    }
    c->ambiguous=(weight[0]>0 && weight[1]>=0.5*weight[0]) || (mass[0]>0 && mass[1]>=0.1*mass[0]);
    free(items);
    return true;
}

typedef struct { double score; size_t index, start; } step;

bool zc_annotate(const zc_annotator *a, const char *word, zc_annotation *out) {
    *out=(zc_annotation){.english=zc_custom_is_english(word)};
    if (!*word || out->english || a->lex==zc_lex_empty()) return true;
    size_t n=0;
    for (const char *p=word; *p; ++p) n+=(*p&0xc0)!=0x80;
    step *path=calloc(n+1,sizeof(*path));
    out->chars=calloc(n,sizeof(*out->chars));
    if (!path || !out->chars) goto failed;
    const char *p=word, *end=p+strlen(p);
    for (size_t i=1; i<=n; ++i) {
        const char *begin=p;
        uint32_t r;
        if (!zc_next_scalar(&p,end,&r)) goto failed;
        zc_annotated_char *c=out->chars+out->count++;
        c->ch=(zc_entry){.surface=begin,.bytes=(size_t)(p-begin)};
        if (!options(a,c)) goto failed;
        path[i].score=-INFINITY;
        for (size_t j=i>8 ? i-8 : 0; j<i; ++j) {
            if (!isfinite(path[j].score)) continue;
            const char *first=out->chars[j].ch.surface;
            zc_entry part={.surface=first,.bytes=(size_t)(p-first)}, pick={0}, e;
            for (size_t k=zc_lex_first_surface(a->lex,part); zc_lex_by_surface(a->lex,k,&e) && zc_same(part,e); ++k)
                if (!e.correction && e.length==i-j && (!pick.length || e.prw>pick.prw)) pick=e;
            if (!pick.length) continue;
            double score=path[j].score+log(zc_lm_uni(a->lm,zc_lm_find(a->lm,first,part.bytes)));
            if (score>path[i].score) path[i]=(step){score,pick.index,j};
        }
    }
    if (!isfinite(path[n].score)) {
        out->unknown=true;
        for (size_t i=0; i<n; ++i) {
            zc_annotated_char *c=out->chars+i;
            if (c->count) c->reading=c->options[0];
        }
    } else {
        out->exists=zc_lex_has(a->lex,text(word));
        for (size_t i=n; i; i=path[i].start) {
            size_t start=path[i].start;
            for (size_t k=start; k<i; ++k) {
                zc_annotated_char *c=out->chars+k;
                if (!zc_lex_reading(a->lex,path[i].index,k-start,&c->reading)) goto failed;
                if (i-start>1) c->ambiguous=false;
            }
        }
    }
    free(path);
    return true;
failed:
    free(path);
    zc_annotation_free(out);
    return false;
}
