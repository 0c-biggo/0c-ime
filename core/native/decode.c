#include "search.h"
#include "repeat.h"
#include "scalar.h"

#include <math.h>
#include <stdlib.h>
#include <string.h>

zc_decoder *zc_decoder_new(const zc_lexicon *lex, const zc_lm *lm) {
    if (!lex || !lm) return NULL;
    zc_decoder *d = calloc(1, sizeof(*d));
    if (d) {
        d->lex = lex;
        d->lm = lm;
        d->tuning=(zc_tuning){.beam=8,.continuation=0.5,.separate_continuation=true,
                              .min_conf=0.4,.attention_cost=0.5,.min_rewrite_conf=0.7};
    }
    return d;
}

void zc_decoder_free(zc_decoder *d) {
    if (!d) return;
    for (size_t i = 0; i < d->capacity; ++i) free(d->rows[i].items);
    free(d->rows);
    free(d->front);
    free(d->primary);
    free(d->path);
    free(d->candidates);
    free(d->pools);
    free(d->arcs);
    free(d);
}

void *zc_grow(void *buf, size_t *capacity, size_t need, size_t width) {
    if (need <= *capacity) return buf;
    size_t cap = *capacity ? *capacity : 8;
    while (cap < need) {
        if (cap > SIZE_MAX / 2) return NULL;
        cap *= 2;
    }
    if (cap > SIZE_MAX / width) return NULL;
    void *p = realloc(buf, cap * width);
    if (p) *capacity = cap;
    return p;
}

static bool prepare(zc_decoder *d, size_t n) {
    size_t old = d->capacity;
    row *rows = zc_search_grow(d,d->rows, &d->capacity, n+1, sizeof(*rows));
    if (!rows) return false;
    d->rows = rows;
    for (size_t i = old; i < d->capacity; ++i) rows[i] = (row){0};
    for (size_t i = 0; i <= n; ++i) rows[i].count = 0;
    zc_segment *path = zc_search_grow(d,d->path, &d->path_cap, n, sizeof(*path));
    if (!path && n) return false;
    d->path = path;
    return true;
}

// 同一列的前詞各保留一條最佳路徑。同分時維持詞庫及起點的走訪順序。
// 只往尚未展開的列寫入，已被後繼引用的列不會再 realloc。
static bool put(zc_decoder *d, row *r, state s) {
    for (size_t i = 0; i < r->count; ++i) {
        state *old = &r->items[i];
        if (old->id != s.id) continue;
        // 不同的未登錄詞共用一個 ID。
        if (s.id == ZC_UNSEEN_ID && !zc_same(old->seg.entry, s.seg.entry)) continue;
        if (s.score > old->score) *old = s;
        return true;
    }
    state *items = zc_search_grow(d,r->items, &r->capacity, r->count+1, sizeof(*items));
    if (!items) return false;
    r->items = items;
    items[r->count++] = s;
    return true;
}

static int higher_first(const void *a, const void *b) {
    const state *x = *(const state *const *)a, *y = *(const state *const *)b;
    if (x->score != y->score) return x->score > y->score ? -1 : 1;
    // x、y 都在同一列，原先的位置決定同分順序。
    return (x > y) - (x < y);
}

static int word_first(const void *a, const void *b) {
    zc_entry x=(*(const state *const *)a)->seg.entry, y=(*(const state *const *)b)->seg.entry;
    int cmp=memcmp(x.surface,y.surface,x.bytes<y.bytes ? x.bytes : y.bytes);
    return cmp ? cmp : (x.bytes>y.bytes)-(x.bytes<y.bytes);
}

