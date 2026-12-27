#include "search.h"
#include "repeat.h"

#include <math.h>

// core/decode 的預設 TopM、TopB 與 session.DefaultOptions 的 Continue。
// 先由無前文的先驗選詞，再按前詞評分，避免低頻長詞擠走高頻完整詞。
enum { TOP_WORDS = 64, TOP_STATES = 4 };

typedef struct {
    zc_entry full;
    uint32_t id;
    double uni, prior;
    size_t index, group;
    double evidence;
} tail_word;

typedef struct {
    zc_entry display;
    double mass, best;
    size_t index;
    bool longer;
} tail_group;

// 按實際相符的讀音預留空間。多讀音詞會出現多次，不能用自訂詞總數當上限。
static size_t tail_capacity(const zc_decoder *d, matches it) {
    const zc_personal *p=d->personal;
    if (!p) return TOP_WORDS;
    size_t cap=TOP_WORDS+p->nphrases;
    for (size_t k=it.length; k<=zc_custom_longest(p->custom); ++k) {
        zc_range r=zc_custom_find(p->custom,it.input,it.length,k);
        cap+=r.end-r.begin;
    }
    return cap;
}

static size_t top_words(const zc_decoder *d, matches it, tail_word *top) {
    zc_range range = it.sys;
    size_t n = 0;
    for (size_t i = range.begin; i < range.end; ++i) {
        zc_entry e;
        zc_system_entry(d->lex,i,&e);
        uint32_t id = zc_lm_entry_id(d->lm,e);
        double uni = zc_prior(d,e,id), prior = uni * e.prw;
        if (n == TOP_WORDS && prior <= top[n-1].prior) continue;
        size_t j = n < TOP_WORDS ? n++ : n-1;
        while (j && top[j-1].prior < prior) {
            top[j] = top[j-1];
            --j;
        }
        top[j] = (tail_word){e, id, uni, prior, i, 0, 0};
    }
    // 系統先驗取前 64 筆之後才套用拒絕與個人讀音，片語依晉升順序全部加入。
    size_t count = 0;
    for (size_t i = 0; i < n; ++i) {
        tail_word w = top[i];
        if (is_rejected(d->personal,w.full)) continue;
        zc_adjust(d->personal,&w.full);
        top[count++] = w;
    }
    zc_entry e;
    while (zc_next_phrase(d,&it,true,&e)) {
        uint32_t id = zc_lm_entry_id(d->lm,e);
        double uni = zc_prior(d,e,id);
        top[count++] = (tail_word){e,id,uni,uni,e.index,0,0};
    }
    return count;
}

// 同一詞面可能有不同的後續讀音。相同詞面的 uni 和 bigram 相同，
// 個人讀音可能改變 PRW，只取同一詞面裡最高的那一筆。
static size_t group_words(tail_word *words, size_t n, size_t k, bool include_full, tail_group *groups, size_t *ng) {
    size_t used = 0;
    *ng = 0;
    for (size_t i = 0; i < n; ++i) {
        tail_word w = words[i];
        if (!include_full && w.full.length <= k) continue;
        size_t j = 0;
        while (j < used && !zc_same(words[j].full, w.full)) ++j;
        if (j < used) {
            if (w.prior > words[j].prior) {
                w.group = words[j].group;
                words[j] = w;
            }
            continue;
        }
        zc_entry display = zc_slice(w.full, 0, k);
        if (!display.bytes) continue;
        while (w.group < *ng && !zc_same(groups[w.group].display, display)) ++w.group;
        if (w.group == *ng) groups[(*ng)++]=(tail_group){.display=display};
        words[used++] = w;
        groups[w.group].longer |= w.full.length>k;
    }
    return used;
}

static size_t top_states(const row *r, const state **out) {
    size_t n = 0;
    for (size_t i = 0; i < r->count; ++i) {
        const state *s = &r->items[i];
        if (n == TOP_STATES && s->score <= out[n-1]->score) continue;
        size_t j = n < TOP_STATES ? n++ : n-1;
        while (j && out[j-1]->score < s->score) {
            out[j] = out[j-1];
            --j;
        }
        out[j] = s;
    }
    return n;
}

