#include "fuzzy.h"
#include "repeat.h"
#include <stdlib.h>

bool zc_original(const zc_variants *v, zc_syllable y) {
    for (size_t i=0; i<v->exact; ++i)
        if (!strcmp(v->items[i].reading.text,y.text)) return true;
    return false;
}

static bool unreadable(const zc_decoder *d, const zc_variants *v) {
    for (size_t j=0; j<v->exact; ++j) {
        matches it=zc_matches(d,&v->items[j].reading,1);
        zc_entry e;
        if (zc_next(d,&it,&e)) return false;
    }
    return true;
}

static zc_decode_status search(zc_decoder *d, zc_reading_row *rows, const zc_variants *v,
                               size_t n, size_t lo, size_t hi, bool final, zc_path *out) {
    for (size_t i=0; i<n; ++i) {
        bool allow=v[i].required || (final ? v[i].selected : lo<=i && i<hi);
        rows[i].count=allow ? v[i].wide : v[i].exact;
    }
    return zc_decode_lattice(d,rows,n,NULL,8,ZC_MAX_NEAR_COST,true,out);
}

// 計算區塊內自願改音的音節數。一次同換聲母和韻母仍算一個位置。
static size_t swaps(const zc_decoder *d, const zc_variants *v, const zc_segment *path,
                    size_t count, size_t lo, size_t hi) {
    size_t changed=0;
    for (size_t i=0; i<count; ++i) {
        zc_segment g=path[i];
        for (size_t j=g.start; j<g.end; ++j) {
            if (j<lo || j>=hi || v[j].required) continue;
            zc_syllable y;
            if (zc_personal_reading(d->personal,g.reading_index,j-g.start,&y) &&
                !zc_original(v+j,y)) ++changed;
        }
    }
    return changed;
}

static bool same(zc_segment a, zc_segment b) {
    return a.start==b.start && a.end==b.end && zc_same(a.entry,b.entry);
}

// 只替換通過門檻的範圍。若重新切詞跨越區塊邊界，整段回到基準路徑。
static bool splice(const zc_variants *v, size_t n, const zc_path *base,
                   const zc_path *final, zc_segment *dest, size_t *used) {
    size_t a=0,b=0;
    *used=0;
    for (size_t i=0; i<n;) {
        bool pick=v[i].selected || v[i].required;
        while (a<base->count && base->segments[a].end<=i) ++a;
        while (b<final->count && final->segments[b].end<=i) ++b;
        if (a==base->count || b==final->count) return false;
        zc_segment g=pick ? final->segments[b] : base->segments[a];
        if (g.start!=i) return false;
        for (; i<g.end; ++i)
            if ((v[i].selected || v[i].required)!=pick) return false;
        dest[(*used)++]=g;
    }
    return true;
}

static bool same_path(zc_path a, zc_path b) {
    if (a.count!=b.count) return false;
    for (size_t i=0; i<a.count; ++i) if (!same(a.segments[i],b.segments[i])) return false;
    return true;
}

static bool neural_changed(const zc_path *stat, const zc_path *base, size_t start, size_t end) {
    if (!stat) return false;
    size_t j=0;
    for (size_t i=start; i<end; ++i) {
        zc_segment g=base->segments[i];
        while (j<stat->count && stat->segments[j].start<g.start) ++j;
        if (j==stat->count || !same(g,stat->segments[j])) return true;
    }
    return false;
}

zc_decode_status zc_auto_path(zc_decoder *d, zc_reading_row *rows, zc_variants *v, size_t n,
                              const zc_auto_policy *policy, const zc_path *stat, zc_path *out) {
    static const zc_auto_policy defaults={6,3,1,0};
    if (!policy) policy=&defaults;
    zc_path base=*out,wide;
    zc_decode_status status=ZC_DECODE_OK;
    if (stat) base.score=stat->score;
    if (!base.count) {
        // 先補原音沒有單字的位置。這部分的分數不能用來替其他位置跨過門檻。
        for (size_t i=0; i<n; ++i)
            v[i].required=v[i].wide>v[i].exact && unreadable(d,v+i);
        status=search(d,rows,v,n,0,0,false,&base);
    }
    if (status!=ZC_DECODE_OK) return status;
    if (n>SIZE_MAX/2/sizeof(zc_segment)) return ZC_DECODE_NO_MEMORY;
    zc_segment *saved=malloc(2*n*sizeof(*saved));
    if (!saved) return ZC_DECODE_NO_MEMORY;
    memcpy(saved,base.segments,base.count*sizeof(*saved));
    base.segments=saved;
    status=search(d,rows,v,n,0,n,false,&wide);
    if (status==ZC_NO_PATH) goto fallback;
    if (status!=ZC_DECODE_OK) goto done;
    memcpy(saved+n,wide.segments,wide.count*sizeof(*saved));
    wide.segments=saved+n;
    bool any=false;
    // 兩條路徑下一個共同切詞點就是一個可獨立比較的區塊。
    for (size_t i=0,j=0; i<base.count && j<wide.count;) {
        if (same(saved[i],wide.segments[j])) { ++i; ++j; continue; }
        size_t lo=saved[i].start, hi, first=j, shown=i;
        for (;;) {
            size_t a=saved[i].end,b=wide.segments[j].end;
            if (a<=b) ++i;
            if (b<=a) ++j;
            if (a==b) { hi=a; break; }
        }
        bool locked=false;
        for (size_t k=lo; k<hi; ++k) locked |= d->locks[k].bytes!=0;
        if (locked || !swaps(d,v,wide.segments+first,j-first,lo,hi)) continue;
        zc_path trial;
        status=search(d,rows,v,n,lo,hi,false,&trial);
        if (status==ZC_NO_PATH) continue;
        if (status!=ZC_DECODE_OK) goto done;
        size_t changed=swaps(d,v,trial.segments,trial.count,lo,hi);
        if (!changed || same_path(trial,base)) continue;
        double threshold=policy->margin+(hi-lo==1 ? policy->short_extra : 0)+policy->per_extra*(changed-1);
        if (policy->neural_extra && neural_changed(stat,&base,shown,i))
            threshold+=policy->neural_extra;
        if (trial.score-base.score<threshold) continue;
        for (size_t k=lo; k<hi; ++k) {
            v[k].selected=true;
            v[k].gain=trial.score-base.score;
            v[k].threshold=threshold;
        }
        any=true;
    }
    if (any) {
        zc_path final;
        status=search(d,rows,v,n,0,0,true,&final);
        if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) goto done;
        size_t used;
        if (status==ZC_DECODE_OK && splice(v,n,&base,&final,saved+n,&used)) {
            memcpy(d->path,saved+n,used*sizeof(*saved));
            *out=(zc_path){.segments=d->path,.count=used};
            goto done;
        }
    }
fallback:
    for (size_t k=0; k<n; ++k) v[k].selected=false;
    memcpy(d->path,saved,base.count*sizeof(*saved));
    *out=(zc_path){.segments=d->path,.count=base.count};
    status=ZC_DECODE_OK;
done:
    free(saved);
    return status;
}
