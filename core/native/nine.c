#include "session_internal.h"
#include "scalar.h"
#include <math.h>

static int tone_number(uint32_t r) {
    switch (r) {
    case U'ˉ': return 1;
    case U'ˊ': return 2;
    case U'ˇ': return 3;
    case U'ˋ': return 4;
    case U'˙': return 5;
    default: return 0;
    }
}

static double prior(const zc_lexicon *lex, const zc_lm *lm, uint32_t bos, zc_syllable y) {
    zc_range r=zc_lex_find(lex,&y,1,false);
    double best=0;
    for (size_t i=r.begin; i<r.end; ++i) {
        zc_entry e;
        if (!zc_lex_entry(lex,i,&e)) continue;
        uint32_t id=zc_lm_find(lm,e.surface,e.bytes);
        double p=zc_system_prob(zc_lm_uni(lm,id),zc_lm_bi(lm,bos,id));
        best=fmax(best,p*e.prw);
    }
    return best;
}

static int compare_bases(const void *a, const void *b) {
    return strcmp(((const zc_base_prior *)a)->y.text,((const zc_base_prior *)b)->y.text);
}

zc_nine *zc_nine_new(const zc_lexicon *lex, const zc_lm *lm) {
    zc_nine *n=calloc(1,sizeof(*n));
    if (!n) return NULL;
    uint32_t bos=zc_lm_find(lm,"<s>",3);
    for (unsigned i=0; i<=21; ++i) for (unsigned m=0; m<=3; ++m) for (unsigned f=0; f<=13; ++f) {
        zc_composer c={.base={i ? U'ㄅ'+i-1 : 0,m ? U'ㄧ'+m-1 : 0,f ? U'ㄚ'+f-1 : 0}};
        zc_syllable y=zc_pending(&c);
        if (!zc_legal(&y)) continue;
        zc_hypothesis h[ZC_MAX_READINGS];
        zc_expand(ZC_STANDARD,y,true,0,h);
        double *p=n->prior[i][m][f].tones;
        for (size_t j=1; j<=5; ++j) {
            p[j]=prior(lex,lm,bos,h[j-1].reading);
            p[0]=fmax(p[0],p[j]);
        }
        size_t k=n->base_count++;
        n->bases[k].y=y;
        n->bases[k].score=p[0];
        memcpy(n->bases[k].tones,p,6*sizeof(*p));
        n->prior[i][m][f].prefix=fmax(n->prior[i][m][f].prefix,p[0]);
        if (m) n->prior[i][m][0].prefix=fmax(n->prior[i][m][0].prefix,p[0]);
        if (i) n->prior[i][0][0].prefix=fmax(n->prior[i][0][0].prefix,p[0]);
    }
    qsort(n->bases,n->base_count,sizeof(*n->bases),compare_bases);
    return n;
}

typedef struct {
    zc_nine_choices choices;
    double scores[ZC_NINE_MAX];
    int tone;
    bool pending;
    const zc_group *keys;
    size_t count;
} ranked;

// 依每顆鍵內的順序走訪。同分保留原順序，截斷只作用於顯示及解碼，不限制下一鍵能接的拼法。
static void spell(const zc_nine *n, size_t at, zc_base b, zc_class last, ranked *r) {
    if (at==r->count) {
        zc_syllable y=zc_pending(&(zc_composer){.base=b});
        if (r->pending ? !zc_legal_prefix(&y) : !zc_legal(&y)) return;
        unsigned i=b.initial ? b.initial-U'ㄅ'+1 : 0;
        unsigned m=b.medial ? b.medial-U'ㄧ'+1 : 0;
        unsigned f=b.final ? b.final-U'ㄚ'+1 : 0;
        double p=r->pending ? n->prior[i][m][f].prefix : n->prior[i][m][f].tones[r->tone];
        size_t j=r->choices.count;
        if (j==ZC_NINE_MAX && p<=r->scores[j-1]) return;
        if (r->tone) {
            zc_hypothesis h[ZC_MAX_READINGS];
            zc_expand(ZC_STANDARD,y,true,0,h);
            y=h[r->tone-1].reading;
        }
        if (j==ZC_NINE_MAX) --j;
        else ++r->choices.count;
        while (j && p>r->scores[j-1]) {
            r->scores[j]=r->scores[j-1];
            r->choices.items[j]=r->choices.items[j-1];
            --j;
        }
        r->scores[j]=p;
        r->choices.items[j]=y;
        return;
    }
    const zc_group *k=r->keys+at;
    for (size_t i=0; i<k->count; ++i) {
        uint16_t sym=k->symbols[i];
        zc_class cl=zc_class_of(sym);
        if (cl<=last) continue;
        zc_base next=b;
        if (cl==ZC_INITIAL) next.initial=sym;
        else if (cl==ZC_MEDIAL) next.medial=sym;
        else if (cl==ZC_FINAL) next.final=sym;
        else continue;
        spell(n,at+1,next,cl,r);
    }
}

