#include "zigen.h"

#include <stdlib.h>

// 倉頡一次打一個字。碼有對應的字時馬上列出，空白送第一個。詞庫的 prw 是相對字頻，用來排序。
// 打錯一碼時列出可能要打的字：打錯、少打、多打一碼，或相鄰兩碼對調。

enum { GUESSES=20 };
typedef struct { zc_entry entry; zc_syllable code; } guess;
typedef struct { guess items[GUESSES]; size_t count; } guess_list;

static bool before(zc_entry a, zc_entry b) {
    if (a.prw!=b.prw) return a.prw>b.prw;
    int order=memcmp(a.surface,b.surface,a.bytes<b.bytes ? a.bytes : b.bytes);
    return order ? order<0 : a.bytes<b.bytes;
}

static void look_up(zc_session *s, guess_list *list, const char *code, size_t n) {
    // z 開頭是符號碼，不拿來猜。
    if (!n || n>ZC_ROOT_KEYS || *code=='z') return;
    zc_syllable y={0};
    memcpy(y.text,code,n);
    matches it=zc_matches(s->d,&y,1);
    zc_entry e;
    while (zc_next(s->d,&it,&e)) {
        bool known=false;
        for (size_t i=0; i<s->options && !known; ++i)
            known=strlen(s->menu[i].word)==e.bytes && !memcmp(s->menu[i].word,e.surface,e.bytes);
        for (size_t i=0; i<list->count && !known; ++i) known=zc_same(list->items[i].entry,e);
        if (known || (list->count==GUESSES && !before(e,list->items[GUESSES-1].entry))) continue;
        size_t i=list->count<GUESSES ? list->count++ : GUESSES-1;
        for (; i && before(e,list->items[i-1].entry); --i) list->items[i]=list->items[i-1];
        list->items[i]=(guess){e,y};
    }
}

static bool offer_guesses(zc_session *s) {
    guess_list list={0};
    const char *code=s->py;
    size_t n=s->py_n;
    char near[ZC_ROOT_KEYS+2];
    for (size_t i=0; i<=n; ++i) {
        for (char c='a'; c<='y'; ++c) {
            memcpy(near,code,i);
            near[i]=c;
            memcpy(near+i+1,code+i,n-i);
            look_up(s,&list,near,n+1);
            if (i==n) continue;
            memcpy(near+i+1,code+i+1,n-i-1);
            if (c!=code[i]) look_up(s,&list,near,n);
        }
        if (i==n) break;
        memcpy(near,code,i);
        memcpy(near+i,code+i+1,n-i-1);
        look_up(s,&list,near,n-1);
        if (i+1==n) continue;
        memcpy(near,code,n);
        near[i]=code[i+1];
        near[i+1]=code[i];
        look_up(s,&list,near,n);
    }
    for (size_t i=0; i<list.count; ++i) {
        if (!zc_offer(s,list.items[i].entry,s->cursor,0,false)) return false;
        option *o=s->menu+s->options-1;
        char roots[3*ZC_ROOT_KEYS+1];
        o->readings=malloc(sizeof(*o->readings));
        o->note=malloc(sizeof("猜測 ")+sizeof(roots));
        if (!o->readings || !o->note) return false;
        *o->readings=list.items[i].code;
        o->reading_count=1;
        // 標出正確的碼，使用者看得到自己錯在哪裡。
        strcpy(o->note,"猜測 ");
        strcat(o->note,zc_root_preview(list.items[i].code.text,roots));
    }
    return true;
}

// 只打一碼時還看不出要打什麼，不猜。沒有字的碼等按空白才猜。
static bool list_words(zc_session *s, bool guessing) {
    zc_close_menu(s);
    if (!s->py_n) return true;
    zc_syllable code={0};
    memcpy(code.text,s->py,s->py_n);
    matches it=zc_matches(s->d,&code,1);
    zc_entry e;
    while (zc_next(s->d,&it,&e)) {
        if (!zc_offer(s,e,s->cursor,0,false)) return false;
        option o=s->menu[s->options-1];
        o.order=e.prw;
        size_t i=s->options-1;
        for (; i && s->menu[i-1].order<o.order; --i) s->menu[i]=s->menu[i-1];
        s->menu[i]=o;
    }
    if ((guessing || (s->options && s->py_n>1)) && !offer_guesses(s)) return false;
    s->passive_menu=s->options!=0;
    return true;
}

bool zc_cangjie_pick(zc_session *s, size_t id) {
    option o=s->menu[id];
    zc_syllable code={0};
    if (o.readings) code=*o.readings;
    else memcpy(code.text,s->py,s->py_n);
    s->py_n=0;
    zc_insert_cell(s,(cell){.reading=code});
    bool ok=zc_lock_word(s,s->cursor-1,1,o.word,ZC_MANUAL);
    zc_close_menu(s);
    return ok;
}

static bool exact(const zc_session *s) { return s->options && !s->menu[0].note; }

bool zc_cangjie_close(zc_session *s) {
    if (!s->py_n) return true;
    if (exact(s)) return zc_cangjie_pick(s,0);
    zc_close_menu(s);
    for (size_t i=0; i<s->py_n; ++i) zc_insert_cell(s,(cell){.literal={s->py[i]}});
    s->py_n=0;
    return true;
}

static zc_root_result result(bool ok) { return ok ? ZC_ROOT_DONE : ZC_ROOT_ERROR; }

static zc_root_result refuse(zc_session *s, zc_snapshot *out) {
    out->bell=s->opt.error_hint;
    return ZC_ROOT_DONE;
}

zc_root_result zc_cangjie_key(zc_session *s, const char **key, zc_snapshot *out) {
    const char *k=*key;
    if (s->options && !s->passive_menu) return ZC_ROOT_PASS;
    if (!k[1] && *k>='a' && *k<='z') {
        if (s->py_n==ZC_ROOT_KEYS) return refuse(s,out);
        return result(zc_root_append(s,*k) && list_words(s,false));
    }
    if (!s->py_n) return ZC_ROOT_PASS;
    if (!strcmp(k,"Backspace") || !strcmp(k,"Escape")) {
        s->py_n=*k=='B' ? s->py_n-1 : 0;
        s->py[s->py_n]=0;
        return result(list_words(s,false));
    }
    const char *digit=zc_menu_digit(k);
    if (s->options) {
        static const char *const moves[]={"PageDown","PageUp","Down","Up","Right","Left","Home","End"};
        if (digit) { *key=digit; return ZC_ROOT_MENU; }
        if (!strcmp(k," ") || !strcmp(k,"Enter")) return result(zc_cangjie_pick(s,s->highlight));
        for (size_t i=0; i<sizeof(moves)/sizeof(*moves); ++i) if (!strcmp(k,moves[i])) return ZC_ROOT_MENU;
    } else if (!strcmp(k," ") || !strcmp(k,"Down")) {
        if (!list_words(s,true)) return ZC_ROOT_ERROR;
        return s->options ? ZC_ROOT_DONE : refuse(s,out);
    } else if (!strcmp(k,"Enter")) return result(zc_cangjie_close(s));
    if (k[1] && strncmp(k,"KP",2)) return ZC_ROOT_DONE; // Tab、Delete 等編輯鍵不動還沒打完的碼
    // 標點接在後面時先收下前一個字。沒有字的碼不能悄悄送出字母。
    if (digit || !exact(s)) return refuse(s,out);
    return zc_cangjie_pick(s,0) ? ZC_ROOT_PASS : ZC_ROOT_ERROR;
}
