#include "session_internal.h"
#include "zigen.h"
#include "third_party/yyjson/yyjson.h"
#include "scalar.h"

// 與 inputstyle.Rules.Validate 使用同一組值。未知規則不能悄悄變成預設操作。
static unsigned rule(yyjson_val *obj, const char *name, const char *const *values, bool *valid) {
    yyjson_val *item=yyjson_obj_get(obj,name);
    for (unsigned i=0; values[i]; ++i) if (yyjson_equals_str(item,values[i])) return i;
    *valid=false;
    return 0;
}

bool zc_apply_style(zc_options *options, const char *json, size_t bytes) {
    if (!options || !json) return false;
    yyjson_doc *doc=yyjson_read(json,bytes,0);
    if (!doc) return false;
    yyjson_val *obj=yyjson_doc_get_root(doc);
    uint64_t page=yyjson_get_uint(yyjson_obj_get(obj,"candidate_page_size"));
    bool ok=yyjson_get_uint(yyjson_obj_get(obj,"version"))==1 && (page>=8 && page<=10);
    zc_input_style r={.version=1};
#define RULE(name,...) rule(obj,#name,(const char *const[]){__VA_ARGS__,NULL},&ok)
    r.punctuation=RULE(punctuation,"0c","microsoft","standard","chewing");
    r.shift_space=RULE(shift_space,"disabled","fullwidth","space","single");
    r.shift_letter=RULE(shift_letter,"inline","commit","lower");
    r.tab=RULE(tab,"0c","cycle","segment");
    r.candidate_tab=RULE(candidate_tab,"length","grid","next");
    r.caps_lower=RULE(caps_letter,"platform","lower");
    r.horizontal=RULE(candidate_navigation,"0c","horizontal");
    r.reopen_tone=RULE(shift_delete,"0c","tone");
    r.up_cycle=RULE(up,"0c","cycle");
    r.space_select=RULE(candidate_space,"page","select");
    r.enter_commit=RULE(candidate_enter,"select","commit");
#undef RULE
    yyjson_doc_free(doc);
    if (ok) {
        options->style=r;
        options->candidate_page_size=(unsigned)page;
    }
    return ok;
}

bool zc_ms_raw(char key) {
    return key && strchr("\\'\"<>?",key)!=NULL;
}

zc_idle_keys zc_style_keys(const zc_options *o) {
    zc_options root;
    if (o->kind!=ZC_KIND_ZHUYIN) {
        root=*o;
        zc_root_options(&root);
        o=&root;
    }
    bool mixed=(o->layout==ZC_STANDARD || o->layout==ZC_ETEN) && o->mixed_input && (!o->toneless || o->mixed_with_toneless);
    zc_idle_keys keys={.tone_mark=!mixed};
    size_t n=0,w=0;
    for (char k='!'; k<='~'; ++k) {
        bool phonetic=zc_phonetic_key(o->layout,k);
        bool punct=zc_punct(o->layout,k)!=NULL;
        // 符號選單按鍵設成只有 Shift＋' 時，反引號沒在組字交還應用程式；微軟標點習慣的反引號前導不受影響。
        bool backtick=k=='`' && (o->symbol_menu_key!=ZC_SYMBOL_MENU_SHIFT_APOSTROPHE ||
                                  o->style.punctuation==ZC_PUNCT_MS);
        bool use=phonetic || punct || backtick || (k=='=' && !o->disable_emoji) ||
                 (o->layout>=ZC_PINYIN && !o->table && k>='a' && k<='z');
        // 全形時原本交還宿主的可見鍵也要接收，交由 style_key 轉全形。
        keys.full_width[w++]=k;
        // 碼表的字根鍵一定要收，不受標點寬度與標點操作影響。不能當第一碼的（行列的數字）沒在打字時還是原本的鍵。
        if (o->table && (zc_table_root(o->table,k) || zc_direct_key(o,k))) {
            keys.idle[n++]=k;
            continue;
        }
        if (!use && !(mixed && !strchr("=+*%$#@|",k))) continue;
        if (o->style.punctuation==ZC_PUNCT_MS && zc_ms_raw(k)) continue;
        if (punct && (o->all_symbols_halfwidth || (o->shift_symbol_halfwidth &&
            (strchr("~!@#$%^&*()_+{}|:?",k) || (o->layout>=ZC_PINYIN && strchr("<>\"",k)))))) continue;
        keys.idle[n++]=k;
    }
    if (o->style.shift_letter!=ZC_LETTER_INLINE) strcpy(keys.idle+n,"ABCDEFGHIJKLMNOPQRSTUVWXYZ");
    return keys;
}

