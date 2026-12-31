#include "search.h"
#include "repeat.h"

#include <math.h>
#include <stdlib.h>

// 同分時與 decode.block 一致。UTF-8 以位元組排序與碼點順序相同。
static int block(zc_entry e) {
    if (!e.bytes) return 1;
    const unsigned char *s = (const unsigned char *)e.surface;
    if (s[0] >= 0xf0) return 3;
    if (s[0] < 0xe0 || e.bytes < 3) return 1;
    uint32_t r = ((s[0] & 15) << 12) | ((s[1] & 63) << 6) | (s[2] & 63);
    if (r >= 0x4e00 && r <= 0x9fff) return 0;
    return r >= 0x3400 && r <= 0x4dbf ? 2 : 1;
}

static int ranked(const void *a, const void *b) {
    const zc_candidate *x = a, *y = b;
    zc_entry u = x->entry, v = y->entry;
    if (u.rare != v.rare) return u.rare ? 1 : -1;
    if (x->score != y->score) return x->score > y->score ? -1 : 1;
    int diff = block(u) - block(v);
    if (diff) return diff;
    size_t n = u.bytes < v.bytes ? u.bytes : v.bytes;
    diff = memcmp(u.surface, v.surface, n);
    return diff ? diff : (u.bytes > v.bytes) - (u.bytes < v.bytes);
}

// 從右往左，每條弧只算一次後續最佳分數。右側不裁 beam，也不套前向的疊字上限。
static double best_suffix(zc_decoder *d, size_t at, uint32_t left, zc_entry prev, size_t left_width) {
    zc_range range = d->rows[at].suffix;
    double best = -INFINITY;
    for (size_t i = range.begin; i < range.end; ++i) {
        const suffix_arc *a = &d->arcs[i];
        d->left_width=left_width;
        d->arc_width=a->entry.length;
        double score = zc_arc_log(d, at, left, prev, a->entry, a->uni,
                                  zc_lm_bi(d->lm, left, a->id), a->log_weight,a->cost);
        best = fmax(best, score + a->rest);
    }
    return best;
}

static double suffix(zc_decoder *d, size_t at, size_t n, uint32_t left, zc_entry prev, size_t width) {
    if (at == n) return 0;
    if (d->local_count || zc_context(d, left, prev)) return best_suffix(d, at, left, prev, width);
    // 沒有前後文的左詞給每條弧相同的分數，只差在有沒有切開較長的詞（不加習慣分）。兩種各算一次。
    row *r = &d->rows[at];
    if (!zc_adapted(d->personal) || width > at || d->rows[at-width].longest <= width) return r->plain;
    if (isnan(r->split)) r->split = best_suffix(d, at, left, prev, width);
    return r->split;
}

typedef struct {
    zc_decoder *d;
    size_t at, n, used;
} suffix_step;

static bool add_suffix(void *ctx, zc_entry e, double cost, size_t to) {
    suffix_step *s = ctx;
    zc_decoder *d = s->d;
    uint32_t id = zc_lm_entry_id(d->lm,e);
    double rest = suffix(d, to, s->n, id, e, to-s->at);
    if (rest == -INFINITY) return true;
    suffix_arc *arcs = zc_grow(d->arcs, &d->arc_cap, s->used+1, sizeof(*arcs));
    if (!arcs) return false;
    d->arcs = arcs;
    arcs[s->used++] = (suffix_arc){id, e, zc_prior(d,e,id), zc_score_log(e.prw), rest, cost};
    return true;
}

// 右側和整句解碼用同一組弧。沒打聲調或只打聲母的位置有上千個詞，全部列舉時相鄰兩段會相乘，要算好幾秒（#305、#462）。
static bool build_suffix(zc_decoder *d, const zc_syllable *input, size_t n, size_t end) {
    suffix_step s = {.d=d, .n=n};
    for (size_t at = n; at > end;) {
        row *r = &d->rows[--at];
        r->suffix.begin = s.used;
        s.at = at;
        if (!zc_visit_words(d, input, n, at, add_suffix, &s)) return false;
        r->suffix.end = s.used;
        r->plain = best_suffix(d, at, ZC_UNSEEN_ID, (zc_entry){0},0);
        r->split = NAN;
    }
    return true;
}

