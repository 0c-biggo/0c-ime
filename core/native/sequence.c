#include "tokens.h"
#include <math.h>
#include <stdlib.h>
#include <string.h>

enum {
    MAX_ROWS = 2*ZC_SEQ_CANDIDATES,
    // BOS、前文、SEP、共用讀音，其後每支各有末音、OUT 與每個候選的真前綴。
    MAX_NODES = 2+ZC_SEQ_CONTEXT+ZC_SEQ_MAX-1+4+MAX_ROWS*(ZC_SEQ_MAX-1)
};
typedef struct {
    int64_t id, base, tone, kind, pos;
    size_t parent;
} seq_node;
typedef struct {
    seq_node nodes[MAX_NODES];
    int64_t encoded[ZC_SEQ_CANDIDATES][ZC_SEQ_MAX];
    size_t projection[MAX_NODES], targets[MAX_ROWS][ZC_SEQ_MAX];
    size_t shared, length, projections, rows, n;
} seq_tree;

int zc_strip_tone(zc_syllable *s) {
    static const char *const marks[]={"","","ˊ","ˇ","ˋ","˙"};
    size_t n=strlen(s->text);
    for (int t=2; t<=5; ++t) {
        if (n>=2 && !strcmp(s->text+n-2,marks[t])) {
            s->text[n-2]=0;
            return t;
        }
    }
    return 1;
}

bool zc_expand_neutral(const zc_sequence *p, zc_syllable last) {
    if (p->neutral_expand) zc_strip_tone(&last);
    for (size_t i=0; i<p->neutral_count; ++i) {
        zc_syllable y=p->neutral[i];
        if (!zc_valid(&y)) continue;
        if (p->neutral_expand) zc_strip_tone(&y);
        if (!strcmp(y.text,last.text)) return true;
    }
    return false;
}

// 逐字對齊原候選與切詞，避免校正詞或不完整路徑只有一部分被評分。
static bool encode(const zc_vocab *v, const zc_seq_candidate *c, size_t n, bool partial, int64_t *ids) {
    zc_path path=c->path;
    if (!isfinite(path.score) || !path.segments || path.count>n || !c->text) return false;
    const char *start[ZC_SEQ_MAX+1]={c->text}, *end=c->text+strlen(c->text);
    for (size_t i=0; i<n; ++i) {
        uint32_t scalar;
        start[i+1]=start[i];
        if (!zc_next_scalar(&start[i+1],end,&scalar)) return false;
        ids[i]=zc_char_id(v,scalar);
        if (ids[i]==UNK) return false;
    }
    if (start[n]!=end) return false;
    size_t at=0;
    for (size_t i=0; i<path.count; ++i) {
        zc_segment g=path.segments[i];
        if (at!=g.start || at>=g.end || g.end>n || (g.partial && !partial) || g.entry.correction ||
            !g.entry.surface || (size_t)(start[g.end]-start[at])!=g.entry.bytes ||
            memcmp(g.entry.surface,start[at],g.entry.bytes)) return false;
        at=g.end;
    }
    return at==n;
}

static bool prefix(seq_tree *t, const zc_vocab *v, const char *ctx) {
    const char *end=ctx+strlen(ctx);
    int64_t ring[ZC_SEQ_CONTEXT];
    size_t n=0;
    while (ctx<end) {
        uint32_t scalar;
        if (!zc_next_scalar(&ctx,end,&scalar)) return false;
        ring[n++%ZC_SEQ_CONTEXT]=zc_char_id(v,scalar);
    }
    t->nodes[t->length++].id=BOS;
    for (size_t i=n>ZC_SEQ_CONTEXT ? n-ZC_SEQ_CONTEXT : 0; i<n; ++i)
        t->nodes[t->length++].id=ring[i%ZC_SEQ_CONTEXT];
    t->nodes[t->length++].id=SEP;
    return true;
}

// 一支只共用相同的候選字首。投影順序就是每個 OUT 和候選節點第一次被建立的順序。
static void branch(seq_tree *t, size_t count, int64_t base, int64_t tone) {
    size_t parent=SIZE_MAX, pos=t->shared;
    if (base) {
        parent=t->length++;
        t->nodes[parent]=(seq_node){PAD,base,tone,1,(int64_t)pos++,SIZE_MAX};
    }
    size_t root=t->length++;
    t->nodes[root]=(seq_node){OUT,0,0,0,(int64_t)pos++,parent};
    t->projection[t->projections++]=root;
    size_t first=t->rows, root_index=t->projections-1;
    for (size_t c=0; c<count; ++c) {
        size_t *row=t->targets[t->rows];
        row[0]=root_index;
        for (size_t j=1; j<t->n; ++j) {
            int64_t id=t->encoded[c][j-1];
            size_t k=first;
            for (; k<t->rows; ++k) {
                if (t->targets[k][j-1]==row[j-1] && t->encoded[k-first][j-1]==id) break;
            }
            if (k<t->rows) {
                row[j]=t->targets[k][j];
                continue;
            }
            row[j]=t->projections;
            t->projection[t->projections++]=t->length;
            t->nodes[t->length++]=(seq_node){id,0,0,2,(int64_t)(pos+j-1),t->projection[row[j-1]]};
        }
        ++t->rows;
    }
}

