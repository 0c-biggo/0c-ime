#include "zigen.h"
#include "scalar.h"

#include <stdlib.h>

// 倉頡一次打一個字。碼有對應的字時馬上列出，空白送第一個。詞庫的 prw 是相對字頻，用來排序。
// 忘記的字根打 *，列出符合的字；一個碼只能有一個，不能放第一碼。
// 打錯一碼時列出可能要打的字：打錯、少打、多打一碼，或相鄰兩碼對調。
// 碼表（opt.table）打法相同，字根鍵、選字鍵和候選順序照碼表，見 docs/zigen-tables.md。
// 行列、大易的空白不直接送同碼的第一個字，先停下來選（root_choosing）；使用者匯入的碼表照倉頡，空白就送。

enum { GUESSES=20, MATCHES=50 };
typedef struct { zc_entry entry; zc_syllable code; double weight, common; size_t order; } guess;
typedef struct { guess *items; size_t count, cap; } guess_list;

static zc_range find(const zc_session *s, const char *code, size_t n, bool prefix) {
    zc_syllable y[ZC_ROOT_KEYS+1]={0};
    if (!s->opt.table) {
        memcpy(y->text,code,n);
        return zc_lex_find(s->d->lex,y,1,prefix);
    }
    for (size_t i=0; i<n; ++i) *y[i].text=code[i];
    return zc_lex_find(s->d->lex,y,n,prefix);
}

static bool is_root(const zc_session *s, char k) {
    return s->opt.table ? strchr(s->opt.table->keys,k)!=NULL : k>='a' && k<='z';
}

// 碼表把 * 當字根時照碼表，不能查忘記的字根。大易的 = 後面是符號鍵，也包括 *。
static bool can_forget(const zc_session *s) {
    const zc_table *t=s->opt.table;
    return s->py_n && !(t && (strchr(t->keys,ZC_ROOT_ANY) || strchr(t->symbols,*s->py)));
}

static const char *forgotten(const zc_session *s) { return can_forget(s) ? memchr(s->py,ZC_ROOT_ANY,s->py_n) : NULL; }

static int by_word(const void *x, const void *y) {
    const guess *a=x, *b=y;
    size_t n=a->entry.bytes, m=b->entry.bytes;
    int order=memcmp(a->entry.surface,b->entry.surface,n<m ? n : m);
    if (order || n!=m) return order ? order : n<m ? -1 : 1;
    // 一個字有好幾個碼時，倉頡取字頻較高的（五代的碼記得比較低），再取 order 最小的。
    if (a->common!=b->common) return a->common>b->common ? -1 : 1;
    return a->order<b->order ? -1 : a->order>b->order;
}

static int by_weight(const void *x, const void *y) {
    const guess *a=x, *b=y;
    if (a->weight!=b->weight) return a->weight>b->weight ? -1 : 1;
    if (a->common!=b->common) return a->common>b->common ? -1 : 1;
    return by_word(x,y);
}

static bool add(guess_list *list, guess g) {
    guess *items=zc_grow(list->items,&list->cap,list->count+1,sizeof(*items));
    if (!items) return false;
    list->items=items;
    items[list->count++]=g;
    return true;
}

static bool look_up(zc_session *s, guess_list *list, const char *code, size_t n) {
    // 倉頡 z 開頭是符號碼，不拿來猜。
    if (!n || n>ZC_ROOT_KEYS || (!s->opt.table && *code=='z')) return true;
    guess g={0};
    memcpy(g.code.text,code,n);
    zc_range r=find(s,code,n,false);
    for (; r.begin<r.end && zc_lex_entry(s->d->lex,r.begin,&g.entry); ++r.begin) {
        bool known=false;
        for (size_t i=0; i<s->options && !known; ++i)
            known=strlen(s->menu[i].word)==g.entry.bytes && !memcmp(s->menu[i].word,g.entry.surface,g.entry.bytes);
        g.order=list->count;
        if (!known && !add(list,g)) return false;
    }
    return true;
}