// 每條讀音各取前 64 個系統詞，再合併同詞面。讀音成本只套一次。
static bool collect_tails(const zc_decoder *d, const zc_syllable *input, size_t at, size_t n,
                          tail_word **words, size_t *capacity, size_t *count) {
    zc_walk walk;
    zc_walk_init(&walk,d,at,n);
    matches range;
    *count=0;
    while (zc_walk_next(&walk,d,input,&range)) {
        if (range.length!=n-at) continue;
        size_t batch=tail_capacity(d,range);
        if (batch>SIZE_MAX-*count) return false;
        tail_word *buf=zc_search_grow(d,*words,capacity,*count+batch,sizeof(*buf));
        if (!buf) return false;
        *words=buf;
        size_t used=top_words(d,range,buf+*count);
        double factor=exp(-walk.costs[range.length]);
        for (size_t i=*count; i<*count+used; ++i)
            buf[i].prior=buf[i].full.prw*factor;
        *count+=used;
    }
    return true;
}

bool zc_finish_prefix(zc_decoder *d, const zc_syllable *input, size_t n, state *winner,
                      size_t first, zc_state_order order, zc_tail_visit visit, void *ctx) {
    size_t longest = zc_limit(d);
    if (longest < 2) return true;
    tail_word local[TOP_WORDS] = {0};
    tail_group local_groups[TOP_WORDS];
    tail_word *all=NULL;
    tail_group *merged=NULL;
    size_t capacity=0,group_cap=0;
    bool ok=true;
    zc_repeat repeat = {0}; // 只有最後兩個音節會遇到疊字上限
    if (n>=longest && first<n-longest+1) first=n-longest+1;
    for (size_t i=first; i<n; ++i) {
        if (!d->rows[i].count) continue;
        if (visit && d->locks) {
            size_t j=i;
            while (j<n && !d->locks[j].bytes) ++j;
            if (j<n) continue;
        }
        size_t k = n-i;
        size_t ng, nw;
        tail_word *batch=local;
        tail_group *pool=local_groups;
        if (d->lattice) {
            if (!collect_tails(d,input,i,n,&all,&capacity,&nw)) { ok=false; break; }
            batch=all;
        } else {
            matches range=zc_matches(d,input+i,k);
            size_t need=tail_capacity(d,range);
            if (range.sys.begin==range.sys.end && need==TOP_WORDS) continue;
            if (need>TOP_WORDS) {
                batch=zc_search_grow(d,all,&capacity,need,sizeof(*batch));
                if (!batch) { ok=false; break; }
                all=batch;
            }
            nw=top_words(d,range,batch);
            for (size_t a=0; a<nw; ++a) batch[a].prior=batch[a].full.prw;
        }
        if (!nw) continue;
        if (nw>TOP_WORDS) {
            pool=zc_search_grow(d,merged,&group_cap,nw,sizeof(*pool));
            if (!pool) { ok=false; break; }
            merged=pool;
        }
        nw=group_words(batch,nw,k,d->probe || !d->tuning.separate_continuation,pool,&ng);
        if (!nw) continue;
        const state *top[TOP_STATES];
        const state **states=top;
        size_t ns=d->rows[i].count;
        if (order==ZC_TOP_STATES) ns=top_states(&d->rows[i],top);
        else {
            if (!zc_sorted_states(d,d->rows+i,order)) { ok=false; break; }
            states=d->front;
        }
        for (size_t j = 0; j < ns; ++j) {
            const state *s = states[j];
            for (size_t g = 0; g < ng; ++g) {
                pool[g].mass=0;
                pool[g].best=-1; // 機率全為零時也要保留第一筆的讀音索引。
            }
            for (size_t a = 0; a < nw; ++a) {
                const tail_word *w = &batch[a];
                double bi = zc_lm_bi(d->lm, s->id, w->id);
                double discount=!d->probe && w->full.length>k && d->tuning.continuation>0 ?
                                d->tuning.continuation : 1;
                double p=zc_word_prob(d,s->seg.entry,w->full,w->uni,bi,false,NULL)
                         * (w->prior * discount);
                tail_group *group=pool+w->group;
                group->mass+=p;
                if (p>group->best) { group->best=p; group->index=w->index; }
            }
            for (size_t g = 0; g < ng; ++g) {
                if (!pool[g].longer) continue;
                zc_entry display = pool[g].display;
                if (!zc_allowed(d,i,k,display)) continue;
                double score = zc_score_log(pool[g].mass) - zc_penalty(d->rows,i,k,display);
                if (d->local_count) score=zc_local_score(d,i,s->seg.entry,display,score);
                bool capped=false;
                if (n>=2 && k<=2)
                    score=zc_cap_repeat(&repeat,d,input,n-2,s,display,score,&capped);
                zc_segment seg={i,n,display,true,pool[g].index};
                if (visit) visit(ctx,s,seg,score,capped);
                else if (!winner->prev || score+s->score>winner->score)
                    *winner=(state){.seg=seg,.score=score+s->score,.prev=s};
            }
        }
    }
    if (repeat.failed) ok=false;
    zc_repeat_free(&repeat);
    free(all);
    free(merged);
    return ok;
}

