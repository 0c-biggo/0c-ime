#include "repeat.h"
#include <math.h>

void zc_repeat_free(zc_repeat *r) {
    free(r->first.arcs);
    free(r->second.arcs);
    free(r->words.arcs);
}

static bool joins(zc_entry w, zc_entry a, zc_entry b) {
    return w.bytes==a.bytes+b.bytes && !memcmp(w.surface,a.surface,a.bytes) &&
           !memcmp(w.surface+a.bytes,b.surface,b.bytes);
}

static bool known(const zc_repeat *r, zc_entry a, zc_entry b, bool corrections) {
    for (size_t i=0; i<r->words.count; ++i) {
        zc_entry e=r->words.arcs[i].entry;
        if ((corrections || !e.correction) && joins(e,a,b)) return true;
    }
    return false;
}

static bool collect(zc_repeat *r, const zc_decoder *d, const zc_syllable *input,
                    size_t at, bool second) {
    zc_walk w;
    zc_walk_init(&w,d,at,r->end ? r->end : at+(second ? 1 : 2));
    if (r->end && w.limit>(second ? 1u : 2u)) w.limit=second ? 1 : 2;
    matches it;
    while (zc_walk_next(&w,d,input,&it)) {
        if (r->end && (w.pos[1]!=(second ? r->end : r->mid) ||
                       (w.depth==2 && w.pos[2]!=r->end))) continue;
        zc_entry e;
        while (zc_next(d,&it,&e)) {
            if (!zc_allowed(d,at,e.length,e)) continue;
            zc_repeat_list *list=e.length==2 ? &r->words : second ? &r->second : &r->first;
            zc_repeat_arc *buf=zc_search_grow(d,list->arcs,&list->capacity,list->count+1,sizeof(*buf));
            if (!buf) return false;
            list->arcs=buf;
            uint32_t id=zc_lm_find(d->lm,e.surface,e.bytes);
            double cost=w.costs[e.length], uni=zc_prior(d,e,id);
            double prior=zc_score_log(uni*e.prw)-cost;
            buf[list->count++]=(zc_repeat_arc){e,id,cost,uni,prior};
            if (e.length==2 && !e.correction && prior>r->word) r->word=prior;
        }
    }
    return true;
}

static double single_prior(const zc_repeat_list *list, zc_entry word) {
    double best=-INFINITY;
    for (size_t i=0; i<list->count; ++i) {
        const zc_repeat_arc *a=list->arcs+i;
        if (!a->entry.correction && zc_same(a->entry,word) && a->prior>best) best=a->prior;
    }
    return best;
}

// 先算詞庫詞與同字面拆成兩個單字的最高分，再找足以勝出的其他組合。
// 只要有一個不是 XX 本身的非詞組合勝出，壓低 XX 就無法讓詞庫詞勝出。
static void contest(zc_repeat *r, const zc_decoder *d, const zc_syllable *input, size_t at) {
    r->ready=true;
    r->word=-INFINITY;
    if (!collect(r,d,input,at,false)) { r->failed=true; return; }
    if (r->word==-INFINITY) return;
    if (!collect(r,d,input,r->mid ? r->mid : at+1,true)) { r->failed=true; return; }
    double lexical=r->word;
    for (unsigned pass=0; pass<2; ++pass) {
        for (size_t i=0; i<r->first.count; ++i) {
            zc_repeat_arc a=r->first.arcs[i];
            if (a.entry.correction || a.prior<lexical) continue;
            for (size_t j=0; j<r->second.count; ++j) {
                zc_repeat_arc b=r->second.arcs[j];
                if (b.entry.correction) continue;
                double bi=zc_lm_bi(d->lm,a.id,b.id);
                double score=a.prior+zc_score_log(zc_model_prob(d->personal,b.uni,bi)*b.entry.prw)-b.cost;
                if (score<lexical) continue;
                bool word=known(r,a.entry,b.entry,false);
                if (!pass) {
                    if (word) lexical=score;
                } else if (!word) {
                    if (!zc_same(a.entry,b.entry) ||
                        (r->alternatives && !zc_same(r->competitor,a.entry))) {
                        r->alternatives=2;
                        return;
                    }
                    r->competitor=a.entry;
                    r->alternatives=1;
                }
            }
        }
    }
}

double zc_cap_repeat(zc_repeat *r, zc_decoder *d, const zc_syllable *input,
                     size_t at, const state *prev, zc_entry display, double score, bool *capped) {
    zc_entry x=display;
    bool split=display.length==1;
    if (split) {
        if (prev->seg.entry.length!=1 || !zc_same(prev->seg.entry,display)) return score;
    } else {
        x=zc_slice(display,0,1);
        if (!joins(display,x,x)) return score;
    }
    if (zc_observed(d->personal,x,x)) return score;
    if (!r->ready) contest(r,d,input,at);
    if (r->failed || r->word==-INFINITY || r->alternatives>1 ||
        (r->alternatives && !zc_same(r->competitor,x)) || known(r,x,x,true)) return score;

    uint32_t id=zc_lm_find(d->lm,x.surface,x.bytes);
    double uni=zc_prior(d,x,id), bi=zc_lm_bi(d->lm,id,id);
    double prob=zc_model_prob(d->personal,uni,bi);
    const double margin=1;
    double assoc=uni>0 ? zc_score_log(prob/uni) : INFINITY;
    double x1=single_prior(&r->first,x), x2=single_prior(&r->second,x);
    double limit=-INFINITY;
    bool common=false, lexical=false;
    for (size_t i=0; i<r->words.count; ++i) {
        zc_repeat_arc w=r->words.arcs[i];
        if (w.entry.correction) continue;
        double a=single_prior(&r->first,zc_slice(w.entry,0,1));
        double b=single_prior(&r->second,zc_slice(w.entry,1,2));
        if (a>=x1-margin && b>=x2-margin) {
            common=true;
            if (w.prior-a-b>=assoc+margin) lexical=true;
        }
        if (!split) {
            double arc=zc_arc_log(d,at,prev->id,prev->seg.entry,w.entry,w.uni,
                                  zc_lm_bi(d->lm,prev->id,w.id),zc_score_log(w.entry.prw),w.cost);
            if (arc>limit) limit=arc;
        }
    }
    if (split) {
        double unit=0;
        for (size_t i=0; i<r->first.count; ++i) {
            zc_repeat_arc a=r->first.arcs[i];
            if (zc_same(a.entry,x)) unit=fmax(unit,a.uni*a.entry.prw*exp(-a.cost));
        }
        if (!unit) return score;
        limit=r->word-margin-zc_score_log(unit);
    } else {
        if (limit==-INFINITY) return score;
        limit-=margin;
    }
    // 即使原分數已低於上限，明顯較強的成詞證據仍須阻止神經選字換回非詞疊字。
    if (score<=limit) {
        *capped=lexical;
        return score;
    }
    if (split && !common && bi>0) {
        double floor=score+zc_score_log(fmin(1,zc_mu(d->personal)*bi/prob));
        if (floor>=limit) return floor;
    }
    *capped=true;
    return limit;
}