// 未剪枝的前綴按分數穩定排序。限制目標文字時按前詞排序，固定同分分詞。
bool zc_sorted_states(zc_decoder *d, const row *r, zc_state_order order) {
    if (!r->count) return true;
    const state **front=zc_search_grow(d,d->front,&d->front_cap,r->count,sizeof(*front));
    if (!front) return false;
    d->front=front;
    for (size_t i=0; i<r->count; ++i) front[i]=r->items+i;
    qsort(front,r->count,sizeof(*front),order==ZC_TARGET_STATES ? word_first : higher_first);
    return true;
}

// 與 decode.frontier 同步，只有超過 beam 才排序。無詞對的前詞只留最高分，最後展開。
size_t zc_frontier(zc_decoder *d, const row *r, size_t beam) {
    return zc_all_frontier(d,r,beam,false);
}

size_t zc_all_frontier(zc_decoder *d, const row *r, size_t beam, bool all) {
    const state **front = zc_search_grow(d,d->front, &d->front_cap, r->count, sizeof(*front));
    if (!front) return 0;
    d->front = front;
    const state *plain = NULL;
    size_t n = 0;
    for (size_t i = 0; i < r->count; ++i) {
        const state *s = &r->items[i];
        if (zc_context(d, s->id, s->seg.entry)) front[n++] = s;
        else if (!plain || s->score > plain->score) plain = s;
    }
    if (beam && n > beam) {
        qsort(front, n, sizeof(*front), higher_first);
        n = beam;
    }
    if (all && plain) {
        for (size_t i=0; i<r->count; ++i) {
            const state *s=r->items+i;
            if (!zc_context(d,s->id,s->seg.entry)) front[n++]=s;
        }
    } else if (plain) front[n++] = plain;
    return n;
}

static bool allowed(const zc_decoder *d, size_t at, size_t n, zc_entry e, const size_t *pos) {
    if (!d->locks) return true;
    for (size_t j = 0; j < n; ++j) {
        zc_entry lock = d->locks[pos ? pos[j] : at+j];
        // 詞可包住整個手選範圍，但不能在手選詞中間切開。
        if (lock.exact_span && (j || lock.length!=n)) return false;
        if (lock.length>n-j || (lock.bytes && !zc_same(lock,zc_slice(e,j,j+1)))) return false;
    }
    return true;
}

bool zc_allowed(const zc_decoder *d, size_t at, size_t n, zc_entry e) {
    return allowed(d,at,n,e,NULL);
}

bool zc_walk_allowed(const zc_decoder *d, const zc_walk *w, zc_entry e) {
    return allowed(d,w->at,w->depth,e,d->widths ? w->pos : NULL);
}

zc_decode_status zc_use_rows(zc_decoder *d, const zc_reading_row *rows, size_t n, double max_cost) {
    if (!d || (n && !rows) || n>=SIZE_MAX/sizeof(row) || !isfinite(max_cost) || max_cost<0)
        return ZC_DECODE_INVALID;
    zc_syllable *primary=zc_search_grow(d,d->primary,&d->primary_cap,n,sizeof(*primary));
    if (!primary && n) return ZC_DECODE_NO_MEMORY;
    d->primary=primary;
    bool multi=false;
    for (size_t i=0; i<n; ++i) {
        const zc_reading_row r=rows[i];
        if (!r.count || !r.items || r.count>SIZE_MAX/sizeof(*r.items) ||
            r.corrected.begin>r.corrected.end || r.corrected.end>r.count ||
            (r.items[0].cost!=0 && (r.corrected.begin!=0 || r.corrected.end!=r.count)))
            return ZC_DECODE_INVALID;
        for (size_t j=0; j<r.count; ++j) {
            const zc_hypothesis *h=r.items+j;
            if (!zc_reading_token(&h->reading) || !isfinite(h->cost) || h->cost<0) return ZC_DECODE_INVALID;
            for (size_t k=0; k<j; ++k)
                if (!strcmp(h->reading.text,r.items[k].reading.text)) return ZC_DECODE_INVALID;
        }
        primary[i]=r.items[0].reading;
        multi |= r.count>1 || r.corrected.end;
    }
    d->lattice=multi ? rows : NULL;
    d->max_cost=max_cost;
    return ZC_DECODE_OK;
}

