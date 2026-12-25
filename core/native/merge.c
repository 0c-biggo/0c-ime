#include "session_internal.h"
#include "scalar.h"
#include <math.h>

enum { TRIALS=6, MAX_KEYS=3*4 };
typedef struct {
    size_t at, width;
    zc_syllable reading;
    bool untoned;
    double cost, score;
} candidate;
typedef struct { candidate items[TRIALS]; size_t count; } trials;

bool zc_merging(const zc_session *s) {
    zc_spatial_options opt=s->opt.spatial;
    return opt.weight>0 && (opt.swap>0 || opt.repeat>0 || opt.rejoin>0);
}

static zc_typed typed(const cell *c) {
    return (zc_typed){c->reading,c->untoned,c->abbreviated,c->touch};
}

static cell restore(zc_typed p) {
    return (cell){.reading=p.reading,.untoned=p.untoned,.abbreviated=p.abbreviated,.touch=p.touch};
}

bool zc_merge_backspace(zc_session *s) {
    if (!s->cursor) return false;
    zc_merge m=s->cells[s->cursor-1].merge;
    if (!m.count) return false;
    zc_erase_cell(s,s->cursor-1);
    for (size_t i=0; i+1<m.count; ++i) zc_insert_cell(s,restore(m.parts[i]));
    return true;
}

static size_t symbols(zc_typed p, uint16_t *out) {
    static const uint16_t tones[]={0,U'ˉ',U'ˊ',U'ˇ',U'ˋ',U'˙'};
    zc_syllable y=zc_toned(p.reading,0);
    if (!p.untoned && !p.abbreviated && !zc_legal(&y)) return 0;
    const char *q=y.text,*end=q+strlen(q);
    size_t n=0;
    uint32_t r;
    while (q<end && zc_next_scalar(&q,end,&r)) {
        if (n==3 || zc_class_of(r)==ZC_NONE) return 0;
        out[n++]=(uint16_t)r;
    }
    if (!p.untoned) out[n++]=tones[zc_tone(p.reading)];
    return n;
}

// 只讓嚴格依聲母、介音、韻母、聲調順序且詞庫有單字的音節參加比較。
static void propose(const zc_session *s, trials *set, size_t at, size_t width,
                    const uint16_t *keys, size_t n, double cost) {
    if (n>4 || (set->count==TRIALS && cost>=set->items[TRIALS-1].cost)) return;
    zc_class last=ZC_NONE;
    zc_composer comp={0};
    zc_syllable y={0};
    for (size_t i=0; i<n; ++i) {
        zc_class cl=zc_class_of(keys[i]);
        if (cl<=last) return;
        last=cl;
        zc_step step=zc_symbol(&comp,keys[i]);
        if (step.status==ZC_COMPLETE) y=step.done;
    }
    bool untoned=last!=ZC_TONE;
    if (untoned) y=zc_pending(&comp);
    if (!zc_legal(&y)) return;
    zc_syllable b=zc_toned(y,0);
    size_t i=0;
    while (i<s->nine->base_count && strcmp(s->nine->bases[i].y.text,b.text)) ++i;
    if (i==s->nine->base_count || !s->nine->bases[i].tones[untoned ? 0 : zc_tone(y)]) return;
    size_t j=0;
    while (j<set->count) {
        candidate c=set->items[j];
        if (c.at==at && c.width==width && c.untoned==untoned && !strcmp(c.reading.text,y.text)) {
            if (c.cost<=cost) return;
            break;
        }
        ++j;
    }
    if (j==TRIALS) --j;
    else if (j==set->count) ++set->count;
    while (j && set->items[j-1].cost>cost) {
        set->items[j]=set->items[j-1];
        --j;
    }
    set->items[j]=(candidate){at,width,y,untoned,cost,0};
}

