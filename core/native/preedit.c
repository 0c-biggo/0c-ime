#include "session_internal.h"
#include <string.h>

// 與 render 的字串共用儲存空間，保留每一個詞的邊界，讓外殼能分辨待定鍵和保底注音。
static void add(zc_session *s, zc_snapshot *out, size_t bytes, const char *style, bool unfinished) {
    if (bytes) s->styles[out->preedit_count++]=(zc_preedit_segment){style,bytes,unfinished};
}

static void pending(zc_session *s, zc_snapshot *out) {
    bool unfinished=s->py_n || (*out->pending.text && !s->symbol_prefix);
    size_t hint=out->reading_hint.length; // 數字讀音提示只涵蓋 ASCII
    add(s,out,s->pending_bytes-hint,"pending",unfinished);
    add(s,out,hint,"reading",unfinished);
}

static const char *style_of(const zc_session *s, segment g) {
    const cell *c=&s->cells[g.start];
    if (c->span==g.end-g.start && !c->boundary) return "locked";
    if (g.e.correction || c->changed) return "corrected";
    // 英數切開的詞仍顯示原字。左半即使是長詞前綴，也不是正在輸入的殘詞。
    if (g.partial && !(c->boundary && c->span==g.end-g.start)) return "partial";
    if (g.source==ZC_SKIP && !*c->literal && !strcmp(g.word,s->input[g.start].text)) return "pending";
    return "normal";
}

bool zc_preedit_snapshot(zc_session *s, zc_snapshot *out) {
    if (!s->count && !s->pending_bytes) return true;
    // 暫存按鍵最多兩段並切開一個詞。沒有暫存按鍵時，標示範圍最多切兩次。
    zc_preedit_segment *styles=zc_grow(s->styles,&s->style_cap,s->count+3,sizeof(*styles));
    if (!styles) return false;
    out->preedit_segments=s->styles=styles;
    bool insert=s->pending_bytes!=0;
    zc_range mark=out->marked;
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        const char *style=style_of(s,g);
        if (insert && g.start<=s->cursor && s->cursor<g.end) {
            size_t cut=zc_slice(g.e,0,s->cursor-g.start).bytes;
            add(s,out,cut,style,false);
            pending(s,out);
            add(s,out,g.e.bytes-cut,style,false);
            insert=false;
        } else if (!s->pending_bytes && mark.begin<mark.end && g.start<mark.end && mark.begin<g.end) {
            size_t a=mark.begin<=g.start ? 0 : zc_slice(g.e,0,mark.begin-g.start).bytes;
            size_t b=mark.end>=g.end ? g.e.bytes : zc_slice(g.e,0,mark.end-g.start).bytes;
            add(s,out,a,style,false);
            add(s,out,b-a,"marked",false);
            add(s,out,g.e.bytes-b,style,false);
        } else add(s,out,g.e.bytes,style,false);
    }
    if (insert) pending(s,out);
    return true;
}