void zc_walk_init(zc_walk *w, const zc_decoder *d, size_t at, size_t end) {
    size_t limit=zc_limit(d);
    w->at=w->pos[0]=at;
    w->end=end;
    w->limit=end-at<limit ? end-at : limit;
    w->depth=w->next[0]=0;
    w->costs[0]=0;
    w->corrected[0]=false;
}

// 每次回傳一條可達的讀音前綴。單讀音不複製音節，也不做回溯。
bool zc_walk_next(zc_walk *w, const zc_decoder *d, const zc_syllable *input, matches *it) {
    if (!d->lattice) {
        if (w->depth>=w->limit) return false;
        *it=zc_matches(d,input+w->at,++w->depth);
        w->costs[w->depth]=0;
        w->corrected[w->depth]=false;
        return it->sys.begin!=it->sys.end || (d->personal &&
            ((d->personal->nphrases && w->depth<=MAX_PHRASE) ||
             zc_custom_has_prefix(d->personal->custom,it->input,it->length)));
    }
    for (;;) {
        size_t j=w->depth;
        size_t pos=w->pos[j];
        if (j==w->limit || pos==w->end || w->next[j]==d->lattice[pos].count) {
            if (!j) return false;
            --w->depth;
            continue;
        }
        size_t k=w->next[j]++;
        size_t width=d->widths && d->widths[pos] ? d->widths[pos][k] : 1;
        if (width>w->end-pos) continue;
        w->pos[j+1]=pos+width;
        zc_hypothesis h=d->lattice[pos].items[k];
        double cost=w->costs[j]+h.cost;
        if (!isfinite(cost) || (d->max_cost && cost>d->max_cost)) continue;
        w->reading[j]=h.reading;
        *it=zc_matches(d,w->reading,j+1);
        if (it->sys.begin==it->sys.end) {
            matches check=*it;
            zc_entry e;
            if (!zc_next_phrase(d,&check,true,&e)) continue;
        }
        ++w->depth;
        w->next[j+1]=0;
        w->costs[j+1]=cost;
        zc_range corr=d->lattice[pos].corrected;
        w->corrected[j+1]=w->corrected[j] || (corr.begin<=k && k<corr.end);
        return true;
    }
}

typedef struct {
    zc_decoder *d;
    const zc_syllable *input;
    size_t at, count;
    size_t repeat_start;
    zc_repeat repeat;
} forward_step;

static bool extend_word(void *ctx, zc_entry e, double cost, size_t end) {
    forward_step *step=ctx;
    zc_decoder *d=step->d;
    const zc_syllable *input=step->input;
    size_t at=step->at, count=step->count;
    zc_repeat *repeat=&step->repeat;
    size_t len=e.length;
    uint32_t id = zc_lm_entry_id(d->lm,e);
    double uni = zc_prior(d,e,id), weight = zc_score_log(e.prw);
    state best = {.seg = {at, end, e, false, e.index}, .id = id, .score = -INFINITY};
    for (size_t k = 0; k < count; ++k) {
        const state *prev = d->front[k];
        double bi = zc_lm_bi(d->lm, prev->id, id);
        if (d->widths) {
            d->arc_width=end-at;
            d->left_width=at-prev->seg.start;
        }
        double score = zc_arc_log(d, at, prev->id, prev->seg.entry, e, uni, bi, weight, cost);
        if (at && len==1 && zc_same(prev->seg.entry,e)) {
            // 同一按鍵位置可能從不同長度的前音節抵達。只沿用相同切點的快取。
            if (d->widths && (repeat->mid!=at || repeat->end!=end ||
                              step->repeat_start!=prev->seg.start)) {
                zc_repeat_free(repeat);
                *repeat=(zc_repeat){.mid=at,.end=end};
                step->repeat_start=prev->seg.start;
            }
            bool capped=false;
            score=zc_cap_repeat(repeat,d,input,d->widths ? prev->seg.start : at-1,prev,e,score,&capped);
            if (repeat->failed) return false;
        }
        score += prev->score;
        // 純詞對模型下，合法詞的機率也可能為零。同分時保留第一條路徑。
        if (!best.prev || score > best.score) {
            best.prev = prev;
            best.score = score;
        }
    }
    return put(d,&d->rows[end],best);
}