static void enumerate(zc_session *s, size_t start, const zc_typed *plain, size_t count,
                      bool pending, trials *set) {
    bool initial[ZC_TOUCH_WINDOW+2]={0}, single[ZC_TOUCH_WINDOW+2]={0};
    single[0]=!start;
    uint16_t keys[MAX_KEYS];
    if (start && !*s->cells[start-1].literal) {
        zc_typed p=typed(s->cells+start-1);
        initial[0]=zc_run_initial(p.reading,p.abbreviated);
        single[0]=symbols(p,keys)==1;
    }
    for (size_t i=0; i<count; ++i) {
        initial[i+1]=zc_run_initial(plain[i].reading,plain[i].abbreviated);
        single[i+1]=symbols(plain[i],keys)==1;
    }
    initial[count+1]=pending && plain[count-1].untoned;
    single[count+1]=pending;

    zc_spatial_options opt=s->opt.spatial;
    for (size_t k=0; k+1<count; ++k) for (size_t w=2; w<=3 && k+w<=count; ++w) {
        bool run=false, one=true, repeated=true;
        for (size_t i=k; i<=k+w; ++i) {
            run|=initial[i] && initial[i+1];
            one&=single[i] && single[i+1];
        }
        if (run) continue;
        const zc_touch_slot *near[MAX_KEYS]={0};
        size_t n=0;
        for (size_t i=k; i<k+w; ++i) {
            zc_typed p=plain[i];
            repeated&=p.untoned==plain[k].untoned && p.abbreviated==plain[k].abbreviated &&
                      !strcmp(p.reading.text,plain[k].reading.text);
            size_t len=symbols(p,keys+n);
            if (!len) { n=0; break; }
            if (p.touch) for (size_t j=n; j<n+len; ++j) {
                zc_class cl=zc_class_of(keys[j]);
                const zc_touch_slot *key=p.touch->slots+cl;
                if (cl!=ZC_TONE && key->symbol==keys[j]) near[j]=key;
            }
            n+=len;
        }
        if (!n || n>5) continue;
        uint16_t alt[MAX_KEYS];
        if (opt.swap>0) for (size_t i=1; i<n; ++i) {
            if (keys[i]==keys[i-1]) continue;
            memcpy(alt,keys,n*sizeof(*alt));
            alt[i-1]=keys[i];
            alt[i]=keys[i-1];
            propose(s,set,k,w,alt,n,opt.swap);
        }
        if (opt.repeat>0 && !repeated) for (size_t i=1; i<n; ++i) {
            if (keys[i]!=keys[i-1]) continue;
            memcpy(alt,keys,i*sizeof(*alt));
            memcpy(alt+i,keys+i+1,(n-i-1)*sizeof(*alt));
            propose(s,set,k,w,alt,n-1,opt.repeat);
        }
        if (opt.rejoin>0 && !one) for (size_t i=0; i<n; ++i) {
            if (!near[i]) continue;
            memcpy(alt,keys,n*sizeof(*alt));
            for (size_t j=0; j<near[i]->count; ++j) {
                zc_neighbor alt_key=near[i]->near[j];
                if (zc_class_of(alt_key.symbol)==ZC_TONE) continue;
                alt[i]=alt_key.symbol;
                propose(s,set,k,w,alt,n,opt.weight*alt_key.cost+opt.rejoin);
            }
        }
    }
}

static size_t materialize(cell *out, const zc_typed *plain, size_t count, const trials *set) {
    size_t n=0;
    for (size_t i=0; i<count;) {
        size_t j=0;
        while (j<set->count && set->items[j].at!=i) ++j;
        if (j==set->count) { out[n++]=restore(plain[i++]); continue; }
        candidate c=set->items[j];
        cell *x=out+n++;
        *x=(cell){.reading=c.reading,.untoned=c.untoned,.merge={.cost=c.cost,.count=c.width}};
        memcpy(x->merge.parts,plain+i,c.width*sizeof(*plain));
        i+=c.width;
    }
    return n;
}

// 暫借最後五個音節，所有試算用同一組左文及鎖定。只在最後寫回勝出的切法。
static bool score(zc_session *s, size_t a, size_t start, const zc_typed *plain,
                  size_t count, const trials *set, double *value) {
    size_t end=start+materialize(s->cells+start,plain,count,set);
    size_t old=s->n;
    s->n=end;
    zc_layout_rows(s,a,end,0,0,0,true);
    s->n=old;
    zc_path path;
    s->d->locks=s->locks+a;
    zc_document_scoring(s,a);
    zc_decode_status st=zc_decode_lattice(s->d,s->rows+a,end-a,NULL,8,0,true,&path);
    s->d->document_weight=0;
    s->d->locks=NULL;
    *value=path.score;
    return st==ZC_DECODE_OK || st==ZC_NO_PATH;
}

