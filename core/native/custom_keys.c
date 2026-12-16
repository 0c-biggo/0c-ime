// 組字加詞與一般、混打、英文候選的反悔鍵（core/session/vocab_mark.go、english_forget.go）。
#include "session_internal.h"
#include "scalar.h"
#include <stdio.h>
#include <stdarg.h>

bool zc_notice(zc_session *s, zc_snapshot *out, const char *fmt, ...) {
    va_list args;
    va_start(args,fmt);
    int len=vsnprintf(NULL,0,fmt,args);
    va_end(args);
    if (len<0 || s->notice || out->notice_count>=2) return false;
    s->notice=malloc((size_t)len+1);
    if (!s->notice) return false;
    va_start(args,fmt);
    vsnprintf(s->notice,(size_t)len+1,fmt,args);
    va_end(args);
    out->notices[out->notice_count++]=s->notice;
    return true;
}

// 取畫面上已解碼的文字。不可把未完成的原樣注音或一個音節對應多字的片段存成詞。
static bool shown_word(const zc_session *s, size_t lo, size_t hi, char *word) {
    size_t bytes=0,chars=0;
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.end<=lo || g.start>=hi) continue;
        const char *p=g.word,*end=p+g.e.bytes;
        for (size_t j=g.start; j<g.end; ++j) {
            const char *begin=p;
            uint32_t c;
            if (!zc_next_scalar(&p,end,&c)) return false;
            if (j<lo || j>=hi) continue;
            if (zc_class_of(c)!=ZC_NONE || ++chars>hi-lo) return false;
            memcpy(word+bytes,begin,p-begin);
            bytes+=p-begin;
        }
        if (p!=end) return false;
    }
    word[bytes]=0;
    return chars==hi-lo;
}

static bool mark(zc_session *s, zc_snapshot *out, size_t lo, size_t hi, char *word, bool add) {
    size_t n=hi-lo;
    if (!n) return true;
    if (hi>s->n || n>ZC_CUSTOM_LENGTH) return false;
    if (n<2) return zc_notice(s,out,add ? "至少選兩個字；單字的讀音請到設定程式「我的詞彙」加入" :
                                      "再多選一個字（單字的讀音請到設定程式「我的詞彙」加入）");
    if (add && (s->privacy || s->paused || s->local_blocked)) return zc_notice(s,out,"這裡不加入詞庫");
    for (size_t i=lo; i<hi; ++i) if (*s->cells[i].literal)
        return zc_notice(s,out,add ? "只能把注音打出的字加入詞庫" : "範圍裡有英文或符號，不能加入詞庫；這類文字可以放「我的片語」");
    if (!shown_word(s,lo,hi,word))
        return zc_notice(s,out,add ? "這段還沒有選好字，先選字再加入" : "這段還沒選好字，先選字再加入");
    // 一般輸入記原音。省調的位置才用解碼勝出的完整讀音。
    zc_syllable ys[ZC_CUSTOM_LENGTH];
    char key[sizeof(ys)]={0};
    for (size_t i=0; i<n; ++i) {
        cell c=s->cells[lo+i];
        ys[i]=c.untoned ? s->input[lo+i] : c.reading;
        if (!zc_legal(ys+i)) return zc_notice(s,out,"這段有沒打聲調、還認不出讀音的字，補上聲調再加入");
        if (i) strcat(key," ");
        strcat(key,ys[i].text);
    }
    if (zc_custom_has_reading(s->model->custom,text(word),key))
        return zc_notice(s,out,add ? "「%s」已在詞庫" : "「%s」已在詞庫　Esc 取消",word);
    zc_range r=zc_lex_find(s->model->lex,ys,n,false);
    bool system=false;
    for (size_t i=r.begin; i<r.end; ++i) {
        zc_entry e;
        if (zc_lex_entry(s->model->lex,i,&e) && !e.correction && zc_same(e,text(word))) { system=true; break; }
    }
    if (!add) return zc_notice(s,out,system ? "Enter 設為優先：%s（%s）　Esc 取消" :
                                         "Enter 加入詞庫：%s（%s）　Esc 取消",word,key);
    const char *readings[]={key};
    zc_custom_item item={.word=word,.readings=readings,.count=1};
    zc_custom_result result=zc_personal_edit_custom(s->model,&(zc_custom_request){
        .op=ZC_CUSTOM_ADD,.items=&item,.count=1,.source="compose",.time=s->model->wall_time});
    if (result.error) {
        if (!strcmp(result.error,"limit_readings"))
            return zc_notice(s,out,"「%s」加上原有讀音共 %d 個，同一個詞最多 %d 個",word,result.limit+1,result.limit);
        if (!strcmp(result.error,"over_limit"))
            return zc_notice(s,out,"自訂詞彙檔有 %zu 個詞，超過上限 %d，在刪到上限以內之前不能新增",
                          zc_custom_stored(s->model->custom),result.limit);
        if (!strcmp(result.error,"limit_words"))
            return zc_notice(s,out,"自訂詞最多 %d 個，目前 %zu 個，這次要新增 1 個，只剩 %d 個空位",
                          result.limit,zc_custom_stored(s->model->custom),result.left);
        return zc_notice(s,out,"無法加入詞庫：%s",word);
    }
    if (!result.changed) return zc_notice(s,out,"「%s」已在詞庫",word);
    out->vocab_changed=true;
    return zc_notice(s,out,system ? "已設為優先：%s" : "已加入詞庫：%s",word);
}

bool zc_add_mark(zc_session *s, zc_snapshot *out, size_t lo, size_t hi, char *word) {
    return mark(s,out,lo,hi,word,true);
}

bool zc_mark_snapshot(zc_session *s, zc_snapshot *out) {
    if (!s->marking || s->anchor==s->cursor) return true;
    zc_range r=s->anchor<s->cursor ? (zc_range){s->anchor,s->cursor} : (zc_range){s->cursor,s->anchor};
    out->marked=r;
    char word[4*ZC_CUSTOM_LENGTH+1];
    return mark(s,out,r.begin,r.end,word,false);
}

bool zc_forget_option(zc_session *s, zc_snapshot *out, const char *word, bool english_word) {
    zc_personal *p=s->model;
    if (zc_custom_has(p->custom,text(word))) {
        zc_custom_item item={.word=word};
        zc_custom_result r=zc_personal_edit_custom(p,&(zc_custom_request){
            .op=ZC_CUSTOM_REMOVE,.items=&item,.count=1,.source="compose",.time=p->wall_time});
        if (!r.changed) return false;
        out->vocab_changed=true;
        return zc_notice(s,out,"已從詞庫刪除：%s（可在設定程式復原）",word);
    }
    if (!english_word && !get(p,PHRASES,word) && number(get(p,UNI,word))<=0)
        return zc_notice(s,out,"「%s」是內建的詞，沒有可以刪除的學習",word);
    if (!zc_personal_remove(p,word,true,NULL)) return false;
    zc_undo_free(s->undo);
    s->undo=NULL;
    out->personal_changed=out->forgot=true;
    return zc_notice(s,out,"不再推薦：%s",word);
}
