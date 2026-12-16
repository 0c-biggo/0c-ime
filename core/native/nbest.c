// 只合併前詞相同且整段顯示文字相同的路徑。候選順序對應 core/decode.NBest。
#include "neural.h"
#include "repeat.h"
#include "scalar.h"
#include <math.h>

// 已展開的列不再移動，後續路徑只需保留回溯指標。
typedef struct trail {
    const struct trail *prev;
    zc_segment seg;
    double score;
    bool capped;
    size_t bytes;
    char text[4*ZC_SEQ_MAX+1];
} trail;

typedef struct { trail *items; size_t count; } group;
typedef struct { group *groups; size_t capacity; } position;
typedef struct {
    zc_entry word;
    size_t target;
    uint32_t id;
    double uni, weight, cost;
} arc;

typedef struct {
    zc_decoder *d;
    size_t k, at;
    position *pos;
    arc *arcs;
    size_t used, capacity;
    group result;
    const zc_reading_row *tail;
    zc_state_order order;
    const char *const *target; // 僅限獨立的目標診斷，不影響詞池與疊字評分
} search;

// 超過神經模型輸入窗的文字不截斷。沿回溯指標從末端比對，詞界不同也能去重。
static bool same_display(const trail *a, const trail *b) {
    if (a->bytes!=b->bytes) return false;
    if (a->bytes<sizeof(a->text)) return !strcmp(a->text,b->text);
    size_t pos=a->bytes;
    while (pos) {
        if (!a->prev || !b->prev) return false;
        size_t start=a->prev->bytes>b->prev->bytes ? a->prev->bytes : b->prev->bytes;
        if (memcmp(a->seg.entry.surface+(start-a->prev->bytes),
                   b->seg.entry.surface+(start-b->prev->bytes),pos-start)) return false;
        pos=start;
        if (a->prev->bytes==pos) a=a->prev;
        if (b->prev->bytes==pos) b=b->prev;
    }
    return true;
}

// 同分不取代。已有同文字的較差路徑時，先移除它再插入較好的路徑。
static void keep(group *g, const trail *h, size_t k) {
    size_t i=0;
    while (i<g->count && g->items[i].score>=h->score) ++i;
    if (i==k) return;
    size_t old=0;
    while (old<g->count && !same_display(g->items+old,h)) ++old;
    if (old<i) return;
    if (old==g->count) {
        if (old==k) --old;
        else ++g->count;
    }
    memmove(g->items+i+1,g->items+i,(old-i)*sizeof(trail));
    g->items[i]=*h;
}

static void extend(group *to, size_t k, const group *from, zc_segment seg,
                   double delta, bool capped) {
    for (size_t i=0; i<from->count; ++i) {
        const trail *h=from->items+i;
        double score=h->score+delta;
        if (!isfinite(score) || (to->count==k && score<=to->items[k-1].score)) break;
        size_t bytes=h->bytes+seg.entry.bytes;
        trail next={h,seg,score,h->capped || capped,bytes,{0}};
        if (bytes<sizeof(next.text)) {
            memcpy(next.text,h->text,h->bytes);
            memcpy(next.text+h->bytes,seg.entry.surface,seg.entry.bytes);
        }
        keep(to,&next,k);
    }
}

static bool add_group(search *s, size_t end, state st) {
    row *r=s->d->rows+end;
    position *p=s->pos+end;
    state *items=zc_search_grow(s->d,r->items,&r->capacity,r->count+1,sizeof(*items));
    if (!items) return false;
    r->items=items;
    group *groups=zc_search_grow(s->d,p->groups,&p->capacity,r->count+1,sizeof(*groups));
    if (!groups) return false;
    p->groups=groups;
    trail *paths=malloc(s->k*sizeof(*paths));
    if (!paths) return false;
    if (s->d->stats) s->d->stats->allocated_bytes+=s->k*sizeof(*paths);
    groups[r->count]=(group){paths,0};
    items[r->count++]=st;
    return true;
}

static bool matches_target(const search *s, size_t at, size_t end, zc_entry word) {
    return !s->target || ((size_t)(s->target[end]-s->target[at])==word.bytes &&
           !memcmp(s->target[at],word.surface,word.bytes));
}

