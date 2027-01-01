#include "zigen.h"
#include "custom_internal.h"
#include "scalar.h"

void zc_root_options(zc_options *o) {
    // 字母是字根，標點與數字的分配同拼音鍵盤，不受使用者的注音排列影響。
    o->layout=ZC_PINYIN;
    // 字根碼沒有聲調與近音。
    o->toneless=o->abbreviation=o->mixed_input=o->mixed_with_toneless=o->nine_segment=false;
    o->auto_candidates=false;
    o->halfwidth_backslash=o->halfwidth_underscore=false;
    // 倉頡、速成的 , . ; 直接打得出「，。；」，加 Shift 改打《》與半形雙引號。選了「靈犀」（classic）或其他標點操作就照原本的標點。
    // 其他碼表不變：行列、大易的 , . ; 是字根，要靠 Shift 打「，。；」。
    o->title_marks=o->halfwidth_double_quote=o->style.punctuation==ZC_PUNCT_DEFAULT &&
        (o->kind==ZC_KIND_QUICK || o->kind==ZC_KIND_CANGJIE);
    o->fuzzy_select=o->fuzzy_auto=0;
    o->spatial=(zc_spatial_options){0};
    o->rerank=NULL;
    // 只有字根產品自己的個人資料可供字根補全使用。
    if (!o->root_words) o->no_learning=true;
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

// 只比對已顯示的漢字，與碼表、注音讀音及同碼候選的順序無關。
// 長度以字計，at 是 UTF-8 位元組的起點。遇到非漢字就重新開始。
typedef struct {
    char text[4*ZC_CUSTOM_LENGTH+1];
    size_t at[ZC_CUSTOM_LENGTH+1], n;
} root_tail;

static void push(root_tail *t, const char *p, size_t len) {
    if (t->n==ZC_CUSTOM_LENGTH) {
        size_t drop=t->at[1];
        memmove(t->text,t->text+drop,t->at[t->n]-drop);
        for (size_t i=1; i<=t->n; ++i) t->at[i-1]=t->at[i]-drop;
        --t->n;
    }
    size_t pos=t->at[t->n];
    memcpy(t->text+pos,p,len);
    t->text[pos+len]=0;
    t->at[++t->n]=pos+len;
}

static void append_tail(root_tail *t, const char *word) {
    const char *end=word+strlen(word);
    while (word<end) {
        const char *p=word;
        uint32_t c;
        if (!zc_next_scalar(&word,end,&c)) { t->n=0; return; }
        if (zc_is_han(c)) push(t,p,(size_t)(word-p));
        else t->n=0;
    }
}

typedef struct {
    const zc_personal *model;
    zc_entry word;
    double score, prior;
} preferred_word;

static double strength(const zc_personal *model, zc_entry word) {
    if (!model) return 0;
    const blob *b=wordval(model,WORD_EV,word);
    if (!b) return 0;
    evidence e=decayed(usage(b),model->now);
    return e.recent+e.lasting;
}

static void frequent(void *ctx, const char *text, size_t bytes, double prior) {
    preferred_word *best=ctx;
    zc_entry w={.surface=text,.bytes=bytes};
    double score=strength(best->model,w);
    // 單次使用的近期及長期分數各至多 1，至少要用過兩次才取代一般建議。
    if (score>2 && (score>best->score || (score==best->score && prior>best->prior)))
        *best=(preferred_word){best->model,w,score,prior};
}

static bool offer(zc_session *s, zc_entry word, size_t prefix, size_t current) {
    size_t skip=zc_by_char(s->opt.kind) ? prefix-current : 0;
    s->suggestion=malloc(word.bytes-skip+1);
    if (!s->suggestion) return false;
    memcpy(s->suggestion,word.surface+skip,word.bytes-skip);
    s->suggestion[word.bytes-skip]=0;
    s->suffix_offset=zc_by_char(s->opt.kind) ? 0 : prefix;
    s->root_hint=true;
    return true;
}

bool zc_root_suggest(zc_session *s, const char *candidate) {
    const zc_personal *model=s->opt.root_words;
    if (!model || s->local_blocked || s->learning_cleared) return true;
    const zc_custom *custom=model->custom;
    bool learn=!s->opt.no_learning && model->fields[WORD_EV].used;
    if ((!custom || !custom->root_count) && !learn) return true;
    root_tail t={0};
    size_t current=0;
    if (candidate) {
        append_tail(&t,s->confirmed.text);
        append_tail(&t,candidate);
        current=strlen(candidate);
    } else {
        for (size_t i=s->count>ZC_CUSTOM_LENGTH ? s->count-ZC_CUSTOM_LENGTH : 0; i<s->count; ++i)
            append_tail(&t,s->path[i].word);
    }
    // 自訂詞優先，同前綴時先看使用習慣，再依清單順序。較長的前綴優先。
    for (size_t i=0; custom && i<t.n; ++i) {
        size_t prefix=t.at[t.n]-t.at[i];
        if (prefix<current) break;
        preferred_word best={0};
        for (size_t j=0; j<custom->root_count; ++j) {
            zc_entry w=text(custom->root_phrases[j]);
            if (w.bytes<=prefix || memcmp(w.surface,t.text+t.at[i],prefix)) continue;
            double score=learn ? strength(model,w) : 0;
            if (!best.word.surface || score>best.score) best=(preferred_word){model,w,score,0};
        }
        if (best.word.surface) return offer(s,best.word,prefix,current);
    }
    for (size_t i=t.n>3 ? t.n-3 : 0; learn && i<t.n; ++i) {
        size_t prefix=t.at[t.n]-t.at[i];
        if (prefix<current) break;
        preferred_word best={.model=model};
        zc_lm_completions(s->d->lm,t.text+t.at[i],prefix,t.n-i,frequent,&best);
        if (best.word.surface) return offer(s,best.word,prefix,current);
    }
    return true;
}

// 只記已送出且在系統詞庫或自訂清單中的完整詞。逐字輸入跨提交時只接外殼確認過的前文。
// 沿用 user.json 的詞面使用證據與時間衰減，不存按鍵、整句、任意字串或字根讀音。
bool zc_root_learn(zc_session *s) {
    zc_personal *model=s->opt.root_words;
    if (!model || s->local_blocked || s->english || model->blocked!=ZC_STORE_OK) return true;
    const zc_custom *custom=model->custom;
    root_tail t={0};
    if (zc_by_char(s->opt.kind)) append_tail(&t,s->confirmed.text);
    model->writing=true;
    const char *q=s->preedit, *end=q+strlen(q);
    while (q<end && !model->failed) {
        const char *p=q;
        uint32_t c;
        if (!zc_next_scalar(&q,end,&c)) break;
        if (!zc_is_han(c)) { t.n=0; continue; }
        push(&t,p,(size_t)(q-p));
        const char *word=NULL;
        size_t longest=0;
        for (size_t i=0; custom && i<custom->root_count; ++i) {
            const char *w=custom->root_phrases[i];
            size_t len=strlen(w);
            if (len>longest && len<=t.at[t.n] && !memcmp(t.text+t.at[t.n]-len,w,len)) {
                word=w;
                longest=len;
            }
        }
        for (size_t i=t.n>4 ? t.n-4 : 0; !word && i+1<t.n; ++i) {
            const char *w=t.text+t.at[i];
            if (zc_lm_find(s->d->lm,w,t.at[t.n]-t.at[i])!=ZC_UNSEEN_ID) word=w;
        }
        if (!word || zc_personal_forgotten(model,word)) continue;
        evidence e=accumulated(usage(get(model,WORD_EV,word)),model->now,1);
        if (!putval(model,WORD_EV,word,&e,sizeof e)) model->failed=true;
    }
    bool changed=model->journal!=NULL;
    if (!finish(model,model->serial,NULL)) return false;
    s->root_changed|=changed;
    return true;
}