static void insert_arc(arc_pool *pool, size_t pos, zc_candidate c) {
    while (pos && c.score>pool->items[pos-1].score) {
        pool->items[pos]=pool->items[pos-1];
        --pos;
    }
    pool->items[pos]=c;
}

// 省調時依起訖位置分組，超過 64 條才依句首機率裁切。同分保留列舉順序。
// 不計近音成本，成本只在正式解碼套用一次。手選鎖定與候選選單不裁。
static void pool_word(zc_decoder *d, arc_pool *pool, zc_entry e, double cost, size_t limit) {
    uint32_t id=zc_lm_entry_id(d->lm,e), bos=zc_lm_find(d->lm,"<s>",3);
    double p=zc_word_prob(d,zc_bos(),e,zc_prior(d,e,id),zc_lm_bi(d->lm,bos,id),false,NULL);
    zc_candidate c={.entry=e,.score=p*e.prw*(limit==MAX_UNTONED_ARCS ? 1 : exp(-cost)),.cost=cost};
    if (pool->count<limit) {
        pool->items[pool->count++]=c;
        return;
    }
    if (!pool->sorted) {
        for (size_t i=1; i<pool->count; ++i) insert_arc(pool,i,pool->items[i]);
        pool->sorted=true;
    }
    size_t last=pool->count-1;
    if (c.score>pool->items[last].score) insert_arc(pool,last,c);
}

bool zc_visit_words(zc_decoder *d, const zc_syllable *input, size_t n, size_t at,
                    zc_word_visit visit, void *ctx) {
    zc_walk w;
    zc_walk_init(&w,d,at,n);
    size_t limit=w.limit;
    if (d->widths) {
        limit*=d->max_width;
        if (limit>n-at) limit=n-at;
    }
    size_t first=limit, end=limit, groups=1;
    if (d->lattice) {
        for (size_t i=0; i<limit; ++i) {
            if (d->locks && d->locks[at+i].bytes) { end=i; break; }
            if (d->lattice[at+i].corrected.end) groups=3;
            if (groups==1 && d->lattice[at+i].abbreviated) groups=2;
            if (first==limit && d->lattice[at+i].untoned) first=i;
        }
        if (first<end) {
            arc_pool *p=zc_search_grow(d,d->pools,&d->pool_cap,groups*(end-first),sizeof(*p));
            if (!p) return false;
            d->pools=p;
            for (size_t i=0; i<groups*(end-first); ++i) { p[i].count=0; p[i].sorted=false; }
        }
    }
    matches range;
    while (zc_walk_next(&w,d,input,&range)) {
        size_t len=range.length;
        size_t width=d->widths ? w.pos[len]-at : len;
        double cost=w.costs[len];
        bool abbreviated=false;
        if (groups>1) for (size_t j=0; j<len; ++j) {
            if (d->lattice[w.pos[j]].abbreviated && w.pos[j+1]==w.pos[j]+1) abbreviated=true;
        }
        zc_entry e;
        while (zc_next(d,&range,&e)) {
            if (!zc_walk_allowed(d,&w,e)) continue;
            if (width>first && width<=end) {
                size_t group=w.corrected[len] ? 1 : abbreviated ? groups-1 : 0;
                arc_pool *p=d->pools+groups*(width-first-1)+group;
                pool_word(d,p,e,cost,w.corrected[len] ? 16 : abbreviated ? 24 : MAX_UNTONED_ARCS);
            }
            else if (!visit(ctx,e,cost,at+width)) return false;
        }
    }
    for (size_t i=first; i<end; ++i) for (size_t k=0; k<groups; ++k) {
        arc_pool *pool=d->pools+groups*(i-first)+k;
        for (size_t j=0; j<pool->count; ++j) {
            zc_candidate c=pool->items[j];
            if (!visit(ctx,c.entry,c.cost,at+i+1)) return false;
        }
    }
    return true;
}