// 同一個詞面可能經由不同讀音到達。只找一次目的狀態，所有前詞共用。
static bool collect(void *ctx, zc_entry e, double cost, size_t end) {
    search *s=ctx;
    if (!matches_target(s,s->at,end,e)) return true;
    row *r=s->d->rows+end;
    uint32_t id=zc_lm_find(s->d->lm,e.surface,e.bytes);
    size_t j=0;
    for (; j<r->count; ++j)
        if (r->items[j].id==id && zc_same(r->items[j].seg.entry,e)) break;
    if (j==r->count && !add_group(s,end,(state){.id=id,.seg={s->at,end,e,false,e.index},.score=-INFINITY}))
        return false;
    arc *buf=zc_search_grow(s->d,s->arcs,&s->capacity,s->used+1,sizeof(*buf));
    if (!buf) return false;
    s->arcs=buf;
    buf[s->used++]=(arc){e,j,id,zc_prior(s->d,e,id),zc_score_log(e.prw),cost};
    return true;
}

static bool advance(search *s, size_t n, size_t beam) {
    zc_decoder *d=s->d;
    size_t at=s->at;
    row *r=d->rows+at;
    if (!r->count) return true;
    size_t count=r->count;
    if (s->target) {
        if (!zc_sorted_states(d,r,s->order)) return false;
    } else count=zc_all_frontier(d,r,beam,true);
    if (d->stats) d->stats->pruned_contexts+=r->count-count;
    s->used=0;
    if (!count || !zc_visit_words(d,d->primary,n,at,collect,s)) return false;
    zc_repeat repeat={0};
    for (size_t i=0; i<count; ++i) {
        const state *prev=d->front[i];
        const group *from=s->pos[at].groups+(prev-r->items);
        // extend 可用分數界提早停止，統計仍按完整的路徑與詞條組合計。
        if (d->stats) d->stats->scored_extensions+=from->count*s->used;
        for (size_t j=0; j<s->used; ++j) {
            const arc *a=s->arcs+j;
            size_t end=at+a->word.length;
            group *to=s->pos[end].groups+a->target;
            double bi=zc_lm_bi(d->lm,prev->id,a->id);
            double delta=zc_arc_log(d,at,prev->id,prev->seg.entry,a->word,a->uni,bi,a->weight,a->cost);
            bool capped=false;
            if (at && a->word.length==1 && zc_same(prev->seg.entry,a->word))
                delta=zc_cap_repeat(&repeat,d,d->primary,at-1,prev,a->word,delta,&capped);
            zc_segment g={at,end,a->word,false,a->word.index};
            extend(to,s->k,from,g,delta,capped);
            if (to->count) d->rows[end].items[a->target].score=to->items[0].score;
        }
    }
    zc_repeat_free(&repeat);
    return !repeat.failed;
}

static bool weak_prefix(const search *s, zc_entry display) {
    bool any=false;
    if (display.length!=1) return false;
    for (size_t i=0; i<s->tail->count; ++i) {
        matches it=zc_matches(s->d,&s->tail->items[i].reading,1);
        zc_entry e;
        while (zc_next(s->d,&it,&e)) {
            if (e.correction) continue;
            if (zc_same(display,e)) return false;
            any=true;
        }
    }
    return any;
}

static void tail(void *ctx, const state *prev, zc_segment seg, double delta, bool capped) {
    search *s=ctx;
    size_t i=seg.start;
    if (!matches_target(s,i,seg.end,seg.entry)) return;
    group *from=s->pos[i].groups+(prev-s->d->rows[i].items);
    if (s->d->stats) s->d->stats->scored_extensions+=from->count;
    extend(&s->result,s->k,from,seg,delta,capped);
}

static bool run(search *s, size_t n, size_t beam, bool prefix) {
    zc_decoder *d=s->d;
    for (s->at=0; s->at<n; ++s->at)
        if (!advance(s,n,beam)) return false;
    // 目標診斷先採計句尾前綴，完整詞須嚴格勝出才會取代它。
    row *last=d->rows+n;
    if (s->target) {
        if (!zc_finish_prefix(d,d->primary,n,NULL,0,s->order,tail,s) ||
            !zc_sorted_states(d,last,s->order)) return false;
    }
    for (size_t i=0; i<last->count; ++i) {
        size_t index=s->target ? (size_t)(d->front[i]-last->items) : i;
        const group *g=s->pos[n].groups+index;
        for (size_t j=0; j<g->count; ++j) keep(&s->result,g->items+j,s->k);
    }
    return s->target || !prefix || zc_finish_prefix(d,d->primary,n,NULL,0,s->order,tail,s);
}