zc_nine_choices zc_nine_list(const zc_nine *n, bool pending, int tone) {
    if (!n) return (zc_nine_choices){0};
    return zc_spell(n,n->keys,n->count,tone,pending,false);
}

static bool press(zc_nine *n, zc_group k) {
    if (n->count==3) return false;
    n->keys[n->count++]=k;
    if (zc_nine_list(n,true,0).count) return true;
    --n->count;
    return false;
}

static bool contains(const zc_group *g, uint32_t r) {
    for (size_t i=0; i<g->count; ++i) if (g->symbols[i]==r) return true;
    return false;
}

zc_nine_choices zc_spell(const zc_nine *n, const zc_group *keys, size_t count, int tone, bool pending, bool tail) {
    ranked r={.pending=pending,.tone=tone,.keys=keys,.count=count};
    if (!count || count>3) return r.choices;
    spell(n,0,(zc_base){0},ZC_NONE,&r);
    zc_nine_choices out=r.choices;
    out.complete=out.count;
    if (!tail || count==3) return out;

    // 未完成的開頭另取前十二音。同分時依完整注音排序，與鍵組內的排列無關。
    for (size_t i=0; i<n->base_count; ++i) {
        zc_syllable y=n->bases[i].y;
        size_t bytes=strlen(y.text);
        if (bytes<=count*3) continue;
        const char *p=y.text;
        size_t j=0;
        for (; j<count; ++j) {
            uint32_t sym;
            if (!zc_next_scalar(&p,y.text+bytes,&sym) || !contains(keys+j,sym)) break;
        }
        if (j<count) continue;
        zc_syllable prefix=y;
        prefix.text[count*3]=0;
        if (zc_legal(&prefix)) continue;
        double score=n->bases[i].score;
        j=out.count-out.complete;
        while (j && (score>r.scores[j-1] || (score==r.scores[j-1] &&
                strcmp(y.text,out.items[out.complete+j-1].text)<0))) {
            if (j<ZC_NINE_MAX) {
                r.scores[j]=r.scores[j-1];
                out.items[out.complete+j]=out.items[out.complete+j-1];
            }
            --j;
        }
        if (j==ZC_NINE_MAX) continue;
        r.scores[j]=score;
        out.items[out.complete+j]=y;
        if (out.count-out.complete<ZC_NINE_MAX) ++out.count;
    }
    return out;
}