static double score_from(zc_decoder *d, size_t at, const state *prev, uint32_t id,
                         zc_entry e, double uni, double weight, double cost) {
    double bi = zc_lm_bi(d->lm, prev->id, id);
    return zc_arc_log(d, at, prev->id, prev->seg.entry, e, uni, bi, weight,cost);
}

static double through(zc_decoder *d, size_t count, zc_entry e, size_t start, size_t to, size_t n, double cost) {
    uint32_t id = zc_lm_entry_id(d->lm,e);
    double uni = zc_prior(d,e,id), weight = zc_score_log(e.prw);
    double best = -INFINITY;
    for (size_t i = 0; i < count; ++i) {
        const state *prev = d->front[i];
        d->arc_width=to-start;
        d->left_width=start-prev->seg.start;
        double score = score_from(d, start, prev, id, e, uni, weight,cost);
        best = fmax(best, prev->score + score);
    }
    return best + suffix(d, to, n, id, e,to-start);
}

// 候選也可能是較長詞裡的一段（#172）。例如選「空氣」的第二個字，
// 「氣」要同時比較整個詞和分成「空」「氣」的路徑。
static bool score_inner(zc_decoder *d, const zc_syllable *input, size_t n, size_t beam,
                        size_t start, size_t end, size_t count) {
    size_t limit = zc_limit(d)*(d->widths ? d->max_width : 1);
    for (size_t at = end > limit ? end-limit : 0; at <= start; ++at) {
        if (!d->rows[at].count) continue;
        size_t before = zc_frontier(d, &d->rows[at], beam);
        if (!before) return false;
        zc_walk walk;
        zc_walk_init(&walk,d,at,n);
        matches range;
        while (zc_walk_next(&walk,d,input,&range)) {
            size_t len=range.length;
            size_t stop=d->widths ? walk.pos[len] : at+len;
            if (stop<end || (at==start && stop==end)) continue;
            size_t hi=end-at;
            if (d->widths) {
                hi=start-at;
                while (hi<len && walk.pos[hi]<end) ++hi;
                if (walk.pos[hi]!=end) continue;
            }
            zc_entry e;
            while (zc_next(d,&range,&e)) {
                if (!zc_walk_allowed(d,&walk,e)) continue;
                zc_entry inner = zc_slice(e, start-at, hi);
                for (size_t j = 0; j < count; ++j) {
                    zc_candidate *c = &d->candidates[j];
                    if (!zc_same(inner, c->entry) || c->entry.length!=hi-(start-at)) continue;
                    // 同一個字可能有數個讀音。長詞的分數只能加到走相同讀音的選項。
                    if (d->lattice) {
                        size_t k=0;
                        for (; k<c->entry.length; ++k) {
                            zc_syllable y;
                            bool found=d->personal ? zc_personal_reading(d->personal,c->entry.index,k,&y) :
                                                    zc_lex_reading(d->lex,c->entry.index,k,&y);
                            if (!found || strcmp(y.text,walk.reading[start-at+k].text)) break;
                        }
                        if (k<c->entry.length) continue;
                    }
                    c->score = fmax(c->score, through(d, before, e, at, stop, n, walk.costs[len]));
                    break;
                }
            }
        }
    }
    return true;
}