static zc_decode_status visit_paths(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                const char *left, size_t beam, double max_cost, bool prefix,
                                size_t k, zc_path_visitor visit, void *ctx,
                                zc_state_order order, const char *const *target) {
    if (!visit || !k || k>SIZE_MAX/sizeof(trail) || n>=SIZE_MAX/sizeof(position) || n>SIZE_MAX/sizeof(zc_segment)) return ZC_DECODE_INVALID;
    zc_decode_status status=zc_use_rows(d,rows,n,max_cost);
    if (status!=ZC_DECODE_OK || !n) return status;
    status=zc_forward(d,d->primary,n,0,left,beam);
    if (status!=ZC_DECODE_OK) { d->lattice=NULL; return status; }

    // 桌面神經重排沿用固定大小的暫存，較長的離線評測才動態配置。
    trail small[ZC_SEQ_CANDIDATES];
    // 神經重排仍會讀取上次 Best 回傳的 d->path，不能拿它回溯其他候選。
    zc_segment buffer[ZC_SEQ_MAX];
    zc_segment *pathbuf=n<=ZC_SEQ_MAX ? buffer : malloc(n*sizeof(*pathbuf));
    position local[ZC_SEQ_MAX+1]={0};
    trail *best=k<=ZC_SEQ_CANDIDATES ? small : malloc(k*sizeof(*best));
    position *pos=n<=ZC_SEQ_MAX ? local : calloc(n+1,sizeof(*pos));
    search s={.d=d,.k=k,.pos=pos,.result={best,0},.tail=rows+n-1,.order=order,.target=target};
    trail start={0};
    group initial={&start,1};
    if (!pathbuf || !pos || !best) { status=ZC_DECODE_NO_MEMORY; goto done; }
    if (d->stats) {
        d->stats->retained_prefixes=1; // 句首的空路徑
        if (pathbuf!=buffer) d->stats->allocated_bytes+=n*sizeof(*pathbuf);
        if (best!=small) d->stats->allocated_bytes+=k*sizeof(*best);
        if (pos!=local) d->stats->allocated_bytes+=(n+1)*sizeof(*pos);
    }
    pos[0].groups=&initial;
    if (!run(&s,n,beam,prefix)) status=ZC_DECODE_NO_MEMORY;
    else for (size_t i=0; i<s.result.count; ++i) {
        size_t first=n;
        for (const trail *p=best+i; p->prev; p=p->prev) pathbuf[--first]=p->seg;
        zc_path path={pathbuf+first,n-first,best[i].score};
        bool weak=best[i].seg.partial && weak_prefix(&s,best[i].seg.entry);
        if (!visit(ctx,path,best[i].capped,weak)) { status=ZC_DECODE_NO_MEMORY; break; }
    }
    for (size_t i=1; i<=n; ++i) {
        for (size_t j=0; j<d->rows[i].count; ++j) {
            if (d->stats) d->stats->retained_prefixes+=pos[i].groups[j].count;
            free(pos[i].groups[j].items);
        }
        free(pos[i].groups);
    }
done:
    if (pathbuf!=buffer) free(pathbuf);
    if (pos!=local) free(pos);
    if (best!=small) free(best);
    free(s.arcs);
    d->lattice=NULL;
    return status;
}

zc_decode_status zc_visit_nbest(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                const char *left, size_t beam, double max_cost, bool prefix,
                                size_t k, zc_path_visitor visit, void *ctx) {
    return visit_paths(d,rows,n,left,beam,max_cost,prefix,k,visit,ctx,ZC_TOP_STATES,NULL);
}

static bool exact_input(const zc_decoder *d, const zc_reading_row *rows, size_t n) {
    if (!d || !rows || !n || n>=SIZE_MAX/sizeof(row)) return false;
    for (size_t i=0; i<n; ++i)
        if (rows[i].count!=1 || !rows[i].items || rows[i].corrected.end ||
            rows[i].items->cost!=0 || !zc_valid(&rows[i].items->reading)) return false;
    return true;
}

