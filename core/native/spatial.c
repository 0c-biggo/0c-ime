#include "session_internal.h"
#include "scalar.h"
#include <math.h>

static const uint16_t tones[]={0,U'ˉ',U'ˊ',U'ˇ',U'ˋ',U'˙'};

static int tone_of(uint32_t sym) {
    for (int i=1; i<=5; ++i) if (sym==tones[i]) return i;
    return 0;
}

int zc_tone(zc_syllable y) {
    size_t n=strlen(y.text);
    if (n%3!=2) return 1;
    const char *p=y.text+n-2;
    uint32_t sym;
    return zc_next_scalar(&p,y.text+n,&sym) ? tone_of(sym) : 0;
}

zc_syllable zc_toned(zc_syllable y, int t) {
    y.text[strlen(y.text)/3*3]=0;
    if (t<=1) return y;
    zc_hypothesis h[ZC_MAX_READINGS];
    zc_expand(ZC_STANDARD,y,true,0,h);
    return h[t-1].reading;
}

static uint16_t slot(zc_base b, zc_class cl) {
    switch (cl) {
    case ZC_INITIAL: return b.initial;
    case ZC_MEDIAL: return b.medial;
    case ZC_FINAL: return b.final;
    default: return 0;
    }
}

static zc_base replace(zc_base b, zc_class cl, uint16_t r) {
    if (cl==ZC_INITIAL) b.initial=r;
    if (cl==ZC_MEDIAL) b.medial=r;
    if (cl==ZC_FINAL) b.final=r;
    return b;
}

static zc_syllable base_text(zc_base b) { return zc_pending(&(zc_composer){.base=b}); }

static zc_class first_class(zc_syllable y) {
    const char *p=y.text;
    uint32_t r;
    return zc_next_scalar(&p,y.text+strlen(p),&r) ? zc_class_of(r) : ZC_NONE;
}

bool zc_abbreviable(const zc_session *s, zc_syllable y) {
    if (!s->opt.abbreviation || strlen(y.text)!=3 || !zc_legal_prefix(&y)) return false;
    zc_class cl=first_class(y);
    return cl==ZC_INITIAL || cl==ZC_MEDIAL;
}

bool zc_run_initial(zc_syllable y, bool abbreviated) {
    return abbreviated && first_class(y)==ZC_INITIAL;
}

static bool starts_new(zc_base b, zc_class cl) {
    return b.final || (b.medial && cl<=ZC_MEDIAL) || (b.initial && cl==ZC_INITIAL);
}

bool zc_break_symbol(const zc_session *s, zc_base b, uint32_t sym) {
    zc_class cl=zc_class_of(sym);
    if (!s->opt.toneless || cl==ZC_NONE || cl==ZC_TONE) return false;
    zc_syllable cur=base_text(b);
    if (!zc_legal(&cur) && !zc_abbreviable(s,cur)) return false;
    zc_syllable next=base_text(replace(b,cl,(uint16_t)sym));
    return starts_new(b,cl) || !zc_legal_prefix(&next);
}

static void mark(zc_touch_keys *k) { if (k) k->used=true; }

static void mark_cells(cell *cells, size_t n) {
    for (size_t i=0; i<n; ++i) {
        cell *c=cells+i;
        mark(c->touch);
        if (c->width && c->unfinished && c->history) c->history->used=true;
        for (size_t j=0; j<c->merge.count; ++j) mark(c->merge.parts[j].touch);
    }
}

// 組字和可退格還原的尾段都能持有按鍵紀錄。
void zc_collect_keys(zc_session *s) {
    if (!s->touch_keys && !s->histories) return;
    mark(s->pending_keys);
    mark_cells(s->cells,s->n);
    for (size_t i=0; i<s->tail_count; ++i) {
        zc_tail *u=s->tails[i];
        mark(u->pending);
        mark_cells(u->cells,u->saved);
    }
    hsu_history **link=&s->histories;
    while (*link) {
        hsu_history *h=*link;
        if (h->used) { h->used=false; link=&h->next; }
        else { *link=h->next; zc_destroy(&h->comp); free(h); }
    }
    zc_touch_keys **p=&s->touch_keys;
    while (*p) {
        zc_touch_keys *k=*p;
        if (k->used) { k->used=false; p=&k->next; }
        else { *p=k->next; free(k); }
    }
}

