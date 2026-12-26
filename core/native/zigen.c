#include "zigen.h"

void zc_root_options(zc_options *o) {
    // 字母是字根，標點與數字的分配同拼音鍵盤，不受使用者的注音排列影響。
    o->layout=ZC_PINYIN;
    // 字根碼沒有聲調與近音。
    o->toneless=o->abbreviation=o->mixed_input=o->mixed_with_toneless=o->nine_segment=false;
    o->fuzzy_select=o->fuzzy_auto=0;
    o->spatial=(zc_spatial_options){0};
    o->rerank=NULL;
    // 個人資料以注音為鍵，字根打的字不學。
    o->no_learning=true;
}

zc_personal *zc_root_personal(const zc_lexicon *lex) {
    zc_personal *p=zc_personal_new(lex);
    // 速成同碼的字常常詞性不同（「我」「的」「得」都是 hi），比注音的同音字更要看前後文，少看單獨的字頻。
    // 句首另外看哪些字會開頭，「我很好」才不會變成「得很好」。
    if (p) {
        p->mu=0.9;
        p->start_mu=0.99;
    }
    return p;
}

bool zc_root_candidates(zc_session *s, size_t at, size_t len) {
    zc_syllable codes[UINT8_MAX];
    if (len>UINT8_MAX) return true;
    for (size_t i=0; i<len; ++i) codes[i]=s->cells[at+i].reading;
    size_t first=s->options;
    matches it=zc_matches(s->d,codes,len);
    zc_entry e;
    while (zc_next(s->d,&it,&e)) {
        if (!zc_offer(s,e,at,len,false)) return false;
        option o=s->menu[s->options-1];
        o.order=e.rare ? -1 : len==1 ? zc_char_mass(s->d->chars,e,codes[0]) :
                zc_lm_uni(s->d->lm,zc_lm_find(s->d->lm,e.surface,e.bytes));
        size_t i=s->options-1;
        for (; i>first && s->menu[i-1].order<o.order; --i) s->menu[i]=s->menu[i-1];
        s->menu[i]=o;
    }
    return true;
}

static bool quick_close(zc_session *s, bool strict, zc_snapshot *out) {
    zc_syllable code={0};
    memcpy(code.text,s->py,s->py_n);
    matches it=zc_matches(s->d,&code,1);
    zc_entry e;
    if (zc_next(s->d,&it,&e)) {
        s->py_n=0;
        zc_insert_cell(s,(cell){.reading=code});
    } else if (strict) {
        out->bell=s->opt.error_hint;
        if (s->py_n>1) s->py[--s->py_n]=0;
    } else {
        for (size_t i=0; i<s->py_n; ++i) zc_insert_cell(s,(cell){.literal={s->py[i]}});
        s->py_n=0;
    }
    return true;
}

// 滿兩碼收成一個字，一碼的字按空白收。收字後列出候選，不選就繼續打，由整句決定。
static zc_root_result quick_key(zc_session *s, const char **key, zc_snapshot *out) {
    const char *k=*key;
    if (s->passive_menu) {
        const char *digit=zc_menu_digit(k);
        if (digit) { *key=digit; return ZC_ROOT_MENU; }
        // 不只一頁時空白翻頁，翻完回到第一頁。
        if (!strcmp(k," ") && s->options>s->opt.candidate_page_size) *key=k="PageDown";
        if (!strcmp(k,"PageDown") || !strcmp(k,"PageUp") || !strcmp(k,"Escape")) return ZC_ROOT_MENU;
        zc_close_menu(s);
    }
    if (s->options) return ZC_ROOT_PASS;
    bool letter=!k[1] && *k>='a' && *k<='z';
    if (letter) {
        if (!zc_root_append(s,*k)) return ZC_ROOT_ERROR;
        if (s->py_n<2) return ZC_ROOT_DONE;
    }
    if (!s->py_n) return ZC_ROOT_PASS;
    if (letter || !strcmp(k," ")) {
        if (!quick_close(s,true,out)) return ZC_ROOT_ERROR;
        if (s->py_n) return ZC_ROOT_DONE;
        zc_close_menu(s);
        s->before=false; // 選完留在剛打的字後面
        if (!zc_root_candidates(s,s->cursor-1,1)) return ZC_ROOT_ERROR;
        s->passive_menu=s->options!=0;
        return ZC_ROOT_DONE;
    }
    if (!strcmp(k,"Backspace")) { s->py[--s->py_n]=0; return ZC_ROOT_DONE; }
    if (!strcmp(k,"Escape")) { s->py_n=0; return ZC_ROOT_DONE; }
    return quick_close(s,false,out) ? ZC_ROOT_PASS : ZC_ROOT_ERROR;
}

bool zc_root_close(zc_session *s, bool strict, zc_snapshot *out) {
    return zc_by_char(s->opt.kind) ? zc_cangjie_close(s) : quick_close(s,strict,out);
}

zc_root_result zc_root_key(zc_session *s, const char **key, zc_snapshot *out) {
    if (s->english) return ZC_ROOT_PASS;
    return zc_by_char(s->opt.kind) ? zc_cangjie_key(s,key,out) : quick_key(s,key,out);
}

bool zc_root_append(zc_session *s, char key) {
    char *keys=zc_grow(s->py,&s->py_cap,s->py_n+2,1);
    if (!keys) return false;
    s->py=keys;
    keys[s->py_n++]=key;
    keys[s->py_n]=0;
    return true;
}

const char *zc_menu_digit(const char *k) {
    if (!strncmp(k,"KP",2)) k+=2;
    return *k>='0' && *k<='9' && !k[1] ? k : NULL;
}
