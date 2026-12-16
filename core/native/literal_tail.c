// 觸控候選列可把尾端的注音按鍵換成同一串按鍵拼出的英文。
// 只保存被換掉的尾段，退格不能還原使用者之後在前面做的選字。
#include "session_internal.h"
#include "scalar.h"

static void discard(zc_tail *u) {
    zc_destroy(&u->comp);
    free(u);
}

void zc_clear_tails(zc_session *s) {
    while (s->tail_count) discard(s->tails[--s->tail_count]);
}

// 原樣注音含聲調只算一個位置。合併音節照輸入時的音節數算，不能切在合併中間。
static size_t tail_start(const zc_session *s, size_t length) {
    size_t at=s->n;
    while (length) {
        if (!at) return SIZE_MAX;
        size_t start=at-1;
        for (size_t i=at; i && at-i<4; --i) {
            if (s->cells[i-1].width==at-i+1) { start=i-1; break; }
        }
        size_t k=s->cells[start].merge.count;
        if (k>length) return SIZE_MAX;
        length-=k ? k : 1;
        at=start;
    }
    return at;
}

static size_t literal_length(const char *word) {
    size_t bytes=strlen(word), n=0;
    if (bytes>ZC_TAIL_BYTES) return 0;
    const char *p=word, *end=p+bytes;
    while (p<end) {
        uint32_t c;
        if (!zc_next_scalar(&p,end,&c) || c<32 || (c>=127 && c<160) ||
            (c!=' ' && zc_is_space(c))) return 0;
        ++n;
    }
    return n;
}

bool zc_literal_tail(zc_session *s, size_t length, const char *word, zc_snapshot *out) {
    size_t n=literal_length(word);
    size_t start=tail_start(s,length);
    if (!n || start==SIZE_MAX || s->cursor!=s->n || (!length && !*zc_pending(&s->comp).text) ||
        *s->latin || s->py_n || zc_nine_pending(s->nine) || s->symbol_prefix || s->english) {
        out->notices[out->notice_count++]="沒有這個候選";
        return true;
    }
    size_t saved=s->n-start;
    if (saved>(SIZE_MAX-sizeof(zc_tail))/sizeof(cell)) return false;
    zc_tail *u=malloc(sizeof(*u)+saved*sizeof(cell));
    if (!u) return false;
    *u=(zc_tail){.start=start,.length=n,.saved=saved,.comp=s->comp,.pending=s->pending_keys,
                 .symbol_pending=s->symbol_pending};
    strcpy(u->word,word);
    memcpy(u->cells,s->cells+start,saved*sizeof(cell));
    s->comp=(zc_composer){0}; // 按鍵歷史的所有權移到復原紀錄
    s->pending_keys=NULL;
    s->symbol_pending=false;
    zc_close_menu(s);
    zc_cut_tail(s,start);
    const char *p=word, *end=p+strlen(word);
    while (p<end) {
        const char *begin=p;
        uint32_t c;
        zc_next_scalar(&p,end,&c);
        cell x={.tracked=true};
        memcpy(x.literal,begin,(size_t)(p-begin));
        zc_insert_cell(s,x);
    }
    if (s->tail_count==ZC_TAIL_HISTORY) {
        discard(s->tails[0]);
        memmove(s->tails,s->tails+1,(--s->tail_count)*sizeof(*s->tails));
    }
    s->tails[s->tail_count++]=u;
    return true;
}

static bool present(const zc_session *s, const zc_tail *u) {
    if (u->start+u->length>s->n) return false;
    const char *p=u->word;
    for (size_t i=0; i<u->length; ++i) {
        const char *ch=s->cells[u->start+i].literal;
        size_t bytes=strlen(ch);
        if (!bytes || strncmp(p,ch,bytes)) return false;
        p+=bytes;
    }
    return !*p;
}

bool zc_undo_tail(zc_session *s) {
    while (s->tail_count && !present(s,s->tails[s->tail_count-1]))
        discard(s->tails[--s->tail_count]);
    if (!s->tail_count || s->cursor!=s->n || *zc_pending(&s->comp).text ||
        *s->latin || s->py_n || zc_nine_pending(s->nine)) return false;
    zc_tail *u=s->tails[s->tail_count-1];
    if (s->n!=u->start+u->length) return false;
    --s->tail_count;
    zc_cut_tail(s,u->start);
    // 同一輸入框的容量只會增加，先前的尾段一定放得下。
    memcpy(s->cells+u->start,u->cells,u->saved*sizeof(cell));
    s->cursor=s->n=u->start+u->saved;
    zc_destroy(&s->comp);
    s->comp=u->comp;
    s->pending_keys=u->pending;
    s->symbol_pending=u->symbol_pending;
    free(u);
    return true;
}