void zc_touch_adopt(zc_session *s, zc_session *trial) {
    while (trial->touch_keys) {
        zc_touch_keys *k=trial->touch_keys;
        trial->touch_keys=k->next;
        k->next=s->touch_keys;
        s->touch_keys=k;
    }
}

bool zc_touch_note(zc_session *s, const zc_touch_slot *key) {
    if (!s->pending_keys) {
        if (!key->count) return true;
        zc_touch_keys *k=calloc(1,sizeof(*k));
        if (!k) return false;
        k->next=s->touch_keys;
        s->pending_keys=s->touch_keys=k;
    }
    s->pending_keys->slots[zc_class_of(key->symbol)]=*key;
    return true;
}

void zc_touch_finish(zc_session *s, cell *c) {
    c->touch=s->pending_keys;
    s->pending_keys=NULL;
}

static bool fits(const zc_session *s, zc_base b, uint16_t r) {
    if (zc_class_of(r)==ZC_TONE) return b.initial || b.medial || b.final;
    return !zc_break_symbol(s,b,r);
}

// 依原始成本穩定排序。同一注音只保留成本最低的一次。
static void add_neighbor(zc_touch_slot *k, uint16_t r, double cost) {
    size_t j=0;
    while (j<k->count && k->near[j].symbol!=r) ++j;
    if (j<k->count && k->near[j].cost<=cost) return;
    if (j==k->count) ++k->count;
    while (j && k->near[j-1].cost>cost) {
        k->near[j]=k->near[j-1];
        --j;
    }
    k->near[j]=(zc_neighbor){r,cost};
}

static void substitute(zc_touch_slot *k, uint16_t sym, double cost) {
    size_t used=0;
    for (size_t i=0; i<k->count; ++i) {
        zc_neighbor n=k->near[i];
        if (n.symbol==sym) continue;
        n.cost=fmax(0,n.cost-cost);
        k->near[used++]=n;
    }
    k->count=used;
    k->symbol=sym;
}

bool zc_touch_prepare(zc_session *s, zc_touch_slot *key, const zc_near_key *near, size_t count) {
    zc_spatial_options opt=s->opt.spatial;
    if (opt.weight<=0) return true;
    double limit=opt.max_cost>0 ? opt.max_cost : 8;
    for (size_t i=0; i<count; ++i) {
        const char *p=near[i].symbol;
        double cost=near[i].cost;
        if (!p || !isfinite(cost) || cost<0 || cost>limit) continue;
        const char *end=p+strlen(p);
        uint32_t r;
        if (zc_next_scalar(&p,end,&r) && p==end && zc_class_of(r)!=ZC_NONE)
            add_neighbor(key,(uint16_t)r,cost);
    }
    uint16_t sym=key->symbol;
    zc_class cl=zc_class_of(sym);
    zc_base b=s->comp.base;
    zc_syllable cur=base_text(b);
    if (*cur.text || cl!=ZC_TONE) {
        if (zc_legal(&cur) || !zc_break_symbol(s,b,sym) || starts_new(b,cl)) return true;
    }
    // 無法成音時比較改這一鍵與回頭改一鍵，平手優先改這一鍵。
    double best=INFINITY;
    uint16_t chosen=0;
    zc_class fix=ZC_NONE;
    for (size_t i=0; i<key->count; ++i) {
        zc_neighbor n=key->near[i];
        if (fits(s,b,n.symbol)) { best=n.cost; chosen=n.symbol; break; }
    }
    if (cl!=ZC_TONE && s->pending_keys) for (zc_class j=ZC_INITIAL; j<=ZC_FINAL; ++j) {
        zc_touch_slot *k=&s->pending_keys->slots[j];
        if (k->symbol!=slot(b,j)) continue;
        for (size_t i=0; i<k->count; ++i) {
            zc_neighbor n=k->near[i];
            if (n.cost>=best || zc_class_of(n.symbol)!=j || !fits(s,replace(b,j,n.symbol),sym)) continue;
            best=n.cost;
            chosen=n.symbol;
            fix=j;
        }
    }
    if (chosen) {
        if (opt.rejoin>0 && cl!=ZC_TONE && zc_abbreviable(s,cur)) {
            const cell *prev=s->cursor ? s->cells+s->cursor-1 : NULL;
            if (best>2 || (prev && zc_run_initial(prev->reading,prev->abbreviated))) return true;
        }
        if (fix) {
            s->comp.base=replace(b,fix,chosen);
            substitute(s->pending_keys->slots+fix,chosen,best);
        } else substitute(key,chosen,best);
    } else if (opt.missed>0 && cl!=ZC_TONE && !b.medial && !b.final) {
        zc_touch_slot med={0};
        for (uint16_t m=U'ㄧ'; m<=U'ㄩ'; ++m) {
            if (m==sym) continue;
            zc_base trial=replace(b,ZC_MEDIAL,m);
            zc_syllable prefix=base_text(trial);
            if (!zc_legal_prefix(&prefix) || !fits(s,trial,sym)) continue;
            if (!med.symbol) med.symbol=m;
            else add_neighbor(&med,m,0);
        }
        if (med.symbol) {
            s->comp.base.medial=med.symbol;
            return zc_touch_note(s,&med);
        }
    }
    return true;
}

