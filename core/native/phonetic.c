// 句尾近音提示只比較系統機率，避免被動提交幾次錯字後提示就消失。
#include "session_internal.h"
#include "adapt.h"
#include "system_lex.h"
#include <math.h>

static double probability(const zc_session *s, zc_entry left, zc_entry word, bool document) {
    const zc_lm *lm=s->d->lm;
    uint32_t l=zc_lm_find(lm,left.surface,left.bytes), w=zc_lm_find(lm,word.surface,word.bytes);
    double mu=s->model->mu, prior=(1-mu)*zc_prior(s->d,word,w);
    double p=mu*zc_lm_bi(lm,l,w)+prior;
    double weight=s->opt.document_weight;
    if (document && weight>0 && weight<=1 && *s->confirmed.word) {
        uint32_t id=zc_lm_find(lm,s->confirmed.word,strlen(s->confirmed.word));
        p=(1-weight)*p+weight*(mu*zc_lm_bi(lm,id,w)+prior);
    }
    return p;
}

static bool known(const zc_lexicon *lex, const zc_syllable *ys, size_t n, zc_entry word) {
    zc_range r=zc_system_find(lex,ys,n,false);
    for (size_t i=r.begin; i<r.end; ++i) {
        zc_entry e;
        if (zc_system_entry(lex,i,&e) && !e.correction && zc_same(e,word)) return true;
    }
    return false;
}

// 可包住手選的字，但字和選定的讀音都必須相同。
static bool compatible(const zc_session *s, size_t at, zc_entry word, const zc_syllable *ys) {
    for (size_t i=at; i<s->n; ++i) {
        const cell *c=s->cells+i;
        if (!*c->fixed) continue;
        if (!zc_same(zc_slice(word,i-at,i-at+1),text(c->fixed))) return false;
        const char *reading=*c->locked_reading.text ? c->locked_reading.text : c->reading.text;
        if (strcmp(reading,ys[i-at].text)) return false;
    }
    return true;
}

bool zc_repair_hint(zc_session *s, size_t start) {
    size_t end=s->n;
    if (zc_limit(s->d)<4) return true;
    // 同一音節在不同長度的視窗中共用展開結果。只從完整詞的邊界開始。
    while (end-start>8) ++start;
    for (size_t i=start; i<end; ++i) {
        const cell *c=s->cells+i;
        if (c->changed || c->near_lock || *c->auto_match.text || !zc_legal(&c->reading)) start=i+1;
    }
    if (end-start<4) return true;
    zc_hypothesis edits[8][ZC_SYMBOL_READINGS];
    zc_syllable typed[8];
    zc_reading_row rows[8]={0};
    for (size_t i=start; i<end; ++i) typed[i-start]=s->cells[i].reading;
    zc_decoder d={.lex=s->d->lex,.personal=s->model,.lattice=rows,.max_cost=1};
    double gain=0;
    char replacement[4*8+1], target[4*8+1];
    size_t first=s->count;
    while (first && s->path[first-1].start>=start) --first;
    for (size_t i=first; i<s->count; ++i) {
        size_t at=s->path[i].start, n=end-at;
        if (n<4) break;
        if (*s->cells[at].fixed && !s->cells[at].span) continue;
        zc_entry left=i && !*s->cells[s->path[i-1].start].literal ? s->path[i-1].e : zc_bos();
        zc_entry prev=left;
        double original=0;
        char shown[4*8+1]={0};
        bool valid=true;
        for (size_t j=i; j<s->count; ++j) {
            segment g=s->path[j];
            if (zc_slice(g.e,0,g.end-g.start).bytes!=g.e.bytes) { valid=false; break; }
            strcat(shown,g.word);
            original+=log(probability(s,prev,g.e,!g.start));
            prev=g.e;
        }
        if (!valid || known(d.lex,typed+(at-start),n,text(shown))) continue;
        for (size_t j=at-start; j<end-start; ++j) {
            if (!rows[j].count) {
                rows[j].items=edits[j];
                rows[j].count=zc_symbol_readings(typed[j],edits[j]);
            }
        }
        zc_walk walk;
        zc_walk_init(&walk,&d,at-start,end-start);
        matches m;
        while (zc_walk_next(&walk,&d,typed,&m)) {
            if (m.length!=n || !walk.costs[n]) continue;
            zc_entry e;
            while (zc_next(&d,&m,&e)) {
                if (e.correction || e.rare || e.length!=n || zc_same(e,text(shown)) ||
                    zc_slice(e,0,n).bytes!=e.bytes || !compatible(s,at,e,m.input)) continue;
                double delta=log(probability(s,left,e,!at))-walk.costs[n]-original;
                if (!(delta>gain)) continue;
                gain=delta;
                s->repair_length=n;
                memcpy(s->repair_reading,m.input,n*sizeof(*m.input));
                strcpy(replacement,shown);
                memcpy(target,e.surface,e.bytes);
                target[e.bytes]=0;
            }
        }
    }
    if (!s->repair_length) return true;
    s->suggestion=join(replacement," → ",target);
    s->rewrite_offset=strlen(replacement)+strlen(" → ");
    return s->suggestion!=NULL;
}