// 碼表的 prw 只是同碼的順序，字頻另外查。倉頡沒有的字都很少用，排在後面。
static double frequency(const zc_session *s, zc_entry word) {
    bool lower;
    double p=zc_lex_tiers(s->opt.char_frequency,word,&lower);
    return p>0 ? p : 1e-6*zc_lm_uni(s->d->lm,zc_lm_find(s->d->lm,word.surface,word.bytes));
}

// 標點、英文與數字之後算新的一句。猜字與補全都只看同一句的漢字。
static const char *han_tail(const char *text) {
    for (const char *p=text, *end=p+strlen(p); p<end; ) {
        uint32_t c;
        if (!zc_next_scalar(&p,end,&c)) return NULL;
        if (!zc_is_han(c)) text=p;
    }
    return text;
}

// 接在前文後面最合理的字排前面。沒有前文（剛換輸入框、外殼無法確認、關掉「依前文選字」）時照字頻。
static bool rank(zc_session *s, guess_list *list, size_t limit) {
    if (!list->count) return true;
    guess *g=list->items;
    size_t n=0;
    for (size_t i=0; i<list->count; ++i) g[i].common=s->opt.table ? 0 : g[i].entry.prw;
    qsort(g,list->count,sizeof(*g),by_word);
    for (size_t i=0; i<list->count; ++i) if (!n || !zc_same(g[n-1].entry,g[i].entry)) g[n++]=g[i];
    list->count=n;
    const zc_lm *lm=s->d->lm;
    for (size_t i=0; i<n; ++i) g[i].weight=g[i].common=s->opt.table ? frequency(s,g[i].entry) : g[i].common;
    if (*s->confirmed.text) {
        // 確認過前文且最後是標點時，仍以句首的機率排序。
        const char *left=han_tail(s->confirmed.text);
        if (!left) return false;
        zc_lm_next *next=malloc(n*sizeof(*next));
        if (!next) return false;
        for (size_t i=0; i<n; ++i) next[i]=(zc_lm_next){.text=g[i].entry.surface,.bytes=g[i].entry.bytes};
        zc_lm_weigh(lm,left,strlen(left),next,n);
        for (size_t i=0; i<n; ++i) g[i].weight=next[i].weight;
        free(next);
    }
    // 標點的字頻都很高，符號與部首一律排在漢字後面。字頻最高是 1。
    for (size_t i=0; i<n && (s->opt.table || forgotten(s)); ++i) {
        const char *at=g[i].entry.surface;
        uint32_t c;
        if (!zc_next_scalar(&at,at+g[i].entry.bytes,&c) || (c<0x3400 && c!=0x3007) || !zc_is_han(c)) g[i].weight-=2; // 0x3007 是「〇」
    }
    qsort(g,n,sizeof(*g),by_weight);
    if (list->count>limit) list->count=limit;
    // 有漢字就不列符號；只有假名或符號的碼表照樣列。
    while (list->count && g->weight>=0 && g[list->count-1].weight<0) --list->count;
    return true;
}

static bool find_guesses(zc_session *s, guess_list *list) {
    const char *code=s->py, *keys=s->opt.table ? s->opt.table->keys : "abcdefghijklmnopqrstuvwxy";
    size_t n=s->py_n;
    char near[ZC_ROOT_KEYS+3];
    for (size_t i=0; i<=n; ++i) {
        for (const char *c=keys; *c; ++c) {
            memcpy(near,code,i);
            near[i]=*c;
            memcpy(near+i+1,code+i,n-i);
            if (!look_up(s,list,near,n+1)) return false;
            if (i==n) continue;
            memcpy(near+i+1,code+i+1,n-i-1);
            if (*c!=code[i] && !look_up(s,list,near,n)) return false;
        }
        if (i==n) break;
        memcpy(near,code,i);
        memcpy(near+i,code+i+1,n-i-1);
        if (!look_up(s,list,near,n-1)) return false;
        if (i+1==n) continue;
        memcpy(near,code,n);
        near[i]=code[i+1];
        near[i+1]=code[i];
        if (!look_up(s,list,near,n)) return false;
    }
    if (!rank(s,list,GUESSES)) return false;
    for (size_t i=0; i<list->count; ++i) {
        if (!zc_offer(s,list->items[i].entry,s->cursor,0,false)) return false;
        option *o=s->menu+s->options-1;
        char roots[ZC_ROOT_TEXT];
        o->readings=malloc(sizeof(*o->readings));
        o->note=malloc(sizeof("猜測 ")+sizeof(roots));
        if (!o->readings || !o->note) return false;
        *o->readings=list->items[i].code;
        o->reading_count=1;
        // 標出正確的碼，使用者看得到自己錯在哪裡。
        strcpy(o->note,"猜測 ");
        strcat(o->note,zc_root_preview(s->opt.table,list->items[i].code.text,roots));
    }
    return true;
}