// 保留最高機率的讀音，同分沿用音節表順序。簡拼裁掉低分後仍依輸入前端的順序列舉。
typedef struct { zc_hypothesis h; double score; size_t index; } ranked;

static void keep(ranked *list, size_t *count, size_t cap, ranked x) {
    size_t j=*count;
    if (j==cap && x.score<=list[j-1].score) return;
    if (j==cap) --j;
    else ++*count;
    while (j && list[j-1].score<x.score) {
        list[j]=list[j-1];
        --j;
    }
    list[j]=x;
}

static int by_index(const void *a, const void *b) {
    size_t i=((const ranked *)a)->index,j=((const ranked *)b)->index;
    return (i>j)-(i<j);
}

static void abbreviate(zc_session *s, size_t at, size_t end) {
    cell *c=s->cells+at;
    size_t lo=at;
    while (lo && s->cells[lo-1].abbreviated) --lo;
    double penalty=4;
    for (size_t i=lo; i<end && s->cells[i].abbreviated; ++i)
        if (!zc_legal(&s->cells[i].reading)) { penalty=1; break; }
    int tone=c->untoned ? 0 : zc_tone(c->reading);
    ranked list[64];
    size_t count=0;
    bool legal=zc_legal(&c->reading);
    for (size_t i=0; i<s->nine->base_count; ++i) {
        const zc_base_prior *p=s->nine->bases+i;
        if (memcmp(p->y.text,c->reading.text,3)) continue;
        bool typed=!p->y.text[3];
        double cost=legal && !typed ? penalty : 0;
        for (int j=1; j<=5; ++j) {
            if (tone && tone!=j) continue;
            double score=typed ? INFINITY : p->tones[j]*exp(-cost);
            keep(list,&count,64,(ranked){{zc_toned(p->y,j),cost},score,i*5+(size_t)j});
        }
    }
    qsort(list,count,sizeof(*list),by_index);
    zc_variants *v=s->variants+at;
    for (size_t i=0; i<count; ++i) v->items[i]=list[i].h;
    v->wide=v->exact=count;
    s->rows[at]=(zc_reading_row){v->items,count,true,true,{0}};
}

static void add(zc_session *s, size_t at, zc_syllable y, double cost, bool context) {
    zc_reading_row *r=s->rows+at;
    if (context && strcmp(s->cells[at].taken.text,y.text)) return;
    zc_hypothesis *items=s->variants[at].items;
    for (size_t i=0; i<r->count; ++i) if (!strcmp(items[i].reading.text,y.text)) {
        if (i>=r->corrected.begin && i<r->corrected.end) items[i].cost=fmin(items[i].cost,cost);
        return;
    }
    if (!r->corrected.end) r->corrected.begin=r->count;
    items[r->count++]=(zc_hypothesis){y,cost};
    r->corrected.end=r->count;
}

