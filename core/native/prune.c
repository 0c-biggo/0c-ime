#include "search.h"
#include "repeat.h"
#include <math.h>

zc_prune_policy zc_default_prune_policy(void) {
    return (zc_prune_policy){0.003,1.05,0.05,200000,60000,30000};
}

typedef struct {
    node *item;
    double strength;
    bool remove, risky;
} weak;

static int compare(const void *a, const void *b) {
    const weak *x = a, *y = b;
    if (x->risky != y->risky) return x->risky ? 1 : -1;
    if (x->strength != y->strength) return x->strength > y->strength ? 1 : -1;
    return strcmp(x->item->key,y->item->key);
}

static double prior(const zc_personal *p, const zc_lm *lm, zc_entry left, zc_entry w) {
    uint32_t a = zc_lm_find(lm,left.surface,left.bytes), b = zc_lm_find(lm,w.surface,w.bytes);
    double u = (number(wordval(p,UNI,w))+10000*zc_lm_uni(lm,b))/(10000+number(get(p,TOTAL,"")));
    double k = zc_kappa(p,left);
    return k*zc_model_prob(p,u,zc_lm_bi(lm,a,b));
}

// 比較雙方詞對計數各自保留或移除的分數區間。所有判斷都在刪第一筆前完成。
static bool safe(const zc_personal *p, const zc_lm *lm, const weak *x, double margin) {
    const char *k = x->item->key, *tab = strchr(k,'\t');
    zc_entry left = {.surface=k,.bytes=(size_t)(tab-k)}, word = text(tab+1), e;
    zc_decoder d = {.lex=p->lex,.personal=p,.lm=lm};
    double base = prior(p,lm,left,word);
    for (size_t i = zc_lex_first_surface(p->lex,word); zc_lex_by_surface(p->lex,i,&e); ++i) {
        if (!zc_same(e,word)) break;
        if (e.correction) continue;
        zc_syllable s[UINT8_MAX];
        for (size_t j = 0; j < e.length; ++j) zc_lex_reading(p->lex,e.index,j,s+j);
        matches it = zc_matches(&d,s,e.length);
        zc_entry other;
        double weight = 0;
        while (zc_next(&d,&it,&other))
            if (!other.correction && zc_same(other,word)) weight = fmax(weight,other.prw);
        double lo = base*weight, hi = (base+x->strength)*weight;
        it = zc_matches(&d,s,e.length);
        while (zc_next(&d,&it,&other)) {
            if (other.correction || zc_same(other,word)) continue;
            double b = prior(p,lm,left,other), count = number(lookup(p,BI,left,other));
            if (!(lo > (b+count)*other.prw*margin || hi*margin < b*other.prw)) return false;
        }
    }
    return true;
}

static bool mark_words(const zc_personal *p, zc_personal *marks) {
    for (node *x = p->fields[PHRASES].head; x; x = x->next)
        setint(marks,UNI,x->key,1);
    for (node *x = p->fields[READINGS].head; x; x = x->next) {
        size_t len = strcspn(x->key,"\t");
        char *w = malloc(len+1);
        if (!w) return false;
        memcpy(w,x->key,len);
        w[len] = 0;
        setint(marks,UNI,w,1);
        free(w);
    }
    for (node *x = p->fields[PICKED].head; x; x = x->next)
        for (size_t i = 0; i < x->v->n; i += strlen(x->v->data+i)+1)
            setint(marks,UNI,x->v->data+i,1);
    for (node *x = p->fields[CORRECTIONS].head; x; x = x->next)
        setint(marks,UNI,((const correction *)x->v->data)->word,1);
    return !marks->failed;
}