static bool offer_guesses(zc_session *s) {
    guess_list list={0};
    bool ok=find_guesses(s,&list);
    free(list.items);
    return ok;
}

// 倉頡整個碼是一個讀音，以 code 開頭的要自己找。詞庫依讀音的位元組順序排。
static zc_range starting(const zc_session *s, const char *code, size_t n) {
    if (s->opt.table) return find(s,code,n,true);
    size_t end=zc_lex_count(s->d->lex), edge[2]={0};
    for (int upper=0; upper<2; ++upper) {
        size_t lo=edge[0], hi=end;
        while (lo<hi) {
            size_t mid=lo+(hi-lo)/2;
            zc_syllable y;
            if (!zc_lex_reading(s->d->lex,mid,0,&y)) return (zc_range){0};
            if (strncmp(y.text,code,n)<upper) lo=mid+1;
            else hi=mid;
        }
        edge[upper]=lo;
    }
    return (zc_range){edge[0],edge[1]};
}

static bool find_forgotten(zc_session *s, const char *star, guess_list *list) {
    const char *tail=star+1;
    size_t head=(size_t)(star-s->py), rest=s->py_n-head-1;
    zc_range r=starting(s,s->py,head);
    for (guess g={0}; r.begin<r.end; ++r.begin) {
        if (!zc_lex_entry(s->d->lex,r.begin,&g.entry)) return false;
        size_t n=0;
        zc_syllable y;
        if (!s->opt.table) {
            if (!zc_lex_reading(s->d->lex,r.begin,0,&g.code)) return false;
            n=strlen(g.code.text);
        } else for (; n<g.entry.length; ++n) {
            if (n>=ZC_ROOT_KEYS || !zc_lex_reading(s->d->lex,r.begin,n,&y)) return false;
            g.code.text[n]=*y.text;
        }
        g.code.text[n]=0;
        g.order=(n<<24)+r.begin; // 最短的碼
        if (n>=head+rest && !memcmp(g.code.text+n-rest,tail,rest) && !add(list,g)) return false;
    }
    if (!rank(s,list,MATCHES)) return false;
    for (size_t i=0; i<list->count; ++i) {
        if (!zc_offer(s,list->items[i].entry,s->cursor,0,false)) return false;
        option *o=s->menu+s->options-1;
        if (!(o->readings=malloc(sizeof(*o->readings)))) return false;
        *o->readings=list->items[i].code;
        o->reading_count=1;
    }
    s->passive_menu=s->options!=0;
    return true;
}

static bool offer_forgotten(zc_session *s, const char *star) {
    guess_list list={0};
    bool ok=find_forgotten(s,star,&list);
    free(list.items);
    return ok;
}

bool zc_root_recall(zc_session *s, zc_snapshot *out) {
    char roots[ZC_ROOT_TEXT], keys[sizeof(s->root_recalled.text)];
    size_t n=0;
    for (const char *p=s->root_recalled.text; *p; ++p) keys[n++]=(char)(*p>='a' && *p<='z' ? *p-'a'+'A' : *p);
    keys[n]=0;
    zc_root_preview(s->opt.table,s->root_recalled.text,roots);
    return strcmp(roots,keys) ? zc_notice(s,out,"%s %s %s",s->commit,roots,keys) : zc_notice(s,out,"%s %s",s->commit,keys);
}