zc_decode_status zc_recall_nbest(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                 size_t k, bool unpruned, zc_search_stats *stats,
                                 zc_path_visitor visit, void *ctx) {
    if (!stats || !exact_input(d,rows,n)) return ZC_DECODE_INVALID;
    *stats=(zc_search_stats){0};
    d->stats=stats;
    zc_decode_status status=visit_paths(d,rows,n,NULL,unpruned ? 0 : 8,0,true,k,visit,ctx,
                                        unpruned ? ZC_ALL_STATES : ZC_TOP_STATES,NULL);
    d->stats=NULL;
    return status;
}

// 詞面分段不看讀音。讀音可達性要包含未進入 TopM 的長詞前綴。
static void reachability(zc_decoder *d, size_t n, const char **target, zc_reachability *path) {
    path[0]=(zc_reachability){true,true};
    size_t limit=zc_lex_longest(d->lex);
    for (size_t at=0; at<n; ++at) {
        if (!path[at].surface_segmentable && !path[at].reading_reachable) continue;
        for (size_t len=1; len<=limit && len<=n-at; ++len) {
            size_t end=at+len;
            zc_entry w={.surface=target[at],.bytes=(size_t)(target[end]-target[at]),.length=(uint8_t)len};
            if (path[at].surface_segmentable && zc_lex_has(d->lex,w))
                path[end].surface_segmentable=true;
            if (!path[at].reading_reachable || path[end].reading_reachable) continue;
            zc_range range=zc_system_find(d->lex,d->primary+at,len,end==n);
            for (size_t j=range.begin; j<range.end; ++j) {
                zc_entry e;
                zc_system_entry(d->lex,j,&e);
                if (e.prw>0 && zc_same(zc_slice(e,0,len),w)) {
                    path[end].reading_reachable=true;
                    break;
                }
            }
        }
    }
}

zc_decode_status zc_audit_target(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                 const char *text, zc_reachability *out,
                                 zc_path_visitor visit, void *ctx) {
    if (!text || !out || !exact_input(d,rows,n)) return ZC_DECODE_INVALID;
    const char **target=malloc((n+1)*sizeof(*target));
    zc_reachability *path=calloc(n+1,sizeof(*path));
    zc_decode_status status=ZC_DECODE_NO_MEMORY;
    if (target && path) {
        const char *p=text, *end=text+strlen(text);
        status=ZC_DECODE_INVALID;
        for (size_t i=0; i<n; ++i) {
            target[i]=p;
            uint32_t code;
            if (!zc_next_scalar(&p,end,&code)) goto done;
        }
        if (p!=end) goto done;
        target[n]=end;
        status=visit_paths(d,rows,n,NULL,0,0,true,1,visit,ctx,ZC_TARGET_STATES,target);
        if (status==ZC_DECODE_OK) {
            reachability(d,n,target,path);
            *out=path[n];
        }
    }
done:
    free(target);
    free(path);
    return status;
}

typedef struct { zc_ranked *out; size_t count; } fixed_result;

static bool copy_ranked(void *ctx, zc_path path, bool capped, bool weak) {
    fixed_result *result=ctx;
    zc_ranked *h=result->out+result->count;
    h->score=path.score;
    h->weak_prefix=weak;
    h->nonword_repeat=capped;
    h->count=path.count;
    size_t bytes=0;
    for (size_t i=0; i<path.count; ++i) {
        h->segments[i]=path.segments[i];
        zc_entry e=path.segments[i].entry;
        if (e.bytes>=sizeof(h->text)-bytes) return false;
        memcpy(h->text+bytes,e.surface,e.bytes);
        bytes+=e.bytes;
    }
    h->text[bytes]=0;
    ++result->count;
    return true;
}

zc_decode_status zc_nbest_lattice(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                 const char *left, size_t beam, double max_cost, bool prefix,
                                 size_t k, zc_ranked *out, size_t *count) {
    if (!count) return ZC_DECODE_INVALID;
    *count=0;
    if (!out || !k || k>ZC_SEQ_CANDIDATES || n>ZC_SEQ_MAX) return ZC_DECODE_INVALID;
    fixed_result result={out,0};
    zc_decode_status status=zc_visit_nbest(d,rows,n,left,beam,max_cost,prefix,k,copy_ranked,&result);
    *count=result.count;
    return status;
}