static void neighbors(zc_session *s, size_t at, bool context) {
    const cell *c=s->cells+at;
    zc_base b={0};
    const char *p=c->reading.text,*end=p+strlen(p);
    uint32_t r;
    while (p<end && zc_next_scalar(&p,end,&r)) b=replace(b,zc_class_of(r),(uint16_t)r);
    for (zc_class cl=ZC_INITIAL; cl<=ZC_TONE; ++cl) {
        const zc_touch_slot *key=c->touch->slots+cl;
        if (cl==ZC_TONE ? c->untoned : slot(b,cl)!=key->symbol) continue;
        for (size_t i=0; i<key->count; ++i) {
            zc_neighbor n=key->near[i];
            zc_class target=zc_class_of(n.symbol);
            int t=zc_tone(c->reading);
            zc_base alt=b;
            if (cl==ZC_TONE) {
                t=tone_of(n.symbol);
                if (!t) continue;
            } else {
                if (target==ZC_TONE || (target!=cl && slot(b,target))) continue;
                alt=replace(replace(b,cl,0),target,n.symbol);
            }
            zc_syllable y=base_text(alt);
            if (!zc_legal(&y)) continue;
            double cost=s->opt.spatial.weight*n.cost+s->opt.spatial.penalty;
            for (int j=1; j<=5; ++j)
                if (c->untoned || j==t) add(s,at,zc_toned(y,j),cost,context);
        }
    }
}

static void missed(zc_session *s, size_t at, bool context) {
    const cell *c=s->cells+at;
    size_t len=strlen(c->reading.text)/3*3;
    if (!len || len>=9) return;
    ranked list[ZC_MISSED];
    size_t count=0;
    int tone=c->untoned ? 0 : zc_tone(c->reading);
    for (size_t i=0; i<s->nine->base_count; ++i) {
        const zc_base_prior *p=s->nine->bases+i;
        if (strlen(p->y.text)!=len+3) continue;
        size_t j=0;
        while (j<len && !memcmp(p->y.text+j,c->reading.text+j,3)) j+=3;
        if (memcmp(p->y.text+j+3,c->reading.text+j,len-j)) continue;
        for (int k=1; k<=5; ++k) {
            if ((tone && k!=tone) || !p->tones[k]) continue;
            keep(list,&count,ZC_MISSED,(ranked){{zc_toned(p->y,k),s->opt.spatial.missed},p->tones[k],0});
        }
    }
    for (size_t i=0; i<count; ++i) add(s,at,list[i].h.reading,list[i].h.cost,context);
}

void zc_touch_expand(zc_session *s, size_t at, size_t end, bool context) {
    cell *c=s->cells+at;
    if (c->abbreviated) { abbreviate(s,at,end); return; }
    zc_reading_row *r=s->rows+at;
    if (c->merge.count) {
        r->count=r->corrected.end=s->variants[at].exact;
        for (size_t i=0; i<r->count; ++i) s->variants[at].items[i].cost=c->merge.cost;
        return;
    }
    if (s->opt.spatial.weight<=0 || *c->literal || c->nine.count) return;
    if (c->touch) neighbors(s,at,context);
    if (s->opt.spatial.missed>0 && (!at || !s->cells[at-1].abbreviated) &&
        (at+1>=end || !s->cells[at+1].abbreviated))
        missed(s,at,context || at+ZC_TOUCH_WINDOW<end);
}

const zc_hypothesis *zc_touch_match(const zc_session *s, size_t at, zc_syllable y) {
    const zc_reading_row *r=s->rows+at;
    for (size_t i=r->corrected.begin; i<r->corrected.end; ++i)
        if (!strcmp(r->items[i].reading.text,y.text)) return r->items+i;
    return NULL;
}

size_t zc_typed_at(const zc_session *s, size_t at, zc_syllable out[3]) {
    if (!s || !out || at>=s->n) return 0;
    const zc_merge *m=&s->cells[at].merge;
    if (!m->count) { out[0]=zc_reading_at(s,at); return 1; }
    for (size_t j=0; j<m->count; ++j) out[j]=m->parts[j].reading;
    return m->count;
}