// 靈米在碼後面加 V、R、S、F、W、L、C、B 選第 2 到第 9 個字。有的碼表把它們寫成碼，有的沒有；碼表裡有就用碼表的。
static bool offer_nth(zc_session *s) {
    static const char letters[]="vrsfwlcb";
    size_t n=s->py_n;
    const char *at=s->opt.kind==ZC_KIND_LINGMI && n>1 ? strchr(letters,s->py[n-1]) : NULL;
    if (!at) return true;
    zc_range r=find(s,s->py,n-1,false);
    zc_entry e, best={0};
    float above=2;
    for (size_t skip=(size_t)(at-letters)+1; ; --skip) {
        best.prw=0;
        for (size_t i=r.begin; i<r.end && zc_lex_entry(s->d->lex,i,&e); ++i)
            if (e.prw<above && e.prw>best.prw) best=e;
        if (best.prw<=0) return true;
        if (!skip) return zc_offer(s,best,s->cursor,0,false);
        above=best.prw;
    }
}

static bool offer_code(zc_session *s, const char *code, size_t n) {
    zc_range r=find(s,code,n,false);
    zc_entry e;
    for (; r.begin<r.end && zc_lex_entry(s->d->lex,r.begin,&e); ++r.begin) {
        if (!zc_offer(s,e,s->cursor,0,false)) return false;
        option o=s->menu[s->options-1];
        o.order=e.prw;
        size_t i=s->options-1;
        for (; i && s->menu[i-1].order<o.order; --i) s->menu[i]=s->menu[i-1];
        s->menu[i]=o;
    }
    s->passive_menu=s->options!=0;
    return true;
}

// 行列打一、二碼時列簡碼，數字鍵選的是第幾格，有的格子是空的。
static bool offer_quick(zc_session *s) {
    char code[ZC_ROOT_KEYS+1]={s->opt.table->quick};
    memcpy(code+1,s->py,s->py_n);
    if (!offer_code(s,code,s->py_n+1)) return false;
    s->root_quick=s->options!=0;
    return true;
}
static size_t quick_slot(const option *o) { return (size_t)(1/o->order+0.5)-1; }

static bool exact(const zc_session *s) { return s->options && !s->menu[0].note && !forgotten(s); }

// 倉頡 z 與 yyy 開頭是符號碼，碼表看碼裡有沒有符號鍵。符號碼不自動送出。
static bool commits_guess(const zc_session *s) {
    const zc_table *t=s->opt.table;
    return s->opt.guess_auto_commit && !(t ? strpbrk(s->py,t->symbols)!=NULL : *s->py=='z' || !strncmp(s->py,"yyy",3));
}

static size_t longest_code(const zc_session *s) { return s->opt.table ? s->opt.table->longest : 5; }

static bool offer_words(zc_session *s) {
    return offer_code(s,s->py,s->py_n) && (s->options || offer_nth(s));
}

// 只打一碼時還看不出要打什麼，不猜。沒有字的碼等按空白才猜，opt.guess_auto_commit 開啟時打滿就猜。
static bool list_words(zc_session *s, bool guessing) {
    zc_close_menu(s);
    s->root_choosing=s->root_quick=false;
    if (!s->py_n) return true;
    const zc_table *t=s->opt.table;
    const char *star=forgotten(s);
    if (star) return offer_forgotten(s,star);
    if (t && t->quick && s->py_n<ZC_ROOT_KEYS && !guessing && !offer_quick(s)) return false;
    if (s->options) return true;
    if (!offer_words(s)) return false;
    // 行列的 w1、大易的 =, 列出來就能選。
    if (t && s->options && s->py_n>1 && strpbrk(s->py,t->symbols)) s->root_choosing=true;
    if (!s->options && s->py_n==longest_code(s) && commits_guess(s)) guessing=true;
    // 碼表的使用者記的是第幾個字，有字時後面不接猜測的。
    if ((s->opt.table ? guessing && !s->options : guessing || (s->options && s->py_n>1)) && !offer_guesses(s)) return false;
    s->passive_menu=s->options!=0;
    return true;
}