static bool prepare(seq_tree *t, const zc_sequence *p, const zc_seq_request *r) {
    size_t n=r->length;
    const char *ctx=r->context ? r->context : "";
    if (!r->reading || !r->candidates || r->count<2 || r->count>ZC_SEQ_CANDIDATES ||
        r->allow_partial!=p->allow_partial || (p->neutral_count && !p->neutral) ||
        !n || n>ZC_SEQ_MAX ||
        (r->text_only ? (n==1 ? !p->text_mode || !*ctx : !p->text_any_length) : n<2) ||
        (r->tone_known && r->tone_count!=n) || (r->digit_before && (*ctx || r->text_only))) return false;
    t->n=n;
    for (size_t i=0; i<r->count; ++i) {
        const zc_seq_candidate *c=r->candidates+i;
        if (!encode(p->vocab,c,n,p->allow_partial,t->encoded[i])) return false;
        for (size_t j=0; j<i; ++j) if (!strcmp(c->text,r->candidates[j].text)) return false;
    }
    if (!prefix(t,p->vocab,r->digit_before ? "1" : ctx)) return false;
    int64_t base=0, tone=0;
    for (size_t i=0; i<n; ++i) {
        bool known=!r->tone_known || r->tone_known[i];
        if (!known && !p->unknown_tones) return false;
        if (r->text_only) continue;
        zc_syllable y=r->reading[i];
        if (!zc_valid(&y)) return false;
        tone=zc_strip_tone(&y);
        if (!known) tone=0;
        base=zc_base_id(p->vocab,y.text);
        if (!base) return false;
        if (i+1<n) t->nodes[t->length++]=(seq_node){PAD,base,tone,1,0,SIZE_MAX};
    }
    t->shared=t->length;
    for (size_t i=0; i<t->shared; ++i) t->nodes[i].pos=(int64_t)i;
    branch(t,r->count,base,tone);
    if (tone && tone!=5 && zc_expand_neutral(p,r->reading[n-1])) branch(t,r->count,base,5);
    return true;
}

static void put(uint8_t **at, uint64_t x) {
    for (unsigned i=0; i<8; ++i) *(*at)++=(uint8_t)(x>>(8*i));
}

static bool score_tree(const seq_tree *t, const zc_sequence *p, size_t count, double *scores) {
    size_t l=t->length, n=t->n, rows=t->rows;
    size_t bytes=8*(4+5*l+t->projections+2*rows*n)+l*l;
    uint8_t *buf=calloc(bytes,1);
    if (!buf) return false;
    uint8_t *at=buf;
    put(&at,l);
    put(&at,t->projections);
    put(&at,rows);
    put(&at,n);
    for (size_t i=0; i<l; ++i) put(&at,t->nodes[i].id);
    for (size_t i=0; i<l; ++i) put(&at,t->nodes[i].base);
    for (size_t i=0; i<l; ++i) put(&at,t->nodes[i].tone);
    for (size_t i=0; i<l; ++i) put(&at,t->nodes[i].kind);
    for (size_t i=0; i<l; ++i) put(&at,t->nodes[i].pos);
    for (size_t i=0; i<t->projections; ++i) put(&at,t->projection[i]);
    for (size_t i=0; i<rows; ++i)
        for (size_t j=0; j<n; ++j) put(&at,t->targets[i][j]);
    for (size_t i=0; i<rows; ++i)
        for (size_t j=0; j<n; ++j) put(&at,t->encoded[i%count][j]-TARGET_OFFSET);
    for (size_t q=0; q<l; ++q) {
        uint8_t *mask=at+q*l;
        memset(mask,1,q<t->shared ? q+1 : t->shared);
        if (q>=t->shared)
            for (size_t a=q; a!=SIZE_MAX; a=t->nodes[a].parent) mask[a]=1;
    }
    float raw[MAX_ROWS];
    size_t got=p->score(p->host,buf,bytes,raw,rows);
    free(buf);
    if (got!=rows) return false;
    for (size_t i=0; i<rows; ++i) if (!isfinite(raw[i])) return false;
    for (size_t i=0; i<count; ++i)
        scores[i]=rows>count && raw[i+count]>raw[i] ? raw[i+count] : raw[i];
    return true;
}

bool zc_score_sequence(const zc_sequence *p, const zc_seq_request *r, double *scores) {
    if (!p || !p->score || !p->vocab || !r || !scores) return false;
    seq_tree *t=calloc(1,sizeof(*t));
    bool ok=t && prepare(t,p,r) && score_tree(t,p,r->count,scores);
    free(t);
    return ok;
}

zc_decision zc_decide(const zc_seq_candidate *rows, size_t count, const double *scores,
                      double weight, double margin, const bool *vetoed) {
    zc_decision d={0,SIZE_MAX,0,0};
    if (!rows || !count || count>ZC_SEQ_CANDIDATES || !scores || !isfinite(weight) || weight<=0 ||
        !isfinite(margin) || margin<0) return d;
    size_t best=0;
    double fused[ZC_SEQ_CANDIDATES];
    for (size_t i=0; i<count; ++i) {
        if (i && vetoed && vetoed[i]) continue;
        fused[i]=rows[i].path.score+weight*scores[i];
        if (!isfinite(fused[i])) return d;
        if (fused[i]>fused[best]) best=i;
    }
    if (fused[best]-fused[0]>margin) d.winner=best;
    d.gain=fused[d.winner]-fused[0];
    for (size_t i=0; i<count; ++i) {
        if (i==d.winner || (i && vetoed && vetoed[i])) continue;
        if (d.second==SIZE_MAX || fused[i]>fused[d.second]) d.second=i;
    }
    if (d.second!=SIZE_MAX) d.gap=fused[d.winner]-fused[d.second];
    return d;
}
