#include "rerank.h"
#include "repeat.h"
#include "tokens.h"
#include <math.h>

enum { TOP=8, CACHE_LIMIT=128, TEXT_BYTES=4*ZC_SEQ_MAX };

struct zc_score_cache {
    zc_score_cache *next;
    double scores[ZC_SEQ_CANDIDATES];
    size_t bytes;
    char key[];
};

static void clear_scores(zc_ranking *r) {
    while (r->cached) {
        zc_score_cache *next=r->cached->next;
        free(r->cached);
        r->cached=next;
    }
    r->used=0;
}

void zc_ranking_reset(zc_ranking *r) {
    clear_scores(r);
    free(r->shown);
    *r=(zc_ranking){0};
}

// 暫存目前顯示的字與原讀音。不可讓詞條指標跨過其他欄位的個人模型更新。
void zc_remember_display(zc_ranking *r, const zc_syllable *input, size_t n,
                         const segment *path, size_t count) {
    r->length=0;
    if (!n) return;
    zc_shown *shown=zc_grow(r->shown,&r->capacity,n,sizeof(*shown));
    if (!shown) return;
    r->shown=shown;
    memset(shown,0,n*sizeof(*shown));
    for (size_t i=0; i<count; ++i) {
        segment g=path[i];
        if (g.partial || g.e.correction || g.source==ZC_SKIP) continue;
        size_t j=g.start;
        for (; j<g.end; ++j) {
            zc_entry ch=zc_slice(g.e,j-g.start,j-g.start+1);
            if (!ch.bytes || ch.bytes>4) break;
            shown[j].reading=input[j];
            memcpy(shown[j].ch,ch.surface,ch.bytes);
        }
        if (j==g.end) shown[g.start].span=g.end-g.start;
    }
    r->length=n;
}

// 只保留評分器真正看得到的末 64 字。組字裡的標點也屬於下一段的前文。
static const char *context(const char *document, size_t limit, const segment *path, size_t count, char *end) {
    char *start=end-4*ZC_SEQ_CONTEXT;
    *end=0;
    size_t left=limit<ZC_SEQ_CONTEXT ? limit : ZC_SEQ_CONTEXT;
    while ((count || *document) && left) {
        zc_entry e;
        if (count) e=path[--count].e;
        else { e=text(document); document=""; }
        size_t i=e.bytes;
        while (i && left) {
            --i;
            while (i && (e.surface[i]&0xc0)==0x80) --i;
            --left;
        }
        if (e.bytes-i>(size_t)(end-start)) return end;
        end-=e.bytes-i;
        memcpy(end,e.surface+i,e.bytes-i);
    }
    return end;
}

// 模型只讀前文、讀音與依序排列的候選文字。統計分數與否決規則每次重算。
// 成功結果只重用到這次組字結束，評分失敗一律不快取。
static bool score(zc_ranking *r, const zc_sequence *model, const zc_seq_request *q, double *out) {
    char key[4*ZC_SEQ_CONTEXT+4+ZC_SEQ_MAX*(sizeof(zc_syllable)+1)+ZC_SEQ_CANDIDATES*(TEXT_BYTES+1)];
    char *p=key;
    *p++=(char)q->length;
    *p++=(char)q->count;
    *p++=(char)(q->text_only | (q->digit_before<<1));
    size_t bytes=strlen(q->context)+1;
    memcpy(p,q->context,bytes);
    p+=bytes;
    for (size_t i=0; i<q->length; ++i) {
        *p++=(char)(!q->tone_known || q->tone_known[i]);
        size_t len=strlen(q->reading[i].text)+1;
        memcpy(p,q->reading[i].text,len);
        p+=len;
    }
    for (size_t i=0; i<q->count; ++i) {
        size_t len=strlen(q->candidates[i].text)+1;
        memcpy(p,q->candidates[i].text,len);
        p+=len;
    }
    bytes=(size_t)(p-key);
    for (zc_score_cache *c=r->cached; c; c=c->next)
        if (c->bytes==bytes && !memcmp(c->key,key,bytes)) {
            memcpy(out,c->scores,q->count*sizeof(double));
            return true;
        }
    if (!zc_score_sequence(model,q,out)) return false;
    if (r->used==CACHE_LIMIT) clear_scores(r);
    zc_score_cache *c=malloc(sizeof(*c)+bytes);
    if (c) {
        c->bytes=bytes;
        memcpy(c->key,key,bytes);
        memcpy(c->scores,out,q->count*sizeof(double));
        c->next=r->cached;
        r->cached=c;
        ++r->used;
    }
    return true;
}