zc_decode_status zc_forward(zc_decoder *d, const zc_syllable *input, size_t n, size_t stop,
                            const char *left, size_t beam) {
    if (!d || (n && !input) || n >= SIZE_MAX / sizeof(row) || stop > n) return ZC_DECODE_INVALID;
    for (size_t i = 0; !d->widths && i < n; ++i)
        if (!zc_reading_token(input+i)) return ZC_DECODE_INVALID;
    if (!prepare(d, n)) return ZC_DECODE_NO_MEMORY;
    if (!left || !*left) left = "<s>";
    if (d->widths) {
        for (size_t i=0; i<n; ++i) d->rows[i].picked=(choice){0};
    } else {
        zc_choices(d,input,n,d->rows);
        zc_number_choices(d,input,n);
    }
    zc_prepare_mass(d, input, n);
    state start = {.id = zc_lm_find(d->lm, left, strlen(left))};
    start.seg.entry = (zc_entry){.surface = left, .bytes = strlen(left)};
    if (!put(d,&d->rows[0], start)) return ZC_DECODE_NO_MEMORY;
    for (size_t i = 0; i < stop; ++i) {
        if (!d->rows[i].count) continue;
        size_t count = zc_frontier(d, &d->rows[i], beam);
        forward_step step={.d=d,.input=input,.at=i,.count=count};
        bool ok=count && zc_visit_words(d,input,stop,i,extend_word,&step);
        zc_repeat_free(&step.repeat);
        if (!ok) return ZC_DECODE_NO_MEMORY;
    }
    return ZC_DECODE_OK;
}

static zc_decode_status decode(zc_decoder *d, const zc_syllable *input, size_t n,
                               const char *left, size_t beam, bool prefix, size_t first, zc_path *out) {
    if (!out) return ZC_DECODE_INVALID;
    *out = (zc_path){.score = -INFINITY};
    zc_decode_status status = zc_forward(d, input, n, n, left, beam);
    if (status != ZC_DECODE_OK) return status;
    if (!n) {
        out->score = 0;
        return ZC_DECODE_OK;
    }
    const row *last = &d->rows[n];
    state best = {.score = -INFINITY};
    for (size_t i = 0; i < last->count; ++i)
        if (!best.prev || last->items[i].score > best.score) best = last->items[i];
    if (prefix && !zc_finish_prefix(d,input,n,&best,first,ZC_TOP_STATES,NULL,NULL)) return ZC_DECODE_NO_MEMORY;
    if (!best.prev) return ZC_NO_PATH;
    size_t pos = n;
    for (const state *p = &best; p->prev; p = p->prev) d->path[--pos] = p->seg;
    *out = (zc_path){d->path+pos, n-pos, best.score};
    return ZC_DECODE_OK;
}

zc_decode_status zc_decode_exact(zc_decoder *d, const zc_syllable *input, size_t n,
                                 const char *left, size_t beam, zc_path *out) {
    return decode(d, input, n, left, beam, false, 0, out);
}

zc_decode_status zc_decode_prefix(zc_decoder *d, const zc_syllable *input, size_t n,
                                  const char *left, size_t beam, zc_path *out) {
    return decode(d, input, n, left, beam, true, 0, out);
}