// 碼表的一個碼可以是好幾個字，碼也不是詞庫裡的一個讀音，照字面放。
static bool put(zc_session *s, const char *text, size_t bytes) {
    if (!zc_reserve(s,s->n+bytes+2)) return false;
    for (const char *p=text, *end=text+bytes; p<end; ) {
        cell c={0};
        size_t n=0;
        do c.literal[n]=p[n]; while (++n<4 && p+n<end && ((unsigned char)p[n]&0xc0)==0x80);
        p+=n;
        zc_insert_cell(s,c);
    }
    return true;
}

bool zc_cangjie_pick(zc_session *s, size_t id) {
    option o=s->menu[id];
    zc_syllable code={0};
    if (o.readings) code=*o.readings;
    else memcpy(code.text,s->py,s->py_n);
    if (forgotten(s)) s->root_recalled=code;
    s->py_n=0;
    s->root_choosing=s->root_quick=s->root_after_guess=false;
    bool ok=true;
    if (s->opt.table) ok=put(s,o.word,strlen(o.word));
    else {
        zc_insert_cell(s,(cell){.reading=code});
        ok=zc_lock_word(s,s->cursor-1,1,o.word,ZC_MANUAL);
    }
    zc_close_menu(s);
    return ok;
}

// 簡碼只供數字鍵選。空白、標點和失焦要送的是完整碼表裡的字。
static bool leave_quick(zc_session *s) {
    if (!s->root_quick) return true;
    zc_close_menu(s);
    s->root_quick=false;
    return offer_code(s,s->py,s->py_n);
}