// 只有接受時才暫存被替換的末段。原來的詞面字串交給撤銷紀錄持有，
// 未改動的前段仍由輸入框持有，繼續編輯後釋放紀錄。
struct zc_repair_undo {
    size_t at, count;
    cell cells[8];
    zc_syllable input[8];
    segment path[8];
};

void zc_forget_repair(zc_session *s) {
    struct zc_repair_undo *u=s->repair_undo;
    if (!u) return;
    for (size_t i=0; i<u->count; ++i) free(u->path[i].word);
    free(u);
    s->repair_undo=NULL;
}

static void remember(zc_session *s) {
    s->ranking.hint.count=0;
    if (s->opt.rerank && !s->privacy && !s->paused)
        zc_remember_display(&s->ranking,s->input,s->n,s->path,s->count);
}

bool zc_accept_repair(zc_session *s) {
    size_t n=s->repair_length;
    if (!n || n>s->n || s->privacy || s->paused || s->cursor!=s->n) return true;
    size_t at=s->n-n, first=s->count;
    while (first && s->path[first-1].start>=at) --first;
    const char *target=s->suggestion+s->rewrite_offset;
    if (first==s->count || s->path[first].start!=at || !compatible(s,at,text(target),s->repair_reading)) return true;
    struct zc_repair_undo *u=malloc(sizeof(*u));
    if (!u) return false;
    char *word=malloc(strlen(target)+1);
    if (!word) { free(u); return false; }
    strcpy(word,target);
    u->at=at;
    u->count=s->count-first;
    memcpy(u->path,s->path+first,u->count*sizeof(segment));
    memcpy(u->cells,s->cells+at,n*sizeof(cell));
    memcpy(u->input,s->input+at,n*sizeof(zc_syllable));
    if (!zc_lock_word(s,at,n,word,ZC_COMPLETION)) { free(word); free(u); return false; }
    for (size_t j=0; j<n; ++j) {
        cell *c=s->cells+at+j;
        c->near_lock=true;
        c->locked_reading=s->input[at+j]=s->repair_reading[j];
    }
    s->repair_undo=u;
    s->path[first]=(segment){.start=at,.end=s->n,.word=word,.e=text(word),.source=ZC_SKIP};
    s->path[first].e.index=SIZE_MAX;
    s->path[first].e.length=(uint8_t)n;
    s->count=first+1;
    s->preview=s->dirty=false;
    remember(s);
    return true;
}

bool zc_undo_repair(zc_session *s) {
    struct zc_repair_undo *u=s->repair_undo;
    if (!u) return false;
    size_t at=u->at, n=s->n-at;
    if (s->n!=u->path[u->count-1].end || !s->count || s->path[s->count-1].start!=at) {
        zc_forget_repair(s);
        return false;
    }
    free(s->path[--s->count].word);
    memcpy(s->path+s->count,u->path,u->count*sizeof(segment));
    s->count+=u->count;
    memcpy(s->cells+at,u->cells,n*sizeof(cell));
    memcpy(s->input+at,u->input,n*sizeof(zc_syllable));
    free(u);
    s->repair_undo=NULL;
    remember(s);
    return true;
}
