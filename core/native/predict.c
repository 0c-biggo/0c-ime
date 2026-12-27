#include "zigen.h"
#include "scalar.h"
#include "store.h"

void zc_set_document_weight(zc_session *s, double weight) {
    s->opt.document_weight=weight;
    if (*s->confirmed.word) s->dirty=true;
}

void zc_document_scoring(zc_session *s, size_t start) {
    double weight=s->opt.document_weight;
    const char *left=zc_english_left(s,start);
    if (left) weight=1;
    else if (!start && *s->confirmed.word && !s->privacy && !s->paused) left=s->confirmed.word;
    if (left && weight>0 && weight<=1) {
        s->d->document=text(left);
        s->d->document_id=zc_lm_find(s->d->lm,left,s->d->document.bytes);
        s->d->document_weight=weight;
    } else s->d->document_weight=0;
}

// 已確認的上次前文加上本次補完標點的繁體文字，只保留評分器看得到的尾端。
void zc_document_text(const zc_session *s, const char *word, zc_document *next) {
    size_t left=s->opt.rerank ? s->opt.rerank->context_runes : zc_by_char(s->opt.kind) ? 8 : 0; // 字根見 zc_lm_weigh
    if (s->opt.root_words && zc_by_char(s->opt.kind)) left=ZC_CUSTOM_LENGTH;
    if (!left || !*word || !s->document_enabled || s->privacy || s->paused || s->english) return;
    if (left>ZC_SEQ_CONTEXT) left=ZC_SEQ_CONTEXT;
    char *p=next->text+sizeof(next->text)-1;
    *p=0;
    const char *parts[]={word,s->confirmed.text};
    for (size_t j=0; j<2 && left; ++j) {
        const char *start=parts[j], *end=start+strlen(start), *q=end;
        while (q>start && left) {
            --q;
            while (q>start && (*q&0xc0)==0x80) --q;
            --left;
        }
        size_t bytes=end-q;
        if (bytes>(size_t)(p-next->text)) return;
        p-=bytes;
        memcpy(p,q,bytes);
    }
    memmove(next->text,p,strlen(p)+1);
}

void zc_clear_document(zc_session *s) {
    if (*s->confirmed.word || *s->confirmed.text) s->dirty=true;
    s->confirmed=s->pending=(zc_document){0};
    s->pending_id=0;
    s->document_joined=false;
}

void zc_confirm_document(zc_session *s, zc_request r, bool composing) {
    if (s->opt.document_context_off) {
        s->document_enabled=false;
        zc_clear_document(s);
        return;
    }
    if (r.context_enabled) s->document_enabled=true;
    if (composing && s->document_joined) {
        if (r.on && r.context_id==s->pending_id) s->document_joined=false; // 核對過了，清掉組字之後也算
        return;
    }
    if (!r.on || composing || s->privacy || s->paused || s->english ||
        !r.context_id || r.context_id!=s->pending_id) {
        zc_clear_document(s);
        return;
    }
    s->confirmed=s->pending;
    s->pending=(zc_document){0};
    s->pending_id=0;
}

void zc_offer_document(zc_session *s, zc_document next) {
    if (!*next.word && !*next.text) return;
    s->pending=next;
    s->pending_id=s->request_id;
}

// 送出一個字的那個鍵同時開始了下一段組字：組字緊接在那個字後面，不必等外殼核對。
// 外殼只在沒有組字時核對，有的在組字中先回報不符，所以保留代號，組字結束後照舊由它核對。
void zc_join_document(zc_session *s) {
    if (s->pending_id!=s->request_id) return;
    s->confirmed=s->pending;
    s->document_joined=true;
}

// 組字清掉之後游標可能移開，沒有核對過的不再算前文。
void zc_leave_document(zc_session *s) {
    if (!s->document_joined) return;
    s->confirmed=(zc_document){0};
    s->document_joined=false;
}

// 只有自己送出的完整末詞可以交給外殼確認。補全前綴、原樣注音和字面文字都不算。
void zc_document_tail(zc_session *s, zc_document *out) {
    if (!s->document_enabled || s->privacy || s->paused || s->english ||
        *zc_pending(&s->comp).text || !s->count) return;
    segment g=s->path[s->count-1];
    if (g.partial || g.end!=s->n || *s->cells[g.start].literal ||
        g.end-g.start>ZC_CONTEXT_WORD || g.e.bytes>=sizeof(out->word)) return;
    zc_syllable reading[ZC_CONTEXT_WORD];
    size_t n=g.end-g.start;
    if (!zc_resolve_segment(s,g,false,reading)) return;
    matches it=zc_matches(s->d,reading,n);
    zc_entry e;
    while (zc_next(s->d,&it,&e)) if (zc_same(e,g.e)) {
        strcpy(out->word,g.word);
        return;
    }
}