// 同詞面只留先驗最高的讀音，先驗同分保留列舉順序。入選後再算前後文。
static size_t near_pool(zc_decoder *d, size_t count) {
    zc_candidate top[60];
    size_t limit=d->candidate_mode==ZC_SYMBOL_EDIT ? 32 : 60;
    size_t n=0;
    for (size_t i=0; i<count; ++i) {
        zc_candidate c=d->candidates[i];
        zc_entry e=c.entry;
        c.score=zc_prior(d,e,zc_lm_entry_id(d->lm,e))*e.prw*exp(-c.cost);
        size_t pos=0;
        while (pos<n && !zc_same(top[pos].entry,e)) ++pos;
        if (pos<n && top[pos].score>=c.score) continue;
        if (pos==n && n==limit) {
            if (top[n-1].score>=c.score) continue;
            --pos;
        } else if (pos==n) ++n;
        while (pos && top[pos-1].score<c.score) {
            top[pos]=top[pos-1];
            --pos;
        }
        top[pos]=c;
    }
    memcpy(d->candidates,top,n*sizeof(*top));
    return n;
}

static void add_completion(void *ctx, const char *word, size_t bytes, double p) {
    (void)word;
    (void)bytes;
    *(double *)ctx+=p;
}

// 單打一個省調聲母時，單字詞頻漏算了「好像」「台灣」等詞的開頭。
// 讓單字和詞首各自競爭，避免把常出現在詞尾的字也往前排（#382）。
static void rank_initial(zc_decoder *d, size_t count) {
    // 候選首排通常看得到五至八個字。固定查前十個，避免翻頁設定影響名次。
    enum { POOL=10, FRONT=8 };
    if (count<=5) return;
    zc_candidate *items=d->candidates;
    double scores[POOL];
    size_t best=1, n=1;
    for (; n<count && n<POOL && !items[n].entry.rare; ++n) {
        zc_entry e=items[n].entry;
        double mass=0;
        zc_lm_completions(d->lm,e.surface,e.bytes,1,add_completion,&mass);
        scores[n]=items[n].score;
        if (mass>0) {
            double score=zc_arc_log(d,0,d->rows[0].items[0].id,zc_bos(),e,mass,0,
                                    zc_score_log(e.prw),items[n].cost);
            scores[n]=fmax(scores[n],score);
        }
        if (scores[n]>scores[best]) best=n;
    }
    // 首選不動。若第二名仍在原本前五格，保留整列位置。前八格最多換進一字。
    if (best<5) return;
    // 同分維持原順序。整筆搬移，手選後仍能用勝出的讀音學習。
    for (size_t i=2; i<n && i<FRONT; ++i) {
        size_t from=i==FRONT-1 && best>=FRONT ? best : i;
        zc_candidate c=items[from];
        double score=scores[from];
        size_t j=i;
        while (j>1 && score>scores[j-1]) { scores[j]=scores[j-1]; --j; }
        scores[j]=score;
        memmove(items+j+1,items+j,(from-j)*sizeof(c));
        items[j]=c;
    }
}