bool zc_cangjie_close(zc_session *s) {
    if (!s->py_n) return true;
    if (!leave_quick(s) || (!s->options && !offer_words(s))) return false; // 候選窗可能被外殼關掉了
    if (exact(s)) return zc_cangjie_pick(s,s->root_choosing ? s->highlight : 0);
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

bool zc_direct_key(const zc_options *o, char key) {
    return o->table && strchr(o->table->direct,key) && (o->dayi_address || !o->all_symbols_halfwidth);
}

static zc_root_result put_direct(zc_session *s, char key) {
    zc_range r=find(s,&key,1,false);
    zc_entry e, word={0};
    for (; r.begin<r.end && zc_lex_entry(s->d->lex,r.begin,&e); ++r.begin)
        if (!word.bytes || (s->opt.dayi_address ? e.prw<word.prw : e.prw>word.prw)) word=e;
    return result(put(s,word.surface,word.bytes));
}

// 大易的 = 是符號碼的第一鍵，後面的可見字元都有符號，空白選符號，剩下 Tab、Shift＋Tab 可以開 Emoji 與符號選單。
static bool symbol_start(const zc_session *s) {
    return s->opt.table && s->py_n==1 && strchr(s->opt.table->symbols,*s->py);
}

static bool opens_emoji(const zc_session *s) { return symbol_start(s) && !s->opt.disable_emoji && !s->privacy; }

const char *zc_root_title(const zc_session *s) { return opens_emoji(s) ? "Tab → Emoji" : NULL; }

// 組字區顯示的是字根，Tab 提示要包含這次要送出的整段文字。行列簡碼、萬用字元、猜測及符號不提示。
bool zc_cangjie_suggest(zc_session *s) {
    if (!s->py_n || !s->passive_menu || s->root_quick || !exact(s) || symbol_start(s) ||
        s->menu[s->highlight].note) return true;
    const char *word=s->menu[s->highlight].word;
    const char *left=han_tail(s->confirmed.text);
    size_t bytes=strlen(word);
    if (!bytes || han_tail(word)!=word || !left) return true;
    if (!zc_root_suggest(s,word)) return false;
    if (s->suggestion || bytes>4*ZC_CONTEXT_WORD) return true;
    char buf[sizeof(s->confirmed.text)+4*ZC_CONTEXT_WORD];
    size_t n=strlen(left);
    memcpy(buf,left,n);
    memcpy(buf+n,word,bytes);
    zc_lm_next best=zc_lm_complete(s->d->lm,buf,n+bytes,bytes);
    if (!best.text || best.weight<s->d->tuning.min_conf) return true;
    s->suggestion=malloc(best.bytes+1);
    if (!s->suggestion) return false;
    memcpy(s->suggestion,best.text,best.bytes);
    s->suggestion[best.bytes]=0;
    return true;
}

bool zc_cangjie_accept(zc_session *s) {
    s->py_n=0;
    s->root_choosing=s->root_quick=false;
    zc_close_menu(s);
    return put(s,s->suggestion,strlen(s->suggestion));
}

static zc_root_result open_palette(zc_session *s, bool symbols) {
    if (!symbols && !opens_emoji(s)) return ZC_ROOT_DONE;
    zc_close_menu(s);
    s->py_n=0;
    s->root_choosing=false;
    return result(zc_open_palette(s,symbols,s->cursor,0));
}

static bool moves(const char *k) {
    static const char *const names[]={"PageDown","PageUp","Down","Up","Right","Left","Home","End"};
    for (size_t i=0; i<sizeof(names)/sizeof(*names); ++i) if (!strcmp(k,names[i])) return true;
    return false;
}

static bool lists(const zc_session *s) { return s->opt.table && s->opt.table->space!=ZC_SPACE_SEND; }

bool zc_table_waiting(const zc_session *s) {
    return lists(s) && s->passive_menu && !s->root_choosing && exact(s) && (s->options>1 || s->root_quick);
}

char zc_table_label(const zc_session *s, size_t id, size_t row) {
    size_t at=s->root_quick ? quick_slot(s->menu+id) : row;
    char key=at<strlen(s->keys) ? s->keys[at] : 0, code[ZC_ROOT_KEYS+1];
    if (s->root_choosing || s->menu[id].note || forgotten(s)) return key;
    if (*s->keys==' ' || !key) return 1;
    // 接上去還有碼的鍵是字根。
    memcpy(code,s->py,s->py_n);
    code[s->py_n]=key;
    return zc_table_begins(s->opt.table,code,s->py_n+1) ? 1 : key;
}

// 按空白：只有一個字就送，同碼的字列著選。方向鍵從第一個字開始，翻頁的鍵直接翻。
static zc_root_result choose(zc_session *s, const char *k, bool send, zc_snapshot *out) {
    if (!leave_quick(s)) return ZC_ROOT_ERROR;
    if (!s->options) { // 只有簡碼，沒有完整的碼
        if (!list_words(s,false)) return ZC_ROOT_ERROR;
        s->root_failed=true;
        return refuse(s,out);
    }
    if (send && s->options==1) return result(zc_cangjie_pick(s,0));
    s->root_choosing=true;
    return zc_turns_page(s,k) ? ZC_ROOT_MENU : ZC_ROOT_DONE;
}

static bool erased_within(const zc_session *s, unsigned ms) {
    return s->erased_at && s->now_ms-s->erased_at<=ms;
}

static zc_root_result erase(zc_session *s, bool all) {
    if (!all && erased_within(s,s->opt.double_backspace_ms)) {
        s->spare_erases=s->py_n-1;
        all=true;
    } else if (!all && s->py_n==1 && s->root_after_guess) s->spare_erases=1; // 第二下不能刪到剛送出的字
    s->py_n=all ? 0 : s->py_n-1;
    s->py[s->py_n]=0;
    s->erased_at=s->opt.double_backspace_ms ? s->now_ms : 0;
    return result(list_words(s,false));
}

// 習慣一個一個刪的人會多按幾下。碼已經清掉了，每下隔 0.3 秒內就不動作，免得刪到前面打好的字。
static bool absorb_erase(zc_session *s) {
    if (!s->spare_erases || !erased_within(s,300)) return false;
    --s->spare_erases;
    s->erased_at=s->now_ms;
    return true;
}

static zc_root_result choosing_key(zc_session *s, const char **key, zc_snapshot *out) {
    const zc_table *t=s->opt.table;
    const char *k=*key, *digit=zc_menu_digit(k);
    size_t size=s->opt.candidate_page_size, id=s->highlight;
    if (moves(k)) return ZC_ROOT_MENU;
    if (!strcmp(k," ") && t->space==ZC_SPACE_PAGE && s->options>size) {
        *key="PageDown";
        return ZC_ROOT_MENU;
    }
    if (!strcmp(k," ") || !strcmp(k,"Enter")) return result(zc_cangjie_pick(s,id));
    if (!strcmp(k,"Backspace") || !strcmp(k,"Escape")) return erase(s,*k=='E');
    const char *at=digit || !k[1] ? strchr(s->keys,digit ? *digit : *k) : NULL;
    if (at) {
        id=id/size*size+(size_t)(at-s->keys);
        return id<s->options ? result(zc_cangjie_pick(s,id)) : refuse(s,out);
    }
    if (k[1] && strncmp(k,"KP",2)) return ZC_ROOT_DONE;
    // 直接打下一個字或標點，先收下選到的字。
    if (!zc_cangjie_pick(s,id)) return ZC_ROOT_ERROR;
    if (k[1]) return ZC_ROOT_PASS;
    if (zc_direct_key(&s->opt,*k)) return put_direct(s,*k);
    return zc_table_root(t,*k) ? ZC_ROOT_NEXT : ZC_ROOT_PASS;
}

// 送出反白的猜測，同一鍵開始下一個字。
static zc_root_result commit_guess(zc_session *s) {
    if (!zc_cangjie_pick(s,s->highlight)) return ZC_ROOT_ERROR;
    s->root_after_guess=true;
    return ZC_ROOT_NEXT;
}

zc_root_result zc_cangjie_key(zc_session *s, const char **key, zc_snapshot *out) {
    const char *k=*key;
    if (s->options && !s->passive_menu) return ZC_ROOT_PASS;
    const zc_table *t=s->opt.table;
    bool failed=s->root_failed;
    s->root_failed=false;
    if (symbol_start(s) && (!strcmp(k,"Tab") || !strcmp(k,"BackTab"))) return open_palette(s,*k=='B');
    if (s->root_choosing && s->py_n && s->options) return choosing_key(s,key,out);
    if (t && !s->py_n && !k[1]) {
        if (zc_direct_key(&s->opt,*k)) return put_direct(s,*k);
        if (!zc_table_root(t,*k)) return ZC_ROOT_PASS;
    }
    if (symbol_start(s) && !k[1] && *k!=' ') {
        if (!zc_root_append(s,*k>='A' && *k<='Z' ? *k|32 : *k)) return ZC_ROOT_ERROR;
        if (zc_table_begins(t,s->py,s->py_n)) return result(list_words(s,false));
        s->py[--s->py_n]=0;
        return refuse(s,out);
    }
    const char *digit=zc_menu_digit(k);
    if (s->root_quick && (digit || !k[1])) {
        const char *at=strchr(s->keys,digit ? *digit : *k);
        char code[ZC_ROOT_KEYS+1];
        memcpy(code,s->py,s->py_n);
        code[s->py_n]=at ? *at : 0;
        if (at && !zc_table_begins(t,code,s->py_n+1)) {
            for (size_t i=0; i<s->options; ++i)
                if (quick_slot(s->menu+i)==(size_t)(at-s->keys)) return result(zc_cangjie_pick(s,i));
            return refuse(s,out);
        }
    }
    const size_t longest=longest_code(s);
    bool root=!k[1] && is_root(s,*k);
    bool pick=t && !k[1] && *k!=' ' && s->py_n && s->options && strchr(s->keys,*k) && (*s->keys!=' ' || !exact(s));
    if (can_forget(s) && ((*k==ZC_ROOT_ANY && !pick) || !strcmp(k,"KP*"))) {
        if (s->py_n>=longest || forgotten(s)) return refuse(s,out);
        return result(zc_root_append(s,ZC_ROOT_ANY) && list_words(s,false));
    }
    // 第一個就有 note，列出的只有錯碼的猜測。
    if (root && s->py_n && s->options && s->menu[0].note && commits_guess(s)) {
        if (pick) return ZC_ROOT_MENU;
        return t && !zc_table_root(t,*k) ? refuse(s,out) : commit_guess(s);
    }
    // 沒有這個碼時按過空白，接著打的是下一個字，不接在錯的碼後面。不看畫面打字時只會少一個字。
    if (root && !pick && failed) {
        if (!zc_table_root(t,*k)) { // 行列沒有數字開頭的碼
            s->root_failed=true;
            return refuse(s,out);
        }
        s->py_n=0;
        s->root_after_guess=false;
    }
    if (root && forgotten(s)) {
        // 候選已經列出，又是字根又是選字鍵的，還有符合的字才當字根。行列的數字只有符號用，一律選字。
        if (pick && (s->py_n>=longest || strchr(t->symbols,*k))) return ZC_ROOT_MENU;
        if (s->py_n>=longest) return refuse(s,out);
        if (!zc_root_append(s,*k) || !list_words(s,false)) return ZC_ROOT_ERROR;
        if (!pick || s->options) return ZC_ROOT_DONE;
        s->py[--s->py_n]=0;
        return list_words(s,false) ? ZC_ROOT_MENU : ZC_ROOT_ERROR;
    }
    if (root && (pick || (t && s->py_n>=longest))) {
        // 接上去沒有碼的鍵：是選字鍵就選字，靈米的 V、R、S、F 等看前面的碼有幾個字，其他的不收。
        if (!zc_root_append(s,*k)) return ZC_ROOT_ERROR;
        zc_range r=find(s,s->py,s->py_n,true);
        if (r.begin==r.end) {
            if (!pick && s->py_n<=ZC_ROOT_KEYS) {
                if (!list_words(s,false)) return ZC_ROOT_ERROR;
                if (s->options) return ZC_ROOT_DONE;
            }
            s->py[--s->py_n]=0;
            if (pick) return ZC_ROOT_MENU;
            if (!list_words(s,false)) return ZC_ROOT_ERROR;
            return refuse(s,out);
        }
        return result(list_words(s,false));
    }
    if (root) {
        if (s->py_n==longest) return refuse(s,out);
        return result(zc_root_append(s,*k) && list_words(s,false));
    }
    if (!s->py_n) return !strcmp(k,"Backspace") && absorb_erase(s) ? ZC_ROOT_DONE : ZC_ROOT_PASS;
    if (!strcmp(k,"Backspace") || !strcmp(k,"Escape")) return erase(s,*k=='E');
    if (s->options) {
        if (pick) return ZC_ROOT_MENU;
        if (digit && (!t || strchr(s->keys,*digit))) { *key=digit; return ZC_ROOT_MENU; }
        bool send=!strcmp(k," ") || !strcmp(k,"Enter");
        if (lists(s) && exact(s) && (send || moves(k))) return choose(s,k,send,out);
        if (send) return result(zc_cangjie_pick(s,s->highlight));
        if (moves(k)) return ZC_ROOT_MENU;
    } else if (!strcmp(k," ") || !strcmp(k,"Down")) {
        if (!list_words(s,true)) return ZC_ROOT_ERROR;
        s->root_failed=t!=NULL;
        return s->options ? ZC_ROOT_DONE : refuse(s,out);
    } else if (!strcmp(k,"Enter")) return result(zc_cangjie_close(s));
    if (k[1] && strncmp(k,"KP",2)) return ZC_ROOT_DONE; // Tab、Delete 等編輯鍵不動還沒打完的碼
    // 標點接在後面時先收下前一個字。沒有字的碼不能悄悄送出字母。
    if (!leave_quick(s)) return ZC_ROOT_ERROR;
    if ((digit && !lists(s)) || !exact(s)) return refuse(s,out);
    if (!zc_cangjie_pick(s,0)) return ZC_ROOT_ERROR;
    return !k[1] && zc_direct_key(&s->opt,*k) ? put_direct(s,*k) : ZC_ROOT_PASS;
}