enum { POOL=64 };
typedef struct { zc_entry word; double p; } choice_word;
typedef struct {
    const zc_personal *model;
    choice_word words[POOL];
    size_t count, limit;
} best_words;

static size_t han_length(zc_entry word) {
    const char *p=word.surface,*end=p+word.bytes;
    size_t n=0;
    while (p<end) {
        uint32_t c;
        if (!zc_next_scalar(&p,end,&c) || !zc_is_han(c)) return 0;
        ++n;
    }
    return n;
}

static bool before(choice_word a, choice_word b) {
    if (a.p!=b.p) return a.p>b.p;
    size_t n=a.word.bytes<b.word.bytes ? a.word.bytes : b.word.bytes;
    int cmp=memcmp(a.word.surface,b.word.surface,n);
    return cmp ? cmp<0 : a.word.bytes<b.word.bytes;
}

// 系統可能有上萬個後詞。只保留前 64 個，最後和全部個人詞對一起取前八名。
static void offer(best_words *b, zc_entry w, double p) {
    choice_word c={w,p};
    size_t i=b->count;
    if (i==b->limit && !before(c,b->words[i-1])) return;
    if (integer(wordval(b->model,TOMBS,w))) return;
    if (b->limit==ZC_PREDICTIONS)
        for (size_t j=0; j<i; ++j) if (zc_same(w,b->words[j].word)) return;
    if (i==b->limit) --i;
    else ++b->count;
    while (i && before(c,b->words[i-1])) {
        b->words[i]=b->words[i-1];
        --i;
    }
    b->words[i]=c;
}

static void successor(void *host, const char *word, size_t bytes, double p) {
    zc_entry w={.surface=word,.bytes=bytes};
    if (han_length(w)) offer(host,w,p);
}

static void rank_word(zc_session *s, best_words *top, zc_entry w, uint32_t left) {
    const zc_lm *lm=s->d->lm;
    uint32_t id=zc_lm_entry_id(lm,w);
    double p=zc_probability(s->model,text(s->predicted_left),w,
                            zc_lm_uni(lm,id),zc_lm_bi(lm,left,id),false,NULL);
    offer(top,w,p);
}

void zc_clear_predictions(zc_session *s) {
    while (s->prediction_count) free(s->predictions[--s->prediction_count]);
    s->predicted_left[0]=0;
}

bool zc_predict(zc_session *s) {
    if (s->privacy || s->paused || s->english) return true;
    bool start=!s->document_enabled || !*s->confirmed.word;
    strcpy(s->predicted_left,start ? "<s>" : s->confirmed.word);
    zc_entry left=text(s->predicted_left);
    uint32_t id=zc_lm_entry_id(s->d->lm,left);
    best_words top={.model=s->model,.limit=ZC_PREDICTIONS};
    if (!start) {
        best_words pool={.model=s->model,.limit=POOL};
        zc_lm_successors(s->d->lm,id,successor,&pool);
        for (size_t i=0; i<pool.count; ++i) rank_word(s,&top,pool.words[i].word,id);
    }
    for (node *x=s->model->fields[BI].head; x; x=x->next) {
        if (strncmp(x->key,left.surface,left.bytes) || x->key[left.bytes]!='\t') continue;
        zc_entry w=text(x->key+left.bytes+1);
        size_t n=han_length(w);
        if (!n) continue;
        if (!start) rank_word(s,&top,w,id);
        else if (n<=4 && number(x->v)>=0.5) offer(&top,w,number(x->v));
    }
    if (start) {
        static const char *const defaults[]={"我","你","好","謝謝","對","那","這","可以"};
        for (size_t i=0; i<sizeof(defaults)/sizeof(*defaults) && top.count<top.limit; ++i)
            offer(&top,text(defaults[i]),-(double)i);
    }
    // 借來的詞面可能在下一個請求前因其他輸入框修改詞庫而失效。
    for (size_t i=0; i<top.count; ++i) {
        zc_entry w=top.words[i].word;
        char *p=malloc(w.bytes+1);
        if (!p) { zc_clear_predictions(s); return false; }
        memcpy(p,w.surface,w.bytes);
        p[w.bytes]=0;
        s->predictions[s->prediction_count++]=p;
    }
    return true;
}

void zc_prediction_snapshot(zc_session *s, zc_snapshot *out) {
    if (!s->prediction_count) return;
    out->kind=!strcmp(s->predicted_left,"<s>") ? "start" : NULL;
    out->pages=1;
    out->count=s->prediction_count;
    for (size_t i=0; i<out->count; ++i) {
        out->ids[i]=i;
        out->items[i]=s->predictions[i];
    }
}