zc_decode_status zc_candidates_in_context(zc_decoder *d, const zc_syllable *input, size_t n,
                                          const char *left, size_t beam, size_t start,
                                          size_t end, zc_candidates *out) {
    if (!out) return ZC_DECODE_INVALID;
    *out = (zc_candidates){0};
    if (start >= end || end > n) return ZC_DECODE_INVALID;
    zc_decode_status status = zc_forward(d, input, n, start, left, beam);
    if (status != ZC_DECODE_OK) return status;
    zc_walk walk;
    zc_walk_init(&walk,d,start,end);
    size_t count=0;
    bool dedup=d->lattice!=NULL;
    matches range;
    while (zc_walk_next(&walk,d,input,&range)) {
        if (d->widths ? walk.pos[range.length]!=end : range.length!=end-start) continue;
        if (d->candidate_mode && !walk.costs[range.length]) continue;
        zc_entry entry;
        while (zc_next(d,&range,&entry)) {
            if (d->candidate_mode==ZC_SYMBOL_EDIT && (entry.correction || entry.length!=end-start)) continue;
            if (entry.correction && d->personal && zc_custom_has(d->personal->custom,entry)) dedup=true;
            zc_candidate *more=zc_grow(d->candidates,&d->candidate_cap,count+1,sizeof(*more));
            if (!more) return ZC_DECODE_NO_MEMORY;
            d->candidates=more;
            more[count++]=(zc_candidate){.entry=entry,.cost=walk.costs[range.length]};
        }
    }
    if (!count) return ZC_DECODE_OK;
    if (d->candidate_mode) count=near_pool(d,count);
    zc_candidate *items = d->candidates;
    if (!build_suffix(d, input, n, end)) return ZC_DECODE_NO_MEMORY;
    size_t before = zc_frontier(d, &d->rows[start], beam);
    if (!before && d->rows[start].count) return ZC_DECODE_NO_MEMORY;
    const state *fallback = &d->rows[0].items[0];
    for (size_t i = 0; i < before; ++i)
        if (!i || d->front[i]->score > fallback->score) fallback = d->front[i];
    // Compact.Build 保證同一完整讀音的詞面唯一。
    for (size_t i = 0; i < count; ++i) {
        items[i].score = through(d, before, items[i].entry, start, end, n, items[i].cost);
    }
    // 長詞內部的加分只取自原音路徑。近音候選的讀音與原音不同，
    // 不得用換音後才出現的長詞替它加分。
    if (!d->candidate_mode && !score_inner(d, input, n, beam, start, end, count)) return ZC_DECODE_NO_MEMORY;
    bool viable = false;
    for (size_t i = 0; i < count; ++i)
        if (items[i].score > -INFINITY) viable = true;
    // 左右無法拼成完整路徑時仍提供左側排序，方便逐字修正。
    if (!viable) {
        for (size_t i = 0; i < count; ++i) {
            zc_entry e = items[i].entry;
            uint32_t id = zc_lm_entry_id(d->lm,e);
            d->arc_width=end-start;
            d->left_width=start-fallback->seg.start;
            items[i].score = score_from(d, start, fallback, id, e, zc_prior(d,e,id), zc_score_log(e.prw),items[i].cost);
        }
    }
    if (dedup) {
        // 多個讀音通往同一詞面時只列一次，保留勝出詞條供手選學習。
        size_t used=0;
        for (size_t i=0; i<count; ++i) {
            size_t j=0;
            while (j<used && !zc_same(items[i].entry,items[j].entry)) ++j;
            if (j==used) items[used++]=items[i];
            else if (items[i].score>items[j].score) items[j]=items[i];
        }
        count=used;
    }
    qsort(items, count, sizeof(*items), ranked);
    if (n==1 && !d->candidate_mode && d->lattice && d->lattice->abbreviated &&
        !d->lone_bases && strlen(d->lone.text)==3 && !zc_legal(&d->lone))
        rank_initial(d,count);
    *out = (zc_candidates){items, count};
    return ZC_DECODE_OK;
}

zc_decode_status zc_candidates_lattice(zc_decoder *d, const zc_reading_row *rows, size_t n,
                                       const char *left, size_t beam, double max_cost,
                                       size_t start, size_t end, zc_candidates *out) {
    if (!out) return ZC_DECODE_INVALID;
    *out=(zc_candidates){0};
    zc_decode_status status=zc_use_rows(d,rows,n,max_cost);
    if (status!=ZC_DECODE_OK) return status;
    status=zc_candidates_in_context(d,d->primary,n,left,beam,start,end,out);
    d->lattice=NULL;
    return status;
}

bool zc_pinned(const zc_decoder *d, const blob *picked, const char *key, zc_entry word) {
    if (picked) for (size_t k=0; k<picked->n; k+=strlen(picked->data+k)+1)
        if (zc_same(text(picked->data+k),word)) return true;
    return *key && zc_custom_has_reading(d->personal->custom,word,key);
}

// 解碼器的候選陣列也供混打使用。統計第一名固定，從第三名起依序移到第二名。
void zc_pin_candidates(zc_decoder *d, size_t count, const blob *picked, const char *key) {
    if (!picked && !*key) return;
    zc_candidate *items=d->candidates;
    for (size_t i=2; i<count; ++i) {
        zc_candidate c=items[i];
        if (!zc_pinned(d,picked,key,c.entry)) continue;
        memmove(items+2,items+1,(i-1)*sizeof(c));
        items[1]=c;
    }
}