zc_decode_status zc_decode_constrained(zc_decoder *d, const zc_syllable *input, size_t n,
                                        size_t start, size_t length, const char *word,
                                        bool prefix, zc_path *out) {
    if (!d || !word || !out || !length || start>=n || length>n-start || n>SIZE_MAX/sizeof(zc_entry))
        return ZC_DECODE_INVALID;
    *out=(zc_path){.score=-INFINITY};
    if (length>zc_limit(d)) return ZC_NO_PATH;
    zc_entry *locks=calloc(n,sizeof(*locks));
    if (!locks) return ZC_DECODE_NO_MEMORY;
    const char *p=word, *end=word+strlen(word);
    zc_decode_status status=ZC_DECODE_INVALID;
    for (size_t i=0; i<length; ++i) {
        const char *begin=p;
        uint32_t code;
        if (!zc_next_scalar(&p,end,&code)) goto done;
        locks[start+i]=(zc_entry){.surface=begin,.bytes=(size_t)(p-begin)};
    }
    if (p!=end) goto done;
    locks[start].length=(uint8_t)length;
    const zc_entry *previous=d->locks;
    d->locks=locks;
    status=decode(d,input,n,NULL,d->tuning.beam,prefix,start+length,out);
    d->locks=previous;
done:
    free(locks);
    return status;
}

zc_decode_status zc_decode_lattice(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                   const char *left, size_t beam, double max_cost,
                                   bool prefix, zc_path *out) {
    if (!out) return ZC_DECODE_INVALID;
    *out=(zc_path){.score=-INFINITY};
    zc_decode_status status=zc_use_rows(d,rows,n,max_cost);
    if (status!=ZC_DECODE_OK) return status;
    status=decode(d,d->primary,n,left,beam,prefix,0,out);
    d->lattice=NULL;
    return status;
}

// 按鍵圖可有空列，音節跨度以按鍵數計。只對最後選中的詞回溯切點，
// 不必讓一般解碼的每個候選都帶一份切法。next 僅在成功時有效。
zc_decode_status zc_graph_begin(zc_decoder *d, const zc_reading_row *rows,
        const uint8_t *const *widths, size_t max_width, size_t n) {
    zc_syllable *primary=zc_search_grow(d,d->primary,&d->primary_cap,n,sizeof(*primary));
    if (!primary) return ZC_DECODE_NO_MEMORY;
    d->primary=primary;
    for (size_t i=0; i<n; ++i)
        primary[i]=rows[i].count ? rows[i].items[0].reading : (zc_syllable){0};
    d->widths=widths;
    d->max_width=max_width;
    d->lattice=rows;
    d->max_cost=0;
    return ZC_DECODE_OK;
}

void zc_graph_end(zc_decoder *d) {
    d->widths=NULL;
    d->lattice=NULL;
    d->input=NULL;
}

zc_decode_status zc_graph_cuts(zc_decoder *d, const zc_reading_row *rows,
        const uint8_t *const *widths, size_t max_width, size_t n, size_t *next) {
    zc_decode_status status=zc_graph_begin(d,rows,widths,max_width,n);
    if (status!=ZC_DECODE_OK) return status;
    zc_path path;
    status=decode(d,d->primary,n,NULL,d->tuning.beam,false,0,&path);
    for (size_t i=0; status==ZC_DECODE_OK && i<path.count; ++i) {
        zc_segment seg=path.segments[i];
        zc_walk w;
        zc_walk_init(&w,d,seg.start,seg.end);
        matches it;
        bool found=false;
        while (!found && zc_walk_next(&w,d,d->primary,&it)) {
            if (w.pos[w.depth]!=seg.end || w.depth!=seg.entry.length) continue;
            zc_entry e;
            while (zc_next(d,&it,&e)) {
                if (e.index!=seg.entry.index) continue;
                for (size_t j=0; j<w.depth; ++j) next[w.pos[j]]=w.pos[j+1];
                found=true;
                break;
            }
        }
        if (!found) status=ZC_NO_PATH;
    }
    zc_graph_end(d);
    return status;
}