static bool append_extra(zc_decoder *d, const zc_reading_row *lat, size_t n, size_t k,
                         double penalty, zc_ranked *rows, size_t *count) {
    zc_ranked extra[TOP];
    size_t size;
    if (zc_nbest_lattice(d,lat,n,NULL,8,0,true,k,extra,&size)!=ZC_DECODE_OK) return false;
    for (size_t i=0; i<size && *count<ZC_SEQ_CANDIDATES; ++i) {
        size_t j=0;
        while (j<*count && strcmp(rows[j].text,extra[i].text)) ++j;
        if (j<*count) continue;
        extra[i].score-=penalty;
        rows[(*count)++]=extra[i];
    }
    return true;
}

// 上一次顯示的前段可能被其他同音組合擠出前八名。依原讀音鎖住整段和放開末詞各取兩筆。
static bool extend_shown(const zc_ranking *r, zc_decoder *d, const zc_reading_row *lat,
                         const zc_syllable *ys, size_t start, size_t n, zc_ranked *rows, size_t *count) {
    size_t starts[ZC_SEQ_MAX], used=0;
    zc_entry locks[ZC_SEQ_MAX]={0};
    for (size_t i=0; i<n && start+i<r->length; ++i) {
        const zc_shown *g=r->shown+start+i;
        if (!g->span || g->span>n-i) continue;
        size_t j=0;
        while (j<g->span && !strcmp(g[j].reading.text,ys[i+j].text)) ++j;
        if (j==g->span && i+j<n) {
            starts[used++]=i;
            for (size_t t=0; t<j; ++t) locks[i+t]=text(g[t].ch);
            // 整詞可併入更長的詞，不能拆成數個同字的短詞來提高延伸分數。
            locks[i].length=(uint8_t)j;
        } else if (j==g->span && i+j==n) starts[used++]=n;
    }
    const zc_entry *saved=d->locks;
    bool ok=true;
    for (size_t step=0; used && step<2; ++step) {
        size_t at=starts[--used];
        if (at==n && !used) break;
        d->locks=locks;
        if (!append_extra(d,lat,n,2,0,rows,count)) { ok=false; break; }
        if (at==n) break;
        memset(locks+at,0,(n-at)*sizeof(*locks));
    }
    d->locks=saved;
    return ok;
}

static bool encodable(const zc_vocab *v, const char *word) {
    const char *end=word+strlen(word);
    while (word<end) {
        uint32_t scalar;
        if (!zc_next_scalar(&word,end,&scalar) || zc_char_id(v,scalar)==UNK) return false;
    }
    return true;
}

// 已手選的多字詞不換成從未選過的寫法。若首選靠長期讀音習慣才勝出，
// 神經分差大於 10 時可以改選。語境更正只比較總成本，跨分詞逐字對齊。
static void veto(zc_decoder *d, const zc_syllable *ys, size_t n, zc_ranked *rows, size_t count,
                 const double *scores, double weight, bool *blocked) {
    const zc_personal *p=d->personal;
    zc_entry full[ZC_SEQ_CANDIDATES];
    for (size_t i=0; i<count; ++i) full[i]=text(rows[i].text);
    zc_choices(d,ys,n,d->rows);
    double base=zc_penalty(d->rows,0,n,full[0]);
    for (size_t i=1; i<count; ++i) {
        blocked[i]=(rows[i].nonword_repeat && !rows[0].nonword_repeat) ||
                   (rows[i].weak_prefix && !rows[0].weak_prefix) ||
                   zc_penalty(d->rows,0,n,full[i])>base+1e-9;
    }
    for (size_t a=0; a<n; ++a) {
        char key[ZC_SEQ_MAX*sizeof(zc_syllable)]={0};
        for (size_t b=a+1; b<=n && b-a<=zc_limit(d); ++b) {
            if (b>a+1) strcat(key," ");
            strcat(key,ys[b-1].text);
            if (b==a+1) continue;
            zc_entry word=zc_slice(full[0],a,b);
            bool keep=zc_same(word,text("什麼"));
            bool picked=lookup(p,READINGS,word,text(key)) || zc_custom_has_reading(p->custom,word,key);
            if (!keep && !picked && !p->fields[CONFIRMED].used) continue;
            double lift=0;
            for (size_t j=0; p->fields[CONFIRMED].used && j<rows[0].count; ++j) {
                zc_segment g=rows[0].segments[j];
                if (g.start!=a || g.end!=b || g.partial || d->rows[a].longest>b-a) continue;
                lift=zc_reading_lift(p,d->lm,ys+a,g.entry);
                if (j) {
                    zc_segment left=rows[0].segments[j-1];
                    if (d->rows[left.start].longest>left.end-left.start)
                        lift=zc_observed(p,left.entry,g.entry) ? 2*lift : 0;
                }
            }
            bool habit=false;
            for (size_t i=1; lift>0 && i<count; ++i)
                if (!zc_same(word,zc_slice(full[i],a,b)) && rows[0].score-rows[i].score<=lift) habit=true;
            for (size_t i=1; i<count; ++i) {
                zc_entry alt=zc_slice(full[i],a,b);
                if (blocked[i] || zc_same(word,alt)) continue;
                bool chose=lookup(p,READINGS,alt,text(key)) || zc_custom_has_reading(p->custom,alt,key);
                blocked[i]=(keep && !(chose && zc_same(alt,text("甚麼")))) ||
                           (habit ? weight*(scores[i]-scores[0])<=10 : picked && !chose);
            }
        }
    }
}