// 新酷音樣式的 Tab 在句尾循環斷詞，在句中只切換游標處的詞界，盡量保留其他詞界。
// 依長詞優先走訪，與 Go 的 changeSegmentation 一樣最多 2048 個節點、64 種切法。
// 用每個起點上次嘗試的詞長回溯，不因長句遞迴，也不需要保留全部切法。
typedef struct {
    size_t offset, next, previous;
    bool current, path, best;
} cut;

static bool exists(zc_session *s, const char *word, size_t bytes, size_t at, size_t len) {
    for (size_t i=at; i<at+len; ++i)
        if (s->cells[i].untoned || s->cells[i].abbreviated) return false;
    matches it=zc_matches(s->d,s->input+at,len);
    zc_entry e;
    while (zc_next(s->d,&it,&e))
        if (e.bytes==bytes && !memcmp(e.surface,word,bytes)) return true;
    return false;
}

bool zc_change_segmentation(zc_session *s) {
    size_t n=s->n;
    if (n<2 || !s->cursor) return true;
    for (size_t i=0; i<n; ++i) if (*s->cells[i].literal) return true;
    cut *c=calloc(n+1,sizeof(*c));
    if (!c) return false;
    char *word=malloc(n*4+1);
    bool ok=word!=NULL;
    if (!ok) goto done;
    size_t bytes=0;
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.e.bytes>4*n-bytes) goto done;
        memcpy(word+bytes,g.word,g.e.bytes);
        bytes+=g.e.bytes;
        c[g.end].current=true;
    }
    word[bytes]=0;
    const char *p=word;
    for (size_t i=1; i<=n; ++i) {
        uint32_t r;
        if (!zc_next_scalar(&p,word+bytes,&r)) goto done;
        c[i].offset=(size_t)(p-word);
    }
    if (p!=word+bytes) goto done;
    size_t limit=zc_limit(s->d), at=0, choices=0, visits=1, best=n+1;
    bool found=false;
    c[0].next=n<limit ? n : limit;
    while (choices<64 && visits<=2048) {
        if (at==n) {
            ++choices;
            size_t diff=0;
            for (size_t i=1; i<n; ++i) diff+=c[i].current!=c[i].path;
            bool cycle=s->cursor==n;
            if (cycle ? (!found && choices==1) || found :
                c[s->cursor].current!=c[s->cursor].path && diff<best) {
                for (size_t i=1; i<=n; ++i) c[i].best=c[i].path;
                if (cycle && found) break;
                best=diff;
            }
            if (cycle && !diff) found=true;
        }
        if (!c[at].next) {
            if (!at) break;
            c[at].path=false;
            at=c[at].previous;
            continue;
        }
        size_t len=c[at].next--, end=at+len;
        if (!exists(s,word+c[at].offset,c[end].offset-c[at].offset,at,len)) continue;
        c[end].path=true;
        c[end].previous=at;
        c[end].next=n-end<limit ? n-end : limit;
        at=end;
        ++visits;
    }
    if (choices<2 || (s->cursor==n ? !found : best>n)) goto done;
    size_t start=0;
    for (size_t i=1; i<=n; ++i) if (c[i].best) {
        char keep=word[c[i].offset];
        word[c[i].offset]=0;
        ok=zc_lock_word(s,start,i-start,word+c[start].offset,ZC_MANUAL);
        if (!ok) goto done;
        s->cells[start].segmentation=true;
        word[c[i].offset]=keep;
        start=i;
    }
done:
    free(word);
    free(c);
    return ok;
}