bool zc_explain_segment(const zc_decoder *d, const zc_syllable *input, zc_entry left,
                         zc_segment segment, zc_contribution_visitor visit, void *ctx,
                         double *log_score) {
    if (!d || !input || !visit || !log_score || segment.end<=segment.start) return false;
    size_t k=segment.end-segment.start;
    tail_word words[TOP_WORDS];
    size_t count=1;
    if (segment.partial) {
        // 同一個 TopM 詞池、分組和多讀音取捨，不能只列最高分的完整詞。
        matches it=zc_matches(d,input+segment.start,k);
        if (tail_capacity(d,it)>TOP_WORDS) return false;
        count=top_words(d,it,words);
        for (size_t i=0; i<count; ++i) words[i].prior=words[i].full.prw;
        tail_group groups[TOP_WORDS];
        size_t ng;
        count=group_words(words,count,k,!d->tuning.separate_continuation,groups,&ng);
    } else {
        zc_entry e=segment.entry;
        uint32_t id=zc_lm_entry_id(d->lm,e);
        words[0]=(tail_word){.full=e,.id=id,.uni=zc_prior(d,e,id)};
    }
    uint32_t prev=zc_lm_entry_id(d->lm,left);
    double sum=0;
    for (size_t i=0; i<count; ++i) {
        tail_word w=words[i];
        if (segment.partial && !zc_same(zc_slice(w.full,0,k),segment.entry)) continue;
        double p=zc_model_prob(d->personal,w.uni,zc_lm_bi(d->lm,prev,w.id));
        double continuation=w.full.length>k && d->tuning.continuation>0 ? d->tuning.continuation : 1;
        double mass=p*w.full.prw*continuation;
        if (!visit(ctx,w.full,p,continuation,mass)) return false;
        sum+=mass;
    }
    if (!(sum>0)) return false;
    *log_score=zc_score_log(sum);
    return true;
}

// 只比對已打出的音節。未輸入後續讀音時，同一詞面取相符紀錄中的最大值。
// 補全固定延伸到句尾，原本要求右鄰的更正在這裡不生效。
static void completion_usage(const zc_decoder *d, const zc_syllable *s, size_t n,
                             size_t at, tail_word *words, size_t count) {
    if (!count || n-at > MAX_CORRECTION) return;
    const zc_personal *p=d->personal;
    bool untoned=zc_has_untoned(d,n);
    const char *left = at && zc_legal(s+at-1) ? s[at-1].text : "";
    size_t len = strlen(left);
    for (node *x = p->fields[CORRECTIONS].head; x; x = x->next) {
        if (untoned) {
            if (!zc_match_correction(d,x->key,at,n)) continue;
        } else {
            const char *k = x->key;
            size_t i = at;
            while (i < n) {
                size_t bytes = strlen(s[i].text);
                if (strncmp(k,s[i].text,bytes)) break;
                k += bytes;
                if (*k != ' ' && *k != '\t') break;
                ++i;
                if (*k == '\t') break;
                ++k;
            }
            if (i != n) continue;
            const char *a = strchr(k,'\t');
            if (!a || strncmp(a+1,left,len) || a[len+1] != '\t' || a[len+2]) continue;
        }
        const correction *c = (const correction *)x->v->data;
        if (zc_personal_forgotten(p,c->word)) continue;
        evidence u = decayed(c->usage,p->now);
        for (size_t j = 0; j < count; ++j)
            if (zc_same(words[j].full,text(c->word)))
                words[j].evidence = fmax(words[j].evidence,u.recent+u.lasting);
    }
}