static bool matches_display(const zc_path *path, const char *word) {
    size_t left=strlen(word);
    for (size_t i=0; i<path->count; ++i) {
        zc_entry e=path->segments[i].entry;
        if (e.bytes>left || memcmp(word,e.surface,e.bytes)) return false;
        word+=e.bytes;
        left-=e.bytes;
    }
    return !left;
}

static bool supported(const zc_ranked *row, bool partial) {
    for (size_t i=0; i<row->count; ++i) {
        zc_segment g=row->segments[i];
        if (g.entry.correction || (!partial && g.partial)) return false;
    }
    return true;
}

// 簡拼的按鍵可能只有完整讀音的開頭，先從統計首選取得要保留的拼法。
// 九宮格可用文字評分挑拼法，簡拼一律保留首選拼法。同音異調仍可重排。
static bool same_spelling(const zc_decoder *d, const zc_ranked *row,
                          const zc_reading_mask *mask, bool spellings,
                          zc_syllable *first, bool record) {
    for (size_t i=0; i<row->count; ++i) {
        zc_segment g=row->segments[i];
        for (size_t j=g.start; j<g.end; ++j) {
            if (!mask->abbreviated[j] && (!mask->nine[j] || spellings)) continue;
            zc_syllable y;
            if (g.partial || !zc_personal_reading(d->personal,g.reading_index,j-g.start,&y)) return false;
            zc_strip_tone(&y);
            if (record) first[j]=y;
            else if (strcmp(first[j].text,y.text)) return false;
        }
    }
    return true;
}