// 原本的音節依序分組，分組寬度相同便使用相同的原始按鍵。
static bool same_tail(const cell *a, const cell *b, size_t count) {
    for (size_t i=0; i<count; ++i)
        if (a[i].merge.count!=b[i].merge.count || a[i].merge.cost!=b[i].merge.cost ||
            a[i].untoned!=b[i].untoned || a[i].abbreviated!=b[i].abbreviated ||
            strcmp(a[i].reading.text,b[i].reading.text)) return false;
    return true;
}

bool zc_remerge(zc_session *s) {
    // refresh_pick 依選詞前的格子接回畫面，重算期間格數不能變。鎖定的詞會影響後面要不要合併，留到下一次重算再決定。
    if (s->picking) { s->merge_dirty=true; return true; }
    if (!zc_merging(s) || !s->n || s->cursor!=s->n || s->options) return true;
    zc_base b=s->comp.base;
    bool pending=b.initial && !b.medial && !b.final;
    if (!s->merge_dirty && pending==s->pending_initial && !s->dirty) return true;
    s->merge_dirty=false;
    s->pending_initial=pending;
    size_t start=s->n,count=0;
    while (start) {
        const cell *c=s->cells+start-1;
        if (*c->literal || *c->fixed || *c->keys || *c->literal_key || c->nine.count || c->seg.count) break;
        size_t width=c->merge.count ? c->merge.count : 1;
        if (count+width>ZC_TOUCH_WINDOW) break;
        count+=width;
        --start;
    }
    if (count<2) return true;
    zc_typed plain[ZC_TOUCH_WINDOW];
    size_t n=0;
    for (size_t i=start; i<s->n; ++i) {
        const cell *c=s->cells+i;
        if (!c->merge.count) plain[n++]=typed(c);
        for (size_t j=0; j<c->merge.count; ++j) plain[n++]=c->merge.parts[j];
    }
    trials set={0},good={0},chosen={0};
    enumerate(s,start,plain,count,pending,&set);
    if (!set.count && s->n-start==count) return true;
    cell saved[ZC_TOUCH_WINDOW];
    size_t old=s->n-start;
    memcpy(saved,s->cells+start,old*sizeof(*saved));
    size_t a=start;
    while (a && !*s->cells[a-1].literal) --a;
    for (size_t i=a; i<start+count; ++i) {
        s->locks[i]=i<start ? text(s->cells[i].fixed) : (zc_entry){0};
        if (i<start) s->locks[i].length=(uint8_t)s->cells[i].span;
    }
    double best;
    if (set.count && !score(s,a,start,plain,count,&chosen,&best)) goto fail;
    for (size_t i=0; i<set.count; ++i) {
        candidate c=set.items[i];
        trials one={.count=1,.items={c}};
        if (!score(s,a,start,plain,count,&one,&c.score)) goto fail;
        if (c.score<=best) continue;
        size_t j=good.count++;
        while (j && good.items[j-1].score<c.score) {
            good.items[j]=good.items[j-1];
            --j;
        }
        good.items[j]=c;
    }
    for (size_t i=0; i<good.count; ++i) {
        candidate c=good.items[i];
        bool overlap=false;
        for (size_t j=0; j<chosen.count; ++j) {
            candidate x=chosen.items[j];
            overlap|=c.at<x.at+x.width && x.at<c.at+c.width;
        }
        if (overlap) continue;
        chosen.items[chosen.count++]=c;
        double sc=c.score;
        if (chosen.count>1 && !score(s,a,start,plain,count,&chosen,&sc)) goto fail;
        if (sc>best) best=sc;
        else --chosen.count;
    }
    size_t width=materialize(s->cells+start,plain,count,&chosen);
    if (width==old && same_tail(saved,s->cells+start,old)) {
        // 試算沒改變切法時，保留既有的選字、拒絕及已採用的修正。
        memcpy(s->cells+start,saved,old*sizeof(*saved));
    } else {
        s->n=s->cursor=start+width;
        s->dirty=true;
    }
    return true;
fail:
    memcpy(s->cells+start,saved,old*sizeof(*saved));
    return false;
}