static bool prune_table(zc_personal *p, const zc_lm *lm, zc_personal *marks,
                        zc_prune_policy policy, field f, size_t *removed) {
    size_t total = p->fields[f].used;
    if (!total) return true;
    size_t limit = f == BI ? policy.max_pairs : f == PAIR_EV ? policy.max_evidence : policy.max_word;
    weak *xs = calloc(total,sizeof(*xs));
    if (!xs) return false;
    size_t n = 0, kept = total;
    // 後段放一定要清的項目。前段只有超過容量時才需要排序。
    for (node *x = p->fields[f].head; x; x = x->next) {
        const char *k = x->key;
        if ((f == UNI || f == WORD_EV) && get(marks,UNI,k)) continue;
        if ((f == BI || f == PAIR_EV) && get(p,PHRASES,strchr(k,'\t')+1)) continue;
        if (f == SEEN && get(p,PHRASES,k)) { --kept; continue; }
        double value;
        bool remove;
        if (f == BI || f == UNI) {
            value = number(x->v);
            double base;
            if (f == BI) {
                const char *tab = strchr(k,'\t');
                zc_entry left = {.surface=k,.bytes=(size_t)(tab-k)};
                base = prior(p,lm,left,text(tab+1));
            } else base = 10000*zc_lm_uni(lm,zc_lm_find(lm,k,strlen(k)));
            remove = value <= policy.share*base;
        } else {
            const blob *v = f == SEEN ? get(p,WORD_EV,k) : x->v;
            evidence e = decayed(usage(v),p->now);
            value = e.recent+e.lasting;
            remove = f == SEEN ? !v : value < (f == ZHUYIN_KEYS ? 0.05 : policy.evidence);
        }
        if (remove) { --kept; ++*removed; }
        xs[remove ? total-*removed : n++] = (weak){x,value,remove,false};
    }
    if (limit && kept > limit && n) {
        if (f == BI)
            for (size_t i = 0; i < n; ++i) xs[i].risky = !safe(p,lm,xs+i,policy.margin);
        qsort(xs,n,sizeof(*xs),compare);
        for (size_t i = 0; i < n && i < kept-limit; ++i) {
            xs[i].remove = true;
            ++*removed;
        }
    }
    for (size_t i = 0; i < total && !p->failed; ++i) {
        if (!xs[i].item) continue;
        const char *k = xs[i].item->key;
        if (!xs[i].remove) continue;
        if (f == BI) {
            size_t len = strcspn(k,"\t");
            char *left = malloc(len+1);
            if (!left) { free(xs); return false; }
            memcpy(left,k,len);
            left[len] = 0;
            addnum(p,CTX,left,-xs[i].strength);
            drop(p,BI_RD,k);
            free(left);
        } else if (f == UNI) {
            addnum(p,TOTAL,"",-xs[i].strength);
            drop(p,UNI_RD,k);
        }
        drop(p,f,k);
    }
    free(xs);
    return !p->failed;
}

static bool sweep(zc_personal *p, const zc_lm *lm, zc_personal *marks, zc_prune_policy q,
                  zc_prune_stats *st) {
    if (!mark_words(p,marks) || !prune_table(p,lm,marks,q,BI,&st->bi)) return false;
    for (node *x = p->fields[BI].head; x; x = x->next) {
        if (!x->v) continue;
        size_t n = strcspn(x->key,"\t");
        char *left = malloc(n+1);
        if (!left) return false;
        memcpy(left,x->key,n);
        left[n] = 0;
        setint(marks,CTX,left,1);
        free(left);
    }
    if (marks->failed) return false;
    for (node *x = p->fields[CTX].head; x; x = x->next)
        if (!get(marks,CTX,x->key)) { drop(p,CTX,x->key); ++st->context; }
    if (!prune_table(p,lm,marks,q,UNI,&st->uni)) return false;
    if (p->fields[UNI].used == st->uni || number(get(p,TOTAL,"")) < 0) setnum(p,TOTAL,"",0);
    for (node *x = p->fields[USES].head; x; x = x->next)
        if (!get(p,UNI,x->key) && !get(marks,UNI,x->key)) { drop(p,USES,x->key); ++st->uses; }
    return prune_table(p,lm,marks,q,PAIR_EV,&st->pair_evidence) &&
           prune_table(p,lm,marks,q,WORD_EV,&st->word_evidence) &&
           prune_table(p,lm,marks,q,CONFIRMED,&st->confirmed) &&
           prune_table(p,lm,marks,q,ZHUYIN_KEYS,&st->zhuyin_keys) &&
           prune_table(p,lm,marks,q,SEEN,&st->seen);
}

bool zc_personal_prune(zc_personal *p, const zc_lm *lm, const zc_prune_policy *policy,
                       bool if_due, zc_prune_stats *stats) {
    if (stats) *stats = (zc_prune_stats){0};
    if (!p || !lm) return false;
    int64_t day = p->now/DAY+1;
    if (if_due && p->pruned_day == day) return true;
    zc_personal *marks = zc_personal_new(p->lex);
    if (!marks) return false;
    zc_prune_stats st = {.ran=true};
    p->writing = true;
    if (!sweep(p,lm,marks,policy ? *policy : zc_default_prune_policy(),&st)) p->failed = true;
    zc_personal_free(marks);
    if (!finish(p,p->serial,NULL)) return false;
    if (if_due) p->pruned_day = day;
    if (stats) *stats = st;
    return true;
}