bool zc_nine_symbol(zc_session *s, const char *symbol, const char *group) {
    bool grouped=group && *group;
    const char *p=grouped ? group : symbol;
    const char *end=p+strlen(p);
    zc_group key={0};
    unsigned tones=0;
    bool handled=false;
    while (p<end) {
        uint32_t r;
        if (!zc_next_scalar(&p,end,&r)) return false;
        if (zc_class_of(r)==ZC_NONE) continue;
        int tone=tone_number(r);
        if (tone) {
            if (tones & (1u<<tone)) continue;
            tones|=1u<<tone;
            if (!grouped && s->opt.nine_segment) handled|=zc_seg_anchor(s,tone);
            else if (!grouped && zc_nine_pending(s->nine)) handled|=zc_finish_nine(s,tone);
        } else if (!contains(&key,r)) {
            key.symbols[key.count++]=(uint16_t)r;
            if (!grouped) {
                zc_group single={{(uint16_t)r},1};
                handled|=s->opt.nine_segment ? zc_seg_key(s,single) : press(s->nine,single);
            }
        }
    }
    if (!grouped) return handled;
    if ((!key.count && !tones) || (key.count && tones)) return false;

    // 前面由長按或實體鍵送入的注音，各自佔一顆單音鍵。
    zc_base b=s->comp.base;
    uint16_t slots[]={b.initial,b.medial,b.final};
    for (size_t i=0; i<3; ++i)
        if (slots[i] && s->opt.nine_segment) zc_seg_key(s,(zc_group){{slots[i]},1});
        else if (slots[i] && s->nine->count<3)
            s->nine->keys[s->nine->count++]=(zc_group){{slots[i]},1};
    zc_reset(&s->comp);
    if (key.count) return s->opt.nine_segment ? zc_seg_key(s,key) : press(s->nine,key);
    int tone=0;
    for (int i=1; i<=5; ++i) if (tones==(1u<<i)) tone=i;
    return s->opt.nine_segment ? zc_seg_anchor(s,tone) : zc_finish_nine(s,tone);
}

bool zc_fix_nine(zc_session *s, size_t at, const char *reading) {
    if (zc_nine_pending(s->nine) && at==s->cursor) {
        zc_syllable y={0};
        if (strlen(reading)!=3*s->nine->count) return false;
        strcpy(y.text,reading);
        if (!zc_legal_prefix(&y)) return false;
        const char *p=reading, *end=p+strlen(p);
        uint32_t symbols[3];
        for (size_t i=0; i<s->nine->count; ++i)
            if (!zc_next_scalar(&p,end,symbols+i) || !contains(s->nine->keys+i,symbols[i])) return false;
        for (size_t i=0; i<s->nine->count; ++i)
            s->nine->keys[i]=(zc_group){{(uint16_t)symbols[i]},1};
        return true;
    }
    if (at>=s->n) return false;
    cell *c=s->cells+at;
    for (size_t j=0; j<c->nine.count; ++j) {
        if (strcmp(c->nine.items[j].text,reading)) continue;
        zc_unlock_reading(s,at);
        c->reading=c->nine.items[j];
        c->nine.count=0;
        zc_close_menu(s);
        return true;
    }
    return false;
}

zc_syllable zc_reading_at(const zc_session *s, size_t at) {
    if (!s || at>=s->n) return (zc_syllable){0};
    const cell *c=s->cells+at;
    if (!*c->literal) return c->reading;
    // 沒有詞條時原樣留下的注音，跟一般字面文字一樣，每個字元各佔一格。
    zc_syllable literal={0};
    size_t len=strlen(c->literal);
    if (len<sizeof(literal.text)) memcpy(literal.text,c->literal,len);
    return literal;
}

zc_nine_readings zc_nine_at(const zc_session *s, size_t at) {
    zc_nine_readings result={0};
    if (!s || at>=s->n || !s->cells[at].nine.count) return result;
    const cell *c=s->cells+at;
    result.at=at;
    result.count=c->nine.count;
    for (size_t i=0; i<result.count; ++i) {
        result.readings[i]=c->nine.items[i];
        if (!strcmp(c->reading.text,result.readings[i].text)) result.current=i;
    }
    return result;
}

void zc_nine_snapshot(const zc_session *s, zc_snapshot *out) {
    if (s->opt.nine_segment) { zc_seg_snapshot(s,out); return; }
    if (zc_nine_pending(s->nine)) {
        zc_nine_choices list=zc_nine_list(s->nine,true,0);
        if (!list.count) return;
        out->nine=(zc_nine_readings){.at=s->cursor,.pending=true,.count=list.count};
        memcpy(out->nine.readings,list.items,list.count*sizeof(*list.items));
    } else if (s->cursor) out->nine=zc_nine_at(s,s->cursor-1);
}