void zc_rerank(zc_ranking *r, const zc_rerank_options *opt, zc_decoder *d,
               const zc_reading_row *lat, const zc_syllable *input, size_t n,
               const zc_reading_mask *mask, const char *document,
               const segment *before, size_t count, size_t start, bool last, zc_path *path) {
    if (!opt || (!opt->observe && (!opt->model.vocab || !opt->model.score)) || !n || n>ZC_SEQ_MAX ||
        (opt->model.neutral_count && !opt->model.neutral)) return;
    // 逐音節評測只凍結整段候選。字面注音隔開的局部請求不代表整個輸入。
    if (opt->observe && (start || !last)) return;
    char buf[4*ZC_SEQ_CONTEXT+1];
    const char *ctx=context(document,opt->context_runes,before,count,buf+sizeof(buf)-1);
    // 單字前只有整數時，讓「3 枚」和「3枚」採用相同的模型前文。
    bool digits_only=n==1 && d->after_number && d->number_width!=ZC_UNSEEN_ID &&
                     !ctx[strspn(ctx,"0123456789 ")];
    if (digits_only && d->number_end!=ZC_UNSEEN_ID && *ctx && buf[sizeof(buf)-2]==' ')
        buf[sizeof(buf)-2]=0;
    if (n==1 && (!*ctx || !opt->model.text_mode || opt->text_weight<=0)) return;
    zc_hypothesis exact[ZC_SEQ_MAX];
    zc_reading_row lattice[ZC_SEQ_MAX];
    zc_syllable base;
    int tone=0;
    bool unknown=false, nine=false, abbreviated=false;
    for (size_t i=0; i<n; ++i) {
        unknown |= !mask->known[i];
        nine |= mask->nine[i];
        abbreviated |= mask->abbreviated[i];
        if (mask->abbreviated[i] && !zc_legal(input+i)) return;
        if ((unknown && !opt->model.unknown_tones) || !zc_valid(input+i)) return;
        base=input[i];
        tone=zc_strip_tone(&base);
        if (!opt->observe && !zc_base_id(opt->model.vocab,base.text)) return;
        exact[i]=(zc_hypothesis){input[i],0};
        lattice[i]=lat ? lat[i] : (zc_reading_row){exact+i,1,false,false,{0}};
    }
    zc_ranked *rows=calloc(ZC_SEQ_CANDIDATES,sizeof(*rows));
    if (!rows) return;
    size_t size=0;
    if (zc_nbest_lattice(d,lattice,n,NULL,8,0,true,TOP,rows,&size)!=ZC_DECODE_OK ||
        !size || !matches_display(path,rows[0].text) ||
        !extend_shown(r,d,lattice,input,start,n,rows,&size)) goto done;
    if (mask->known[n-1] && opt->model.neutral_expand && opt->neutral_penalty>0 && tone!=5 &&
        zc_expand_neutral(&opt->model,input[n-1])) {
        strcat(base.text,"˙");
        exact[n-1].reading=base;
        lattice[n-1]=(zc_reading_row){exact+n-1,1,false,false,{0}};
        if (!append_extra(d,lattice,n,TOP,opt->neutral_penalty,rows,&size)) goto done;
        // 上一輪搜尋改用了輕聲。讀音習慣的保護範圍由原音的完整詞決定。
        if (d->personal->fields[CONFIRMED].used) {
            d->lattice=lat;
            zc_prepare_mass(d,input,n);
            d->lattice=NULL;
        }
    }
    zc_seq_candidate candidates[ZC_SEQ_CANDIDATES];
    size_t kept=0;
    for (size_t i=0; i<size; ++i) {
        if (!opt->observe && !encodable(opt->model.vocab,rows[i].text)) {
            if (!i) goto done;
            continue;
        }
        if (!supported(rows+i,opt->model.allow_partial)) goto done;
        if (kept!=i) rows[kept]=rows[i];
        zc_ranked *g=rows+kept;
        candidates[kept++]=(zc_seq_candidate){g->text,{g->segments,g->count,g->score}};
    }
    bool spellings=nine && n>=2 && opt->model.text_any_length;
    zc_seq_request q={.context=ctx,.reading=input,.length=n,.candidates=candidates,.count=kept,
                      .tone_known=unknown ? mask->known : NULL,.tone_count=unknown ? n : 0,
                      .allow_partial=opt->model.allow_partial,.text_only=n==1 || spellings};
    q.digit_before=opt->digit_context && opt->context_runes && mask->digit_before && !*ctx &&
                   !q.text_only && n>=2 && !start;
    if (kept<2) goto done;
    if (opt->observe) {
        opt->observe(opt->model.host,&q);
        goto done;
    }
    double scores[ZC_SEQ_CANDIDATES];
    if (!score(r,&opt->model,&q,scores)) goto done;
    double weight=n==1 ? opt->text_weight : (*ctx || q.digit_before) ? opt->weight : fmin(opt->weight,n<=3 ? 0.5 : 1);
    // 只有數字、沒有文字前文時，單字模型容易把各位數都當作同一種搭配。
    // 詞庫已觀察到這個位數與首選的搭配，採用短句缺前文時的權重上限。
    if (digits_only &&
        zc_lm_bi(d->lm,d->number_width,zc_lm_find(d->lm,rows[0].text,strlen(rows[0].text)))>0)
        weight=fmin(weight,0.5);
    bool blocked[ZC_SEQ_CANDIDATES]={0};
    veto(d,input,n,rows,kept,scores,weight,blocked);
    if (abbreviated || (nine && !spellings)) {
        zc_syllable first[ZC_SEQ_MAX]={0};
        if (!same_spelling(d,rows,mask,spellings,first,true)) goto done;
        for (size_t i=1; i<kept; ++i)
            blocked[i]|=!same_spelling(d,rows+i,mask,spellings,first,false);
    }
    zc_decision decision=zc_decide(candidates,kept,scores,weight,n==1 ? opt->text_margin : opt->margin,blocked);
    zc_ranked *winner=rows+decision.winner;
    // 模型換了字但領先不多時，提示列回原句，讓使用者能選回去。其餘情況列分數接近的次佳候選。
    size_t second=decision.second;
    bool close=second!=SIZE_MAX && decision.gap<opt->hint_gap;
    if (decision.winner && decision.gain<1.5*opt->hint_gap && supported(rows,false)) {
        second=0;
        close=true;
    }
    if (last && opt->hint_gap>0 && close && supported(rows+second,false)) {
        r->hint=rows[second];
        r->hint_at=start;
        strcpy(r->replacement,winner->text);
        // 只保留位置與複製的文字，提示可能跨過其他欄位的學習。
        for (size_t i=0; i<r->hint.count; ++i) r->hint.segments[i].entry=(zc_entry){0};
    }
    if (decision.winner) {
        memcpy(d->path,winner->segments,winner->count*sizeof(*d->path));
        *path=(zc_path){d->path,winner->count,winner->score};
    }
done:
    free(rows);
}