bool zc_complete_at(const zc_decoder *d, const zc_syllable *input, size_t length, size_t start,
                 const zc_entry *left, const zc_entry *display, zc_completion *out) {
    if (!out) return false;
    *out = (zc_completion){0};
    if (start >= length || length > SIZE_MAX/sizeof(row)) return false;
    size_t n = length-start;
    if (!d || !input || !n || n > zc_limit(d) || (!display && n < 2) ||
        (display && (!display->surface || !display->bytes)) || (left && !left->surface))
        return false;
    bool roots=zc_lex_roots(d->lex);
    for (size_t i = 0; i < length; ++i)
        if (!(roots ? zc_root_code(input+i) : zc_valid(input+i))) return false;
    uint32_t prev = left ? zc_lm_find(d->lm, left->surface, left->bytes)
                         : zc_lm_find(d->lm, "<s>", 3);
    tail_word local[TOP_WORDS], *words=NULL;
    size_t count, cap=0;
    if (d->lattice) {
        if (!collect_tails(d,input,start,length,&words,&cap,&count)) {
            free(words);
            return false;
        }
    } else {
        matches it=zc_matches(d,input+start,n);
        size_t need=tail_capacity(d,it);
        words=need>TOP_WORDS ? calloc(need,sizeof(*words)) : local;
        if (!words) return false;
        count=top_words(d,it,words);
        for (size_t i=0; i<count; ++i) words[i].prior=words[i].full.prw;
    }
    row *choices = NULL;
    if (d->personal && (d->personal->fields[CORRECTIONS].used || d->local_count)) {
        choices = calloc(length,sizeof(*choices));
        if (!choices) { if (words!=local) free(words); return false; }
        zc_choices(d,input,length,choices);
    }
    if (choices) completion_usage(d,input,length,start,words,count);
    double total = 0, observations = 0, mass = 0;
    size_t used = 0;
    for (size_t i = 0; i < count; ++i) {
        tail_word w = words[i];
        if (display) {
            if (!zc_same(zc_slice(w.full, 0, n), *display)) continue;
        } else if (w.full.length <= n || w.full.correction || w.full.rare) continue;
        size_t j = 0;
        while (j < used && !zc_same(words[j].full, w.full)) ++j;
        if (j < used && words[j].prior >= w.prior) continue;
        // 補全比較詞群內的先驗占比，不對較長詞套用句尾解碼的折扣。
        double p, evidence;
        if (!left && (d->after_number || d->document_weight)) zc_context_completion(d,w.full,w.id,w.uni,&p,&evidence);
        else {
            p=*d->lone.text ? zc_model_prob(d->personal,zc_char_uni(d,w.full,w.uni),0)
                            : zc_model_prob(d->personal,w.uni,zc_lm_bi(d->lm,prev,w.id));
            evidence=zc_evidence(d->personal,left ? *left : zc_bos(),w.full);
        }
        // decode.ExplicitEvidence：至少兩個已輸入音節才給兩倍補全先驗強度。
        if (n>=2 && d->personal && zc_custom_has(d->personal->custom,w.full)) evidence+=10;
        double factor = choices ? exp(-zc_penalty(choices,start,n,w.full)) : 1;
        w.uni = p*w.prior*factor;
        w.evidence = factor*(evidence+w.evidence);
        words[j] = w;
        if (j == used) ++used;
    }
    free(choices);
    for (size_t i = 0; i < used; ++i) {
        mass += words[i].uni * (words[i].full.length>n && d->tuning.continuation>0 ? d->tuning.continuation : 1);
        total += words[i].uni;
        observations += words[i].evidence;
    }
    for (size_t i = 0; i < used; ++i) {
        // 補全信心用系統先驗和使用證據，不能再把學過的詞頻算一次。
        double confidence = (words[i].evidence + 5*words[i].uni/total) / (observations + 5);
        if (confidence > out->confidence)
            *out = (zc_completion){words[i].full, words[i].index, confidence, mass};
    }
    if (words!=local) free(words);
    return out->confidence > 0;
}

bool zc_complete(const zc_decoder *d, const zc_syllable *input, size_t n,
                 const zc_entry *left, const zc_entry *display, zc_completion *out) {
    return zc_complete_at(d,input,n,0,left,display,out);
}
