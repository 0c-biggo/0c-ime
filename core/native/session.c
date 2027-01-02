#include "session_internal.h"
#include <math.h>
#include "scalar.h"
#include "pinyin.h"
#include "zigen.h"
#include "zhconv.h"

static void free_items(option *items, size_t count) {
    for (size_t i=0; i<count; ++i) {
        free(items[i].word);
        free(items[i].readings);
        free(items[i].note);
        free(items[i].display);
    }
}

static void clear_cycle(zc_session *s) {
    free_items(s->cycle.menu,s->cycle.count);
    free(s->cycle.menu);
    s->cycle.menu=NULL;
    s->cycle.count=0;
}

void zc_close_menu(zc_session *s) {
    free(s->title);
    s->title=NULL;
    if (s->keep_cycle && s->options) {
        s->cycle.menu=s->menu;
        s->cycle.count=s->options;
        s->cycle.cap=s->menu_cap;
        s->cycle.index=s->highlight;
        s->cycle.split=s->split;
        s->cycle.kind=s->menu_kind;
        s->cycle.before=s->before;
        s->menu=NULL;
        s->menu_cap=0;
        s->keep_cycle=false;
    } else free_items(s->menu,s->options);
    s->split=0;
    s->passive_menu=false;
    s->options = s->highlight = 0;
    s->menu_kind = NORMAL_MENU;
}

static void clear_path(zc_session *s) {
    for (size_t i = 0; i < s->count; ++i) free(s->path[i].word);
    s->count = 0;
    free(s->suggestion);
    s->suggestion = NULL;
}

static void clear_latin(zc_session *s) {
    s->latin[0] = s->accepted[0] = 0;
    s->choice = AUTO;
    s->assisted = 0;
    s->dismissed = false;
}

static void reset(zc_session *s) {
    zc_clear_document(s);
    zc_clear_predictions(s);
    zc_ranking_reset(&s->ranking);
    zc_close_menu(s);
    clear_path(s);
    zc_reset(&s->comp);
    zc_reset(&s->retype);
    s->may_retype=false;
    clear_latin(s);
    if (s->nine) s->nine->count=0;
    s->py_n=s->sp_at=0;
    s->root_quick=s->root_choosing=s->root_failed=s->root_after_guess=false;
    zc_clear_tails(s);
    zc_forget_repair(s);
    s->repair_length=0;
    clear_cycle(s);
    s->style_grid=s->symbol_prefix=false;
    s->symbol_pending=false;
    s->n = s->cursor = s->run_count = 0;
    s->pending_keys=NULL;
    zc_collect_keys(s);
    s->suffix[0] = s->refused = 0;
    s->tone = 0;
    s->dismissed = s->space_commit = s->local_blocked = s->learning_cleared = false;
    s->preview=s->marking=s->palette_commit=false;
    s->kaomoji=(zc_range){0};
    s->appended=s->auto_changed=false;
    s->digit_left=false;
    s->privacy = s->tone_done = s->dropped = s->blocked = false;
}

static bool valid_keys(const char *keys, size_t page_size) {
    if (!keys) return false;
    size_t n=strlen(keys);
    if (n!=page_size && n!=10) return false;
    for (size_t i=0; i<n; ++i) {
        char c=keys[i];
        if (c<'!' || c>'~' || (c>='A' && c<='Z') || memchr(keys,c,i)) return false;
    }
    return true;
}

// 只有一鍵一符號的注音排列能用下一鍵決定音節邊界。拼音由另一套規則處理。
static bool toneless_zhuyin(const zc_options *o) {
    return o->toneless && (o->layout==ZC_STANDARD || o->layout==ZC_ETEN);
}

bool zc_needs_charfreq(const zc_options *o) {
    return (o->layout>=ZC_PINYIN && !zc_by_char(o->kind)) || toneless_zhuyin(o);
}

zc_session *zc_session_new(zc_personal *p, const zc_lm *lm, zc_options options) {
    if (!p || !lm || (unsigned)options.layout > ZC_XIAOHE || (unsigned)options.kind >= ZC_KINDS ||
        !options.table!=(options.kind<ZC_KIND_LINGMI) || zc_lex_roots(p->lex)!=(options.kind!=ZC_KIND_ZHUYIN)) return NULL;
    if (options.kind!=ZC_KIND_ZHUYIN) zc_root_options(&options);
    zc_session *s = calloc(1,sizeof(*s));
    if (!s) return NULL;
    s->model = p;
    s->opt = options;
    if (options.rerank && !options.rerank->observe &&
        (!options.rerank->model.vocab || !options.rerank->model.score))
        s->opt.rerank=NULL;
    s->opt.candidate_page_size=options.candidate_page_size==8 || options.candidate_page_size==9 ?
                                options.candidate_page_size : 10;
    if (options.candidate_rows!=4 && options.candidate_rows!=6) s->opt.candidate_rows=2;
    strcpy(s->keys,options.table ? options.table->select :
                   valid_keys(options.selection_keys,s->opt.candidate_page_size) ? options.selection_keys : "1234567890");
    // 行列的簡碼固定十格，大易的選字鍵有十個，每頁不跟著操作習慣變少。
    if (strlen(s->keys)<s->opt.candidate_page_size || (options.table && options.table->space!=ZC_SPACE_SEND))
        s->opt.candidate_page_size=(unsigned)strlen(s->keys);
    s->keys[s->opt.candidate_page_size]=0;
    s->opt.selection_keys=s->keys;
    s->py_toneless=options.layout>=ZC_PINYIN && options.toneless;
    s->opt.toneless=toneless_zhuyin(&options);
    s->opt.abbreviation &= s->opt.toneless;
    s->opt.mixed_input &= (options.layout==ZC_STANDARD || options.layout==ZC_ETEN) && (!s->opt.toneless || options.mixed_with_toneless); // 混打判斷以注音字符為準（#158）
    s->opt.fuzzy_auto &= 15;
    s->opt.fuzzy_select=(options.fuzzy_select|options.fuzzy_auto)&15;
    s->d = zc_decoder_new(p->lex,lm);
    if (!s->d) { free(s); return NULL; }
    if (options.tuning) {
        s->d->tuning=*options.tuning;
        s->opt.tuning=&s->d->tuning;
    }
    if (options.chars || zc_needs_charfreq(&options)) {
        s->d->chars=options.chars ? options.chars : zc_charfreq_new(p->lex,lm);
        if (!zc_charfreq_matches(s->d->chars,p->lex,lm)) { zc_session_free(s); return NULL; }
    }
    if (s->opt.abbreviation || (options.spatial.weight>0 &&
        (options.spatial.missed>0 || zc_merging(s)))) {
        s->nine=zc_nine_new(p->lex,lm);
        if (!s->nine) { zc_session_free(s); return NULL; }
    }
    zc_decoder_set_personal(s->d,p);
    return s;
}

void zc_session_free(zc_session *s) {
    if (!s) return;
    zc_session_free(s->touch_preview);
    reset(s);
    zc_destroy(&s->comp);
    zc_destroy(&s->toggle.comp);
    zc_destroy(&s->retype);
    free(s->english_left);
    free(s->py);
    free(s->py_preview);
    zc_undo_free(s->undo);
    if (!s->opt.chars) zc_charfreq_free(s->d->chars);
    zc_decoder_free(s->d);
    free(s->cells);
    free(s->path);
    free(s->locks);
    free(s->local);
    free(s->input);
    free(s->rows);
    free(s->variants);
    free(s->hypotheses);
    free(s->nine);
    free(s->segments);
    free(s->corrected);
    free(s->completion);
    free(s->menu);
    free(s->preedit);
    free(s->styles);
    free(s->commit);
    free(s->notice);
    zc_clear_verbatim(s);
    free(s->verbatim);
    free(s);
}

static char *copy_word(zc_entry e) {
    char *w = malloc(e.bytes+1);
    if (w) { memcpy(w,e.surface,e.bytes); w[e.bytes] = 0; }
    return w;
}

static bool reserve_rows(zc_session *s, size_t cap, size_t stride) {
    if (cap>SIZE_MAX/sizeof(zc_variants)) return false;
    zc_reading_row *rows=realloc(s->rows,cap*sizeof(*rows));
    if (!rows) return false;
    s->rows=rows;
    zc_variants *v=realloc(s->variants,cap*sizeof(*v));
    if (!v) return false;
    s->variants=v;
    if (cap>SIZE_MAX/stride/sizeof(*s->hypotheses)) return false;
    zc_hypothesis *h=realloc(s->hypotheses,cap*stride*sizeof(*h));
    if (!h) return false;
    s->hypotheses=h;
    s->variant_stride=stride;
    for (size_t i=0; i<cap; ++i) v[i].items=h+i*stride;
    return true;
}

bool zc_reserve(zc_session *s, size_t n) {
    size_t stride=s->nine ? ZC_NINE_MAX*(s->opt.nine_segment ? 10 : 5) : ZC_MAX_READINGS;
    if (s->opt.abbreviation || s->opt.spatial.weight>0) stride=ZC_TOUCH_STRIDE;
    if (n <= s->capacity && (!s->nine || s->variant_stride==stride)) return true;
    size_t cap = s->capacity;
    cell *cells = zc_grow(s->cells,&cap,n,sizeof(cell));
    if (!cells) return false;
    s->cells = cells;
    if (cap > SIZE_MAX/sizeof(segment)) return false;
    segment *path = realloc(s->path,cap*sizeof(segment));
    if (!path) return false;
    s->path = path;
    zc_syllable *input = realloc(s->input,cap*sizeof(*input));
    if (!input) return false;
    s->input = input;
    zc_entry *locks = realloc(s->locks,cap*sizeof(*locks));
    if (!locks) return false;
    s->locks = locks;
    zc_range *corrected=realloc(s->corrected,(cap+1)*sizeof(*corrected));
    if (!corrected) return false;
    s->corrected=corrected;
    if (s->rows || s->nine || s->opt.spatial.weight>0 || s->opt.layout>=ZC_HSU || s->opt.toneless || s->opt.fuzzy_select) {
        if (!reserve_rows(s,cap,stride)) return false;
    }
    if (s->nine && s->opt.nine_segment) {
        zc_nine_segment *v=realloc(s->segments,cap*sizeof(*v));
        if (!v) return false;
        s->segments=v;
    }
    s->capacity = cap;
    return true;
}

// 插入或刪除會使跨過編輯位置的手選及拒絕無效。
typedef enum { RELEASE_LOCK, EDIT_CELLS, SPLIT_LITERAL } unlock_mode;

static void unlock(zc_session *s, size_t at, size_t end, unlock_mode mode) {
    bool edit=mode!=RELEASE_LOCK;
    s->merge_dirty=s->segment_dirty=true;
    s->dirty = true;
    s->appended=false;
    for (size_t i = 0; i < end && i < s->n; ++i) {
        cell *x = s->cells+i;
        if (edit && x->width && i+x->width>at) {
            size_t bytes=strlen(x->reading.text);
            if (end>at && at==i+x->width-1 && bytes%3==2) {
                --x->width;
                x->reading.text[bytes-2]=0;
                x->unfinished=true;
            } else {
                x->width=0;
                x->history=NULL;
            }
            x->prefix=false;
            *x->keys=0;
        }
        if (edit && i+x->rejected_len > at) x->rejected_len = 0;
        if (x->span && i+x->span > at) {
            for (size_t j = 0; j < x->span; ++j) {
                cell *c=s->cells+i+j;
                c->fixed[0]=0;
                c->suggested=false;
                // 字面符號切開跨音手選詞，兩半仍各自沿用手選的詞庫讀音。
                if (mode!=SPLIT_LITERAL || !c->near_lock) {
                    c->locked_reading.text[0]=0;
                    c->near_lock=false;
                }
            }
            x->boundary=0;
            x->segmentation=false;
            x->span = 0;
            x->source = ZC_PASSIVE;
        }
    }
}

void zc_unlock_reading(zc_session *s, size_t at) {
    unlock(s,at,at+1,RELEASE_LOCK);
}

static void protect_fragment(zc_session *s, size_t start, size_t len, zc_entry word, size_t off, int edge) {
    for (size_t j=0; j<len; ++j) {
        zc_entry ch=zc_slice(word,off+j,off+j+1);
        if (!ch.bytes || ch.bytes>4) return;
        memcpy(s->cells[start+j].fixed,ch.surface,ch.bytes);
        s->cells[start+j].fixed[ch.bytes]=0;
    }
    cell *x=s->cells+start;
    x->span=len;
    x->source=ZC_SKIP;
    x->boundary=edge;
}

void zc_insert_cell(zc_session *s, cell c) {
    // 先取前一次解碼的畫面。插入一串英數時，只有第一個字元會切開詞。
    size_t cut=s->cursor;
    segment split={0};
    if (*c.literal && !s->dirty && cut && cut<s->n) {
        for (size_t i=0; i<s->count; ++i) {
            segment g=s->path[i];
            if (g.start<cut && cut<g.end) { split=g; break; }
        }
    }
    bool append=!s->dirty && s->cursor==s->n && !*c.literal;
    unlock(s,cut,cut,split.end ? SPLIT_LITERAL : EDIT_CELLS);
    s->appended=append;
    cell *at = s->cells+s->cursor;
    memmove(at+1,at,(s->n-s->cursor)*sizeof(cell));
    ++s->cursor;
    *at = c;
    ++s->n;
    if (split.end) {
        protect_fragment(s,split.start,cut-split.start,split.e,0,1);
        protect_fragment(s,cut+1,split.end-cut,split.e,cut-split.start,-1);
    }
}

void zc_cut_tail(zc_session *s, size_t start) {
    unlock(s,start,s->n,EDIT_CELLS);
    s->n=s->cursor=start;
}

void zc_erase_cell(zc_session *s, size_t at) {
    unlock(s,at,at+1,EDIT_CELLS);
    --s->n;
    memmove(s->cells+at,s->cells+at+1,(s->n-at)*sizeof(cell));
    if (s->cursor > at) --s->cursor;
}

static void literal(zc_session *s, const char *word) {
    cell c = {0};
    strcpy(c.literal,word);
    zc_insert_cell(s,c);
}

static bool insert_text(zc_session *s, const char *word) {
    const char *end=word+strlen(word);
    while (word<end) {
        const char *begin=word;
        uint32_t ch;
        if (!zc_next_scalar(&word,end,&ch)) return false;
        cell c={0};
        memcpy(c.literal,begin,word-begin);
        zc_insert_cell(s,c);
    }
    return true;
}

static zc_english_view english_view(zc_session *s) {
    bool personal = !s->privacy && !s->paused && !s->local_blocked;
    return (zc_english_view){s->opt.dictionary,personal ? s->model : NULL,!s->english};
}

static void insert_ascii(zc_session *s, const char *word, size_t n, size_t assisted, bool explicit_pick) {
    for (size_t i=0; i<n; ++i)
        zc_insert_cell(s,(cell){.literal={word[i]},.tracked=true,.assisted=i<assisted,.explicit_pick=explicit_pick});
}

// 字面音節只有一到四個字元，游標可以在音節內移動。
static size_t syllable_at(const zc_session *s, size_t pos) {
    for (size_t i=pos+1; i && pos-(i-1)<4; --i)
        if (s->cells[i-1].width>pos-(i-1)) return i-1;
    return SIZE_MAX;
}

static size_t before_syllable(const zc_session *s) {
    if (!s->cursor) return SIZE_MAX;
    size_t i=syllable_at(s,s->cursor-1);
    return i!=SIZE_MAX && i+s->cells[i].width==s->cursor ? i : SIZE_MAX;
}

// #85：剛按聲調留下的原樣注音可用下一鍵改韻母或介音。
// 保留按聲調前的組音器，許氏的鍵義和退格歷史都取決於當時的狀態。
static void swap_retype(zc_session *s) {
    zc_composer tmp=s->comp;
    s->comp=s->retype;
    s->retype=tmp;
}

static zc_status retype_literal(zc_session *s, char k) {
    size_t start=before_syllable(s);
    if (start==SIZE_MAX || *zc_pending(&s->comp).text) return ZC_IGNORED;
    zc_base before=s->retype.base;
    zc_step step=zc_press(&s->retype,s->opt.layout,(unsigned char)k);
    if (step.status==ZC_NO_MEMORY) return ZC_NO_MEMORY;
    zc_class cl=zc_class_of(step.symbol);
    uint16_t old=cl==ZC_MEDIAL ? before.medial : cl==ZC_FINAL ? before.final : 0;
    if (!old || old==step.symbol) return ZC_IGNORED;
    // 只在改完後至少一種聲調能單獨成字時收回原音節。
    zc_hypothesis readings[ZC_MAX_READINGS];
    size_t n=zc_expand(ZC_STANDARD,zc_pending(&s->retype),true,0,readings);
    for (size_t i=0; i<n; ++i) {
        matches it=zc_matches(s->d,&readings[i].reading,1);
        zc_entry e;
        if (!zc_next(s->d,&it,&e)) continue;
        while (s->cursor>start) zc_erase_cell(s,s->cursor-1);
        swap_retype(s);
        return ZC_PENDING;
    }
    return ZC_IGNORED;
}

static void raw_syllable(zc_session *s, cell raw) {
    size_t at=s->cursor;
    for (const char *p=raw.reading.text; *p;) {
        size_t len=(unsigned char)*p==0xcb ? 2 : 3;
        cell c={0};
        memcpy(c.literal,p,len);
        zc_insert_cell(s,c);
        p+=len;
    }
    raw.nine.count=0;
    raw.seg=(zc_nine_span){0};
    raw.touch=NULL;
    raw.abbreviated=false;
    raw.width=(uint8_t)(s->cursor-at);
    strcpy(raw.literal,s->cells[at].literal);
    s->cells[at]=raw;
}

static void restore_pending(zc_session *s) {
    if (*zc_pending(&s->comp).text || *s->latin) return;
    size_t start=before_syllable(s);
    if (start==SIZE_MAX || !s->cells[start].unfinished) return;
    zc_syllable y=s->cells[start].reading;
    hsu_history *h=s->cells[start].history;
    while (s->cursor>start) zc_erase_cell(s,s->cursor-1);
    if (h) {
        zc_destroy(&s->comp);
        s->comp=h->comp;
        h->comp=(zc_composer){0};
        return;
    }
    for (const unsigned char *p=(unsigned char *)y.text; *p; p+=3) {
        uint16_t sym=0x3100+(p[2]&63);
        switch (zc_class_of(sym)) {
        case ZC_INITIAL: s->comp.base.initial=sym; break;
        case ZC_MEDIAL: s->comp.base.medial=sym; break;
        case ZC_FINAL: s->comp.base.final=sym; break;
        default: break;
        }
    }
}

static bool number_char(const char *p) {
    return *p && !p[1] && strchr("0123456789.,:/-",*p);
}

static bool latin_cell(const cell *c) {
    char a=*c->literal;
    return (a>='0' && a<='9') || (a>='A' && a<='Z') || (a>='a' && a<='z');
}

// #249：移動游標、選回原鍵或待定按鍵滿 64 鍵時，網址前半段會移到組字區。
// 只接回緊鄰游標的字面字元，最多回看帳號 64 字元、@ 和網域 255 字元。
static bool domain_before(const zc_session *s) {
    enum { LEFT=64+1+255 };
    char token[LEFT+sizeof(s->latin)];
    size_t at=LEFT;
    for (size_t i=s->cursor; i && at; --i) {
        const cell *c=&s->cells[i-1];
        const char *p=c->literal;
        // 只收協定、帳號和網域可能用到的字元，遇到 link(https:// 的左括號就停。
        if (!*p || p[1] || (!latin_cell(c) && !strchr("+-._%:@/",*p))) break;
        token[--at]=*p;
    }
    strcpy(token+LEFT,s->latin);
    return mixed_domain(token+at);
}

static mixed_context mixed_before(zc_session *s) {
    size_t at=s->cursor;
    while (at && !*s->cells[at-1].literal && s->cursor-at<zc_limit(s->d)) --at;
    size_t prev_start=before_syllable(s);
    if (prev_start!=SIZE_MAX && s->cells[prev_start].prefix) {
        // 試讀詞頭時用獨立的暫存，不覆蓋游標右側的讀音。
        s->trial[0]=s->cells[prev_start].reading;
        return (mixed_context){.d=s->d,.layout=s->opt.layout,.english=english_view(s),.left=s->trial,.n=1};
    }
    for (size_t i=at; i<s->cursor; ++i) s->input[i]=s->cells[i].reading;
    s->input[s->cursor]=s->cursor<s->n ? s->cells[s->cursor].reading : (zc_syllable){0};
    const char *prev=s->cursor ? s->cells[s->cursor-1].literal : "";
    bool ascii=*prev && !prev[1] && *prev!=' ';
    bool number=number_char(prev);
    bool malformed=false;
    if (number) {
        // 只有數字之間能有一個分隔符。最後一個分隔符可由下一鍵補齊。
        bool separator=false;
        for (size_t i=s->cursor; i; --i) {
            const char *t=s->cells[i-1].literal;
            if (!number_char(t)) break;
            bool punct=*t<'0' || *t>'9';
            if (separator && punct) { malformed=true; break; }
            separator=punct;
        }
        malformed |= separator;
    }
    return (mixed_context){.d=s->d,.layout=s->opt.layout,.english=english_view(s),.left=s->input+at,.n=s->cursor-at,
        .number_before=number,.digit_before=ascii && *prev>='0' && *prev<='9',
        .ascii_before=ascii,.malformed_number=malformed,
        .domain_before=ascii && *s->latin && s->choice==AUTO && domain_before(s)};
}

static const char *latin_text(zc_session *s) {
    if (*s->accepted) return s->accepted;
    if (s->choice==AUTO && zc_custom_english(s->model->custom,s->latin,false)) return s->latin;
    if (!s->english && *s->latin && mixed_show_phonetic(mixed_before(s),s->latin,s->choice,&s->phonetic))
        return s->phonetic.text;
    return s->latin;
}

// 成對括號、引號裡打字時游標停在右括號前（Q/(4pi eps｜)）。後面只剩右括號或右引號時，
// → 接受建議的規則同游標在組字最後；建議收下後再按 → 才往右移出括號。
static bool at_tail(const zc_session *s) {
    for (size_t i=s->cursor; i<s->n; ++i) {
        const char *c=s->cells[i].literal;
        if (!(*c && !c[1] && strchr(")]}>\"'",*c)) && zc_bracket(c,NULL)>=0) return false;
    }
    return true;
}

// GT103 可能先顯示成「GT版」。後面多出數字或識別字分隔符時，恢復未鎖定的原鍵。
static void restore_token_digits(zc_session *s) {
    if (s->cursor<2 || strlen(s->latin)>1 || s->choice!=AUTO || *s->accepted) return;
    size_t at=s->cursor-1;
    cell c=s->cells[at];
    size_t n=strlen(c.keys);
    if (*c.literal || *c.fixed || n<2 || strspn(c.keys,"0123456789")!=n || !mixed_tone_digit(s->opt.layout,c.keys[n-1])) return;
    const char *prev=s->cells[at-1].literal;
    if (!*prev || prev[1]) return;
    if ((*prev|32)<'a' || (*prev|32)>'z') {
        char token[65]={0};
        size_t start=64;
        while (at && start && latin_cell(&s->cells[at-1])) token[--start]=*s->cells[--at].literal;
        if (!mixed_token(token+start)) return;
    }
    zc_erase_cell(s,s->cursor-1);
    memmove(s->latin+n,s->latin,strlen(s->latin)+1);
    memcpy(s->latin,c.keys,n);
}

static void flush_latin(zc_session *s, bool blur) {
    if (!*s->latin) return;
    zc_close_menu(s);
    if (!s->english && !strcmp(s->latin,"0")) restore_token_digits(s);
    const char *w=latin_text(s);
    size_t n=strlen(w);
    if (w==s->phonetic.text) {
        if (!blur) raw_syllable(s,(cell){.reading=s->phonetic,.unfinished=true});
    } else if ((unsigned char)*w>=128) {
        // 混打選回已帶聲調的注音時，聲調和注音各占一格。
        insert_text(s,w);
    } else {
        if (s->cursor && n>=2 && !strcmp(s->cells[s->cursor-1].keys,"i ") &&
            !*s->cells[s->cursor-1].fixed && zc_english_has(english_view(s),w)) {
            zc_erase_cell(s,s->cursor-1);
            insert_ascii(s,"i ",2,0,false);
        }
        insert_ascii(s,w,n,*s->accepted ? n : s->assisted,s->choice==AS_TYPED);
    }
    clear_latin(s);
}

static bool finish_untoned(zc_session *s);

static bool flush_pending(zc_session *s) {
    if (finish_untoned(s)) return true;
    zc_syllable pending=zc_pending(&s->comp);
    if (!*pending.text) return true;
    cell raw={.reading=pending,.unfinished=true};
    if (s->comp.depth) {
        hsu_history *h=malloc(sizeof(*h));
        if (!h) return false;
        *h=(hsu_history){.comp=s->comp,.next=s->histories};
        raw.history=s->histories=h;
        s->comp=(zc_composer){0};
    }
    raw_syllable(s,raw);
    zc_reset(&s->comp);
    return true;
}

static bool append_seg(zc_session *s, size_t a, size_t b, zc_entry e, bool skip) {
    char *w = copy_word(e);
    if (!w) return false;
    e.surface = w;
    cell c = s->cells[a];
    zc_source source = skip || c.boundary ? ZC_SKIP : c.span == b-a ? c.source : ZC_PASSIVE;
    s->path[s->count++] = (segment){a,b,e,w,source,false,false,c.suggested};
    return true;
}

bool zc_visit_auto(const zc_session *s, zc_auto_visitor visit, void *ctx) {
    for (size_t i=0; i<s->count; ++i) {
        const segment *g=s->path+i;
        // 必須換音的位置可能只佔長詞的一部分，只列完全落在修正範圍內的詞。
        bool whole=true;
        for (size_t j=g->start; j<g->end; ++j) whole &= *s->cells[j].auto_match.text!=0;
        for (size_t j=g->start; j<g->end; ++j) {
            const cell *c=s->cells+j;
            if (*c->auto_match.text && !visit(ctx,j,whole && j==g->start ? g->word : "",
                    c->reading.text,c->auto_match.text,c->auto_selected,c->auto_gain,c->auto_threshold)) return false;
        }
    }
    return true;
}

bool zc_session_compare(const zc_session *s, const zc_reading_row *rows, size_t n,
                        const char *const *words, size_t count, double *output, double *reference) {
    if (!s || !rows || !n || !words || !count || !output || !reference) return false;
    zc_decoder *d=zc_decoder_new(s->model->lex,s->d->lm);
    zc_entry *locks=calloc(n,sizeof(*locks));
    bool ok=false;
    if (!d || !locks || !zc_decoder_set_personal(d,s->model)) goto done;
    d->tuning=s->d->tuning;
    size_t pos=0;
    for (size_t i=0; i<count; ++i) {
        const char *p=words[i];
        if (!p || !*p) goto done;
        const char *end=p+strlen(p);
        size_t start=pos;
        while (p<end) {
            const char *begin=p;
            uint32_t code;
            if (pos==n || pos-start==UINT8_MAX || !zc_next_scalar(&p,end,&code)) goto done;
            locks[pos++]=(zc_entry){.surface=begin,.bytes=(size_t)(p-begin)};
        }
        // 可以用一個長詞覆蓋多個相鄰的鎖，但不得切開參考詞。
        locks[start].length=(uint8_t)(pos-start);
    }
    if (pos!=n) goto done;
    zc_path path;
    zc_decode_status status=zc_decode_lattice(d,rows,n,NULL,d->tuning.beam,0,true,&path);
    if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) goto done;
    *output=path.score;
    d->locks=locks;
    status=zc_decode_lattice(d,rows,n,NULL,d->tuning.beam,0,false,&path);
    if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) goto done;
    *reference=path.score;
    ok=true;
done:
    zc_decoder_free(d);
    free(locks);
    return ok;
}

zc_decode_status zc_session_nbest(zc_session *s, const zc_reading_row *rows, size_t n,
                                  size_t k, zc_path_visitor visit, void *ctx) {
    zc_document_scoring(s,0);
    zc_decode_status status=zc_visit_nbest(s->d,rows,n,NULL,s->d->tuning.beam,0,true,k,visit,ctx);
    s->d->document_weight=0;
    return status;
}

static bool digit_cell(const cell *c) {
    return *c->literal>='0' && *c->literal<='9';
}

// 字面英文詞只參與下一段的統計評分。允許一個半形空白與詞內撇號，排除型號。
const char *zc_english_left(zc_session *s, size_t start) {
    if (!s->opt.english_context || !start) return NULL;
    const cell *cells=s->cells;
    size_t end=start;
    if (!strcmp(cells[end-1].literal," ")) --end;
    size_t at=end;
    while (at) {
        const cell *c=cells+at-1;
        if (digit_cell(c)) return NULL;
        if (!latin_cell(c) && *c->literal!='\'') break;
        --at;
    }
    while (at<end && *cells[at].literal=='\'') ++at;
    while (at<end && *cells[end-1].literal=='\'') --end;
    if (at==end) return NULL;
    char *word=zc_grow(s->english_left,&s->english_left_cap,end-at+1,1);
    if (!word) return NULL;
    s->english_left=word;
    for (size_t i=at; i<end; ++i) word[i-at]=*cells[i].literal;
    word[end-at]=0;
    return word;
}

// 混打中的末尾數字在送出前仍留在 latin。只在「數字＋單字」右側
// 進出這個狀態時重算，避免每次輸入英文都重排前面的中文。
static bool pending_number_tail(const zc_session *s) {
    if (*s->latin<'0' || *s->latin>'9' || s->cursor!=s->n) return false;
    size_t i=s->cursor;
    if (i && !strcmp(s->cells[i-1].literal," ")) --i;
    if (!i || *s->cells[i-1].literal) return false;
    --i;
    if (i && !strcmp(s->cells[i-1].literal," ")) --i;
    return i && digit_cell(&s->cells[i-1]);
}

static bool digit_before(const zc_session *s) {
    return s->digit_left && s->document_enabled && !s->opt.document_context_off &&
           !s->privacy && !s->paused && !s->english;
}

// 阿拉伯數字不進中文詞庫。以位數及數字前的末字查專用詞對，
// 有空格、無空格走同一列。候選重算時 path 也有右側的詞，按格子位置找左字。
static bool after_number(zc_session *s, size_t at, bool single_end) {
    if (at && !strcmp(s->cells[at-1].literal," ")) --at;
    if (!at || !digit_cell(&s->cells[at-1])) return false;
    size_t end=at;
    while (at && digit_cell(&s->cells[at-1])) --at;
    if (at && latin_cell(&s->cells[at-1])) return false;
    zc_decoder *d=s->d;
    d->number_width=d->number_left=d->number_end=ZC_UNSEEN_ID;
    if (at>=2 && (*s->cells[at-1].literal=='.' || *s->cells[at-1].literal==',') &&
        digit_cell(&s->cells[at-2])) return true; // 小數、千分位沿用數詞平均
    char key[8]="<#1>";
    key[2]=(char)('0'+(end-at<4 ? end-at : 4));
    d->number_width=zc_lm_find(d->lm,key,4);
    if (single_end) {
        key[2]=(char)('A'+(key[2]-'1'));
        d->number_end=zc_lm_find(d->lm,key,4);
    }
    if (at && !strcmp(s->cells[at-1].literal," ")) --at;
    for (size_t i=s->count; at && i; --i) {
        const segment *g=s->path+i-1;
        if (g->end>at) continue;
        if (g->end==at && g->e.length) {
            zc_entry last=zc_slice(g->e,g->e.length-1,g->e.length);
            if (last.bytes>=3 && last.bytes<=4) {
                memcpy(key+2,last.surface,last.bytes);
                key[last.bytes+2]='>';
                d->number_left=zc_lm_find(d->lm,key,last.bytes+3);
            }
        }
        break;
    }
    return true;
}

// 重選範圍只碰到手選詞的一部分時，整個詞的字與讀音都要暫時放開。
// 否則範圍外的鎖定讀音仍會改變原音候選的上下文分數。
static bool lock_overlaps(size_t at, size_t span, size_t lo, size_t hi) {
    return span && lo<hi && at<hi && lo<at+span;
}

// cell 保留實際輸入（省調或原音），input 供補全與學習使用解碼後的讀音。
// window 是將重新選字的範圍，這裡必須能回到原音。
bool zc_layout_rows(zc_session *s, size_t a, size_t b, size_t lo, size_t hi,
                        unsigned fuzzy, bool automatic) {
    if (!s->rows) return false;
    bool multi=false;
    size_t skip=0;
    for (size_t i=a; i<b; ++i) {
        cell *c=s->cells+i;
        zc_variants *v=s->variants+i;
        if (lock_overlaps(i,c->span,lo,hi)) skip=i+c->span;
        bool window=lo<=i && i<hi;
        unsigned mask=automatic ? (c->stable ? 0 : fuzzy) : (window ? fuzzy : 0);
        v->required=v->selected=false;
        bool locked=*c->fixed && !window && i>=skip && *c->locked_reading.text &&
                    !(c->near_lock && s->opt.spatial.weight>0);
        if (locked) {
            v->items[0]=(zc_hypothesis){c->locked_reading,0};
            v->exact=v->wide=1;
        } else if (c->nine.count) {
            // 多音鍵的所有拼法都是原音。即使上次已寫回首選，仍要從完整清單展開。
            size_t n=0;
            for (size_t j=0; j<c->nine.count; ++j) {
                zc_hypothesis h[ZC_MAX_READINGS];
                size_t count=zc_expand(ZC_STANDARD,c->nine.items[j],c->untoned,0,h);
                memcpy(v->items+n,h,count*sizeof(*h));
                n+=count;
            }
            v->exact=v->wide=n;
        } else {
            v->exact=zc_expand(s->opt.layout,c->reading,c->untoned,0,v->items);
            v->wide=mask && !automatic ? zc_expand(s->opt.layout,c->reading,c->untoned,mask,v->items) : v->exact;
        }
        s->rows[i]=(zc_reading_row){v->items,automatic ? v->exact : v->wide,c->untoned || c->nine.count,
                                    c->nine.count>c->nine.complete,{0}};
        if (!locked && (s->opt.spatial.weight>0 || c->abbreviated))
            zc_touch_expand(s,i,b>s->n ? b : s->n,hi>lo && !window);
        // 自動模糊音比較兩條路徑，兩者都須保留觸控修正。近音加在修正範圍後。
        if (automatic) {
            v->wide=v->exact=s->rows[i].count;
            if (mask && !locked && !c->nine.count && !c->merge.count && !c->abbreviated) {
                zc_hypothesis h[ZC_MAX_READINGS];
                size_t n=zc_expand(s->opt.layout,c->reading,c->untoned,mask,h);
                for (size_t j=0; j<n; ++j)
                    if (!zc_original(v,h[j].reading)) v->items[v->wide++]=h[j];
            }
        }
        multi |= v->wide>1 || s->rows[i].count>1 || locked || s->rows[i].corrected.end || c->abbreviated;
    }
    return multi;
}

// 試打暫借插入位置，不改變鎖定、拒絕紀錄和游標右方的組字。
// c 為 NULL 時檢查插入前的同一段，近音可成詞也算有路徑。
static zc_decode_status trial_run(zc_session *s, const cell *c, bool prefix) {
    size_t at=s->cursor,a=at,b=at;
    while (a && !*s->cells[a-1].literal) --a;
    while (b<s->n && !*s->cells[b].literal) ++b;
    size_t end=b+(c!=NULL);
    if (a==end) return ZC_DECODE_OK;
    zc_path path;
    if (s->rows) {
        size_t bytes=(s->n-at)*sizeof(cell);
        if (c) {
            memmove(s->cells+at+1,s->cells+at,bytes);
            s->cells[at]=*c;
        }
        zc_layout_rows(s,a,end,a,end,s->opt.fuzzy_select,false);
        if (c) memmove(s->cells+at,s->cells+at+1,bytes);
        return zc_decode_lattice(s->d,s->rows+a,end-a,NULL,s->d->tuning.beam,s->opt.fuzzy_select ? ZC_MAX_NEAR_COST : 0,prefix,&path);
    }
    for (size_t i=a; i<b; ++i) s->input[i+(c && i>=at)]=s->cells[i].reading;
    if (c) s->input[at]=c->reading;
    zc_decode_status status=prefix ? zc_decode_prefix(s->d,s->input+a,end-a,NULL,s->d->tuning.beam,&path)
                                   : zc_decode_exact(s->d,s->input+a,end-a,NULL,s->d->tuning.beam,&path);
    if (c) for (size_t i=at; i<b; ++i) s->input[i]=s->cells[i].reading;
    return status;
}

static bool begin_scoring(zc_session *s, size_t a, size_t b) {
    size_t count=0;
    if (!s->privacy && !s->paused && !s->local_blocked) {
        for (size_t i=a; i<b; ++i) {
            cell c=s->cells[i];
            if (!c.span || c.span>MAX_CORRECTION || c.span>b-i || c.boundary ||
                c.source!=ZC_MANUAL || c.near_lock) continue;
            zc_local_pick pick={.start=i-a,.length=c.span};
            if (c.next_index && entry_at(s->model,c.next_index-1,&pick.next) &&
                pick.next.length>b-i-c.span) pick.next=(zc_entry){0};
            size_t j=0;
            for (; j<c.span; ++j) {
                if (!zc_legal(s->input+i+j) || !*s->cells[i+j].fixed) break;
                strcat(pick.word,s->cells[i+j].fixed);
            }
            if (j!=c.span) continue;
            pick.forgotten=zc_personal_forgotten(s->model,pick.word);
            zc_context_key(pick.key,s->input+a,b-a,i-a,i-a+c.span);
            zc_local_pick *items=zc_grow(s->local,&s->local_cap,count+1,sizeof(*items));
            if (!items) return false;
            s->local=items;
            s->local[count++]=pick;
        }
    }
    s->d->local=s->local;
    s->d->local_count=count;
    s->d->local_input=s->input+a;
    s->d->local_length=b-a;
    zc_document_scoring(s,a);
    // 單獨一個音節後接數字時也看左字次數，不拆多音節詞。
    size_t next=b;
    if (next<s->n && !strcmp(s->cells[next].literal," ")) ++next;
    bool followed_by_digit=next<s->n && digit_cell(&s->cells[next]);
    bool single_end=b-a==1 && !followed_by_digit && !(next==s->n && pending_number_tail(s));
    s->d->after_number=after_number(s,a,single_end);
    s->d->before_number=!s->d->after_number && b-a==1 && followed_by_digit;
    if (!s->d->document_weight && !s->d->after_number && (a || !digit_before(s)) && b-a==1 && s->cells[a].untoned && !zc_seg_active(s)) {
        cell *c=s->cells+a;
        s->d->lone=c->reading;
        s->d->lone_bases=c->nine.items;
        s->d->lone_count=c->nine.count;
        if (c->merge.count || c->abbreviated) {
            // 合併和單打聲母只看詞頻。完整音節的簡拼只對展開的其他音節使用字頻。
            s->d->lone_bases=NULL;
            if (c->abbreviated && zc_legal(&c->reading)) {
                zc_layout_rows(s,a,b,0,0,0,true);
                size_t n=0;
                for (size_t i=0; i<s->rows[a].count; ++i) {
                    zc_syllable y=zc_toned(s->rows[a].items[i].reading,0);
                    if (!strcmp(y.text,c->reading.text) || (n && !strcmp(y.text,s->lone_bases[n-1].text))) continue;
                    s->lone_bases[n++]=y;
                }
                if (n) s->d->lone_bases=s->lone_bases;
                s->d->lone_count=n;
            }
        }
    }
    return true;
}

static void end_scoring(zc_session *s) {
    s->d->locks=NULL;
    s->d->local=NULL;
    s->d->local_count=0;
    s->d->local_input=NULL;
    s->d->lone.text[0]=0;
    s->d->lone_count=0;
    s->d->lone_bases=NULL;
    s->d->after_number=s->d->before_number=false;
    s->d->document_weight=0;
}

static void rank_run(zc_session *s, size_t a, size_t b, bool multi, size_t from, zc_path *path) {
    zc_reading_mask mask={.digit_before=digit_before(s)};
    for (size_t j=0; j<b-a; ++j) {
        mask.known[j]=!s->cells[a+j].untoned;
        mask.nine[j]=s->cells[a+j].nine.count>0;
        mask.abbreviated[j]=s->cells[a+j].abbreviated;
    }
    // 九宮格送給評分器的音節取自統計首選，不一定是鍵組裡先列的讀音。
    for (size_t i=0; i<path->count; ++i) {
        zc_segment g=path->segments[i];
        for (size_t j=g.start; j<g.end && !g.partial; ++j) {
            if (!mask.nine[j]) continue;
            zc_syllable y;
            if (!zc_personal_reading(s->model,g.reading_index,j-g.start,&y)) continue;
            if (!mask.known[j]) y.text[strlen(y.text)/3*3]=0;
            s->input[a+j]=y;
        }
    }
    zc_rerank(&s->ranking,s->opt.rerank,s->d,multi ? s->rows+a : NULL,
              s->input+a,b-a,&mask,from ? "" : s->confirmed.text,
              s->path+from,s->count-from,a,b==s->n,path);
}

static bool readable(zc_session *s, size_t i) {
    if (*s->cells[i].fixed) return true;
    zc_reading_row row=s->rows[i];
    for (size_t j=0; j<row.count; ++j) {
        matches it=zc_matches(s->d,&row.items[j].reading,1);
        zc_entry e;
        if (zc_next(s->d,&it,&e)) return true;
    }
    return false;
}

// 只有近音才有字時，原樣注音切斷前文，其餘連續的原音仍能成詞並做神經選字。
// 保底文字只供顯示和送出，不產生學習紀錄或神經次佳提示。
static bool display_readable(zc_session *s, size_t a, size_t b, size_t *from) {
    zc_layout_rows(s,a,b,0,0,0,true);
    while (a<b) {
        size_t end=a;
        while (end<b && readable(s,end)) ++end;
        if (end>a) {
            if (!begin_scoring(s,a,end)) return false;
            s->d->locks=s->locks+a;
            s->d->local_count=0;
            zc_path part;
            zc_decode_status st=zc_decode_lattice(s->d,s->rows+a,end-a,NULL,s->d->tuning.beam,0,true,&part);
            if (st==ZC_DECODE_OK && s->can_rank && end-a<=ZC_SEQ_MAX)
                rank_run(s,a,end,true,*from,&part);
            end_scoring(s);
            if (st==ZC_DECODE_OK) {
                for (size_t i=0; i<part.count; ++i) {
                    zc_segment g=part.segments[i];
                    if (!append_seg(s,a+g.start,a+g.end,g.entry,true)) return false;
                }
                a=end;
                continue;
            }
            if (st!=ZC_NO_PATH) return false;
        }
        // 鎖定使整段無解時也保留手選文字。
        do {
            zc_entry raw=*s->cells[a].fixed ? s->locks[a] : text(s->input[a].text);
            if (!append_seg(s,a,a+1,raw,true)) return false;
            ++a;
        } while (a<end);
        *from=s->count;
    }
    s->ranking.hint.count=0;
    return true;
}

// 字面文字分隔出來的單音節仍在句中，不適用單字排序（#380）。
static bool lone_toned(const zc_session *s) {
    if (s->opt.kind!=ZC_KIND_ZHUYIN || s->n!=1 || digit_before(s) || *s->confirmed.text) return false;
    const cell *c=s->cells;
    return !*c->literal && !*c->fixed && !c->untoned && !c->abbreviated && !c->nine.count && !zc_seg_active(s);
}

// 單獨一個指定聲調的音節，長詞的開頭可能壓過平常更常打的字。
// 只在最好的完整單字也有明顯字頻優勢時採用它。兩者選同一字時保留前綴，
// 不改變補全、被動學習和前文。字頻取自詞面，破音字用單字的讀音權重估算。
static void prefer_lone_character(zc_session *s, zc_path *path) {
    zc_decoder *d=s->d;
    zc_segment prefix=path->segments[0];
    if (!prefix.partial || d->document_weight) return;
    const row *r=d->rows+1; // 同一次解碼的完整詞，不含尾端前綴
    const state *best=NULL;
    double weight=0;
    for (size_t i=0; i<r->count; ++i) {
        const state *item=r->items+i;
        if (!best || item->score>best->score) best=item;
        if (zc_same(item->seg.entry,prefix.entry)) weight=item->seg.entry.prw;
    }
    // 只複核相差一個對數分以內的結果，保留明顯領先的詞頭和補全提示。
    if (!best || !weight || best->score+1<path->score) return;
    zc_entry word=best->seg.entry;
    if (word.prw<1 || word.rare || word.correction || zc_same(word,prefix.entry)) return;
    double head=zc_lm_char_mass(d->lm,prefix.entry.surface,prefix.entry.bytes)*weight;
    double single=zc_lm_char_mass(d->lm,word.surface,word.bytes);
    // 字頻沒有區分聲調，領先不足三分之一時保留原判。學過或自訂的長詞優先。
    if (!head || 3*single<4*head) return;
    zc_entry full;
    if (!entry_at(s->model,prefix.reading_index,&full) ||
        zc_observed(s->model,zc_bos(),full) || zc_custom_has(s->model->custom,full)) return;
    d->path[0]=best->seg;
    path->score=best->score;
}

static bool decode_run(zc_session *s, size_t a, size_t b, size_t *from) {
    zc_path path;
    if (!begin_scoring(s,a,b)) return false;
    s->d->locks = s->locks+a;
    bool multi=zc_layout_rows(s,a,b,0,0,s->opt.fuzzy_auto,true);
    const zc_nine_span *last=&s->cells[b-1].seg;
    bool prefix=!(b==s->n && last->count && !last->fixed && last->anchor<0);
    bool near=false;
    if (multi) for (size_t i=a; i<b; ++i)
        near |= s->variants[i].wide>s->variants[i].exact;
    zc_decode_status status;
    // 先用沒有本次證據的路徑找手選詞的右鄰；前綴不算已經接受的詞。
    size_t count=s->d->local_count;
    if (count) {
        s->d->local_count=0;
        zc_path base;
        status=multi ? zc_decode_lattice(s->d,s->rows+a,b-a,NULL,s->d->tuning.beam,0,prefix,&base)
                     : zc_decode_prefix(s->d,s->input+a,b-a,NULL,s->d->tuning.beam,&base);
        if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) {
            end_scoring(s);
            return false;
        }
        for (size_t i=0; i<count; ++i) {
            zc_local_pick *pick=s->local+i;
            if (pick->forgotten) continue;
            for (size_t j=0; j<base.count; ++j) {
                zc_segment g=base.segments[j];
                if (g.start!=pick->start+pick->length || g.partial || g.entry.index==SIZE_MAX) continue;
                pick->next=g.entry;
                s->cells[a+pick->start].next_index=g.entry.index+1;
            }
        }
        s->d->local_count=count;
    }
    if (multi) status=zc_decode_lattice(s->d,s->rows+a,b-a,NULL,s->d->tuning.beam,0,prefix,&path);
    else status=zc_decode_prefix(s->d,s->input+a,b-a,NULL,s->d->tuning.beam,&path);
    if (status==ZC_DECODE_OK && !multi && !*s->latin && lone_toned(s))
        prefer_lone_character(s,&path);
    if (status==ZC_DECODE_OK && count) {
        zc_entry left={0};
        for (size_t j=0; j<path.count; ++j) {
            zc_segment g=path.segments[j];
            if (isfinite(zc_local_score(s->d,g.start,left,g.entry,-INFINITY)))
                s->cells[a+g.start].local_match=true;
            left=g.entry;
        }
    }
    // 神經只看原音。近音修正與統計首選比分，未通過門檻的區段保留神經顯示。
    zc_segment original[ZC_SEQ_MAX];
    zc_path stat={0};
    if (status==ZC_DECODE_OK && s->can_rank && b-a<=ZC_SEQ_MAX) {
        if (near) {
            memcpy(original,path.segments,path.count*sizeof(*original));
            stat=(zc_path){original,path.count,path.score};
        }
        rank_run(s,a,b,multi,*from,&path);
    }
    if (near && (status==ZC_DECODE_OK || status==ZC_NO_PATH)) {
        status=zc_auto_path(s->d,s->rows+a,s->variants+a,b-a,s->opt.auto_policy,stat.count ? &stat : NULL,&path);
        for (size_t i=a; i<b; ++i)
            if (s->variants[i].selected || s->variants[i].required) s->ranking.hint.count=0;
    }
    end_scoring(s);
    if (status == ZC_NO_PATH) {
        // 開著候選時其他輸入框可刪掉自訂詞。整段手選仍保留選定的詞面，不能拆成單字學習。
        if (s->picking && s->cells[a].source==ZC_MANUAL && s->cells[a].span==b-a &&
            b-a<=ZC_CUSTOM_LENGTH && !s->cells[a].near_lock) {
            char word[4*ZC_CUSTOM_LENGTH+1]={0};
            for (size_t i=a; i<b; ++i) {
                strcat(word,s->cells[i].fixed);
                if (*s->cells[i].locked_reading.text) s->input[i]=s->cells[i].locked_reading;
            }
            zc_entry e={.surface=word,.bytes=strlen(word),.length=(uint8_t)(b-a),.index=SIZE_MAX};
            return append_seg(s,a,b,e,false);
        }
        if (!s->picking && !a && b==s->n && !s->opt.fuzzy_select) {
            for (size_t i=a; i<b; ++i)
                if (!append_seg(s,i,i+1,text(s->input[i].text),true)) return false;
            return true;
        }
        if (s->opt.fuzzy_select && !s->picking) return display_readable(s,a,b,from);
        // 不讓無解的讀音吃掉其他已組好的文字。
        for (size_t i = a; i < b; ++i) {
            zc_path one;
            s->d->locks = s->locks+i;
            status = zc_decode_exact(s->d,s->input+i,1,NULL,s->d->tuning.beam,&one);
            s->d->locks = NULL;
            if (status == ZC_NO_PATH) {
                zc_entry raw = *s->cells[i].fixed ? s->locks[i] : text(s->input[i].text);
                if (!append_seg(s,i,i+1,raw,true)) return false;
            } else if (status != ZC_DECODE_OK || !append_seg(s,i,i+1,one.segments[0].entry,false)) return false;
        }
        return true;
    }
    if (status != ZC_DECODE_OK) return false;
    for (size_t i = 0; i < path.count; ++i) {
        zc_segment g = path.segments[i];
        bool changed=false, near_lock=false;
        // 尾端顯示的詞可能只有較長詞條的開頭。能獨立成詞時才用該詞的讀音更新九宮格。
        bool resolved=!g.partial && !g.entry.correction;
        if (multi && !resolved && s->opt.nine_segment) {
            s->d->lattice=s->rows+a;
            zc_walk w;
            zc_walk_init(&w,s->d,g.start,g.end);
            matches it;
            double best=0;
            while (zc_walk_next(&w,s->d,s->input+a,&it)) {
                if (w.depth!=g.end-g.start) continue;
                zc_entry e;
                while (zc_next(s->d,&it,&e)) if (!e.correction && zc_same(e,g.entry) && (!resolved || e.prw>best)) {
                    resolved=true;
                    best=e.prw;
                    g.reading_index=e.index;
                }
            }
            s->d->lattice=NULL;
        }
        if (multi) {
            for (size_t j=g.start; j<g.end; ++j) {
                cell *c=s->cells+a+j;
                zc_syllable y;
                if (!zc_personal_reading(s->model,g.reading_index,j-g.start,&y)) return false;
                s->input[a+j]=y;
                const zc_variants *v=s->variants+a+j;
                if (near && (v->selected || v->required)) {
                    c->auto_match=y;
                    c->auto_selected=v->selected;
                    c->auto_gain=v->selected ? v->gain : 0;
                    c->auto_threshold=v->selected ? v->threshold : 0;
                }
                if (*c->fixed && c->near_lock) near_lock=true;
                const zc_hypothesis *corrected=zc_touch_match(s,a+j,y);
                // 成本為零時仍標示候選的來源，提交學習沿用按鍵的讀音。
                c->taken=corrected ? y : (zc_syllable){0};
                if (corrected && !corrected->cost) s->input[a+j]=c->reading;
                else if (corrected || !zc_original(s->variants+a+j,y)) changed=true;
                else if (c->nine.count && (resolved || (!s->opt.nine_segment && !g.partial))) {
                    if (c->untoned) y.text[strlen(y.text)/3*3]=0;
                    c->reading=y;
                } else if (s->opt.layout==ZC_HSU && !near_lock) c->reading=y;
            }
        }
        // 手選的是完整詞，即使同字的長詞前綴分數更高，也應學到選中的詞條。
        if (g.partial && s->cells[a+g.start].span==g.end-g.start) {
            matches it=zc_matches(s->d,s->input+a+g.start,g.end-g.start);
            zc_entry e;
            while (zc_next(s->d,&it,&e)) {
                if (!zc_same(g.entry,e)) continue;
                g.entry=e;
                g.partial=false;
                break;
            }
        }
        s->cells[a+g.start].changed=changed;
        s->auto_changed |= changed;
        if (!append_seg(s,a+g.start,a+g.end,g.entry,g.partial || changed || near_lock)) return false;
        s->path[s->count-1].partial=g.partial;
    }
    return true;
}

// 續打時，先前顯示且能以原音完整成詞的字不再改音。這項保護不建立手選鎖。
static void stable_readings(zc_session *s) {
    for (size_t i=0; i<s->n; ++i) s->cells[i].stable=false;
    if (!s->appended || !s->opt.fuzzy_auto) return;
    for (size_t i=0; i<s->count; ++i) {
        size_t start=s->path[i].start, bytes=0;
        char word[8*4];
        for (size_t j=i; j<s->count; ++j) {
            segment g=s->path[j];
            if (g.end-start>8 || g.e.correction || s->cells[g.start].changed ||
                *s->cells[g.start].literal || g.e.bytes>sizeof(word)-bytes) break;
            memcpy(word+bytes,g.e.surface,g.e.bytes);
            bytes+=g.e.bytes;
            if (g.end-start<2) continue;
            matches it=zc_matches(s->d,s->input+start,g.end-start);
            zc_entry e;
            while (zc_next(s->d,&it,&e)) {
                if (e.correction || e.bytes!=bytes || memcmp(e.surface,word,bytes)) continue;
                for (size_t k=start; k<g.end; ++k) s->cells[k].stable=true;
                break;
            }
        }
    }
}

// 次選用自己的分詞與前文套用代名詞習慣。若只差代名詞性別，不顯示替換提示。
static bool hint_pronouns(zc_session *s) {
    zc_ranking *r=&s->ranking;
    if (!r->hint.count) return true;
    size_t before=0;
    while (before<s->count && s->path[before].end<=r->hint_at) ++before;
    segment *alt=calloc(before+r->hint.count,sizeof(*alt));
    if (!alt) return false;
    // 前段只提供線索，不可讓次選改寫共用的前段文字。
    for (size_t i=0; i<before; ++i) {
        alt[i]=s->path[i];
        if (alt[i].source==ZC_PASSIVE) alt[i].source=ZC_COMPLETION;
    }
    char words[sizeof(r->hint.text)+ZC_SEQ_MAX], *p=words;
    for (size_t i=0; i<r->hint.count; ++i) {
        zc_segment g=r->hint.segments[i];
        zc_entry e=zc_slice(text(r->hint.text),g.start,g.end);
        memcpy(p,e.surface,e.bytes);
        p[e.bytes]=0;
        alt[before+i]=(segment){.start=g.start+r->hint_at,.end=g.end+r->hint_at,.word=p,.e=text(p)};
        p+=e.bytes+1;
    }
    bool ok=show_pronouns(s->model,alt,before+r->hint.count,s->locks);
    r->hint.text[0]=r->replacement[0]=0;
    for (size_t i=0; i<r->hint.count; ++i) strcat(r->hint.text,alt[before+i].word);
    for (size_t i=before; i<s->count; ++i) strcat(r->replacement,s->path[i].word);
    if (!strcmp(r->hint.text,r->replacement)) r->hint.count=0;
    free(alt);
    return ok;
}

static bool rank_allowed(const zc_session *s) {
    return s->opt.rerank && !s->privacy && !s->paused && !s->english &&
           !*zc_pending(&s->comp).text && !s->options && !s->picking;
}

static bool refresh_path(zc_session *s, bool aligned) {
    if (!zc_remerge(s)) return false;
    // 神經重排後保留已顯示的文字，其他欄位的學習從下次編輯才生效。
    if (!s->dirty && (s->opt.rerank ||
        (s->generation == s->model->generation && s->revision == s->model->revision)))
        return true;
    stable_readings(s);
    s->ranking.hint.count=0;
    s->can_rank=s->allow_rerank && rank_allowed(s);
    s->auto_changed=s->appended=false;
    clear_path(s);
    for (size_t i = 0; i < s->n; ++i) {
        cell *x=s->cells+i;
        if (x->boundary) {
            size_t edge=x->boundary>0 ? i+x->span : i-1;
            if (edge>=s->n || !*s->cells[edge].literal) {
                for (size_t j=0; j<x->span; ++j) {
                    x[j].fixed[0]=x[j].locked_reading.text[0]=0;
                    x[j].near_lock=false;
                }
                x->boundary=0;
                x->span=0;
                x->source=ZC_PASSIVE;
            }
        }
        if (x->span) s->can_rank=false;
        x->changed=x->local_match=false;
        x->auto_match.text[0]=0;
        x->next_index=0;
        s->input[i] = s->cells[i].reading;
        if (!aligned) {
            s->locks[i] = text(x->fixed);
            s->locks[i].length=(uint8_t)x->span;
            s->locks[i].exact_span=x->segmentation;
        }
    }
    size_t from=0;
    for (size_t a = 0; a < s->n;) {
        if (*s->cells[a].literal) {
            if (!append_seg(s,a,a+1,text(s->cells[a].literal),true)) return false;
            ++a;
            continue;
        }
        size_t b = a+1;
        while (b < s->n && !*s->cells[b].literal) ++b;
        if (!decode_run(s,a,b,&from)) return false;
        a = b;
    }
    if (from) s->ranking.hint.count=0;
    // 「他」和「她」的字根碼不同，不能互換。
    if (s->opt.kind==ZC_KIND_ZHUYIN &&
        (!show_pronouns(s->model,s->path,s->count,s->locks) || !hint_pronouns(s))) return false;
    if (s->opt.rerank && !s->privacy && !s->paused)
        zc_remember_display(&s->ranking,s->input,s->n,s->path,s->count);
    for (size_t i = 0; i < s->count; ++i) {
        segment *g = s->path+i;
        if (g->source == ZC_SKIP || (g->source==ZC_MANUAL && g->e.index==SIZE_MAX)) continue;
        zc_entry e;
        if (entry_at(s->model,g->e.index,&e) && zc_same(g->e,e)) continue;
        // 顯示依代名詞習慣變更，提交時要學到畫面上的詞。
        matches it = zc_matches(s->d,s->input+g->start,g->end-g->start);
        g->source = ZC_SKIP;
        while (zc_next(s->d,&it,&e))
            if (zc_same(g->e,e)) { g->e.index = e.index; g->source = ZC_PASSIVE; break; }
    }
    s->dirty = false;
    s->generation = s->model->generation;
    s->revision = s->model->revision;
    return true;
}

static bool refresh(zc_session *s) {
    return refresh_path(s,false);
}

static bool composing(const zc_session *s) {
    return s->symbol_prefix || s->n || s->py_n || zc_nine_pending(s->nine) || *s->latin || *zc_pending(&s->comp).text;
}

bool zc_session_composing(const zc_session *s) {
    return composing(s) || s->options;
}

static void measure(const char *w, size_t bytes, size_t *runes, size_t *utf16) {
    for (size_t i = 0; i < bytes; ++i) {
        unsigned char c = (unsigned char)w[i];
        if ((c & 0xc0) == 0x80) continue;
        ++*runes;
        *utf16 += c >= 0xf0 ? 2 : 1;
    }
}

static bool candidate_preview(const zc_session *s) {
    return s->passive_menu && s->opt.kind==ZC_KIND_ZHUYIN;
}

static bool word_menu(const zc_session *s) {
    return s->menu_kind==NORMAL_MENU && s->options && s->menu[0].length &&
           !*s->cells[s->menu[0].at].literal;
}

// 選字排列「多排」選了四排或六排（#474）。只管注音的中文候選，英文補字、表情、符號與組字預覽照每頁個數。
static bool tall_grid(const zc_session *s) {
    unsigned n=s->style_grid ? 5 : s->opt.candidate_columns;
    return s->opt.candidate_rows>2 && n>1 && n<=5 && s->display_columns!=1 &&
           s->opt.kind==ZC_KIND_ZHUYIN && !s->passive_menu &&
           (word_menu(s) || s->menu_kind==MIXED_MENU || s->menu_kind==SYLLABLE_MENU);
}

static unsigned columns(const zc_session *s) {
    unsigned n=s->style_grid ? 5 : s->opt.candidate_columns;
    if (s->menu_kind==PALETTE_MENU) n=s->tab==FACES ? 5 : s->tab==KAOMOJI ? 2 : 1;
    if (n>s->opt.candidate_page_size) n=s->opt.candidate_page_size;
    // 選字鍵分在鍵盤幾排時照排走，每排 4 個（#112、#452）。s->keys 已截成每頁個數，只比前幾個。
    if (n==5 && !candidate_preview(s) && (!strncmp(s->keys,"1234q",5) || !strncmp(s->keys,"qwera",5) ||
                 !strncmp(s->keys,"asdfz",5))) n=4;
    // 四排以上每兩排共用一組選字鍵，每頁 8 個的鍵排成 4＋4 才會剛好填滿。
    if (n==5 && s->opt.candidate_page_size==8 && tall_grid(s)) n=4;
    if (s->display_columns && n>s->display_columns) n=s->display_columns;
    return n>1 ? n : 1;
}

// 一頁幾個候選。
static size_t page_size(const zc_session *s) {
    unsigned cols=tall_grid(s) ? columns(s) : 1;
    return cols>1 ? cols*s->opt.candidate_rows : s->opt.candidate_page_size;
}

// 選字鍵對應的候選 [*at,*at+回傳值)：一般是整頁，四排以上是反白所在的兩排。
static size_t key_span(const zc_session *s, size_t *at) {
    unsigned cols=tall_grid(s) ? columns(s) : 1;
    size_t keys=s->opt.candidate_page_size, group=cols>1 ? 2*cols : keys;
    *at=s->highlight/group*group;
    return keys<group ? keys : group;
}

static bool can_step(const zc_session *s) {
    return s->options && s->menu[0].length && !*s->latin && !*zc_pending(&s->comp).text &&
           (s->menu_kind==NORMAL_MENU || s->menu_kind==SYLLABLE_MENU);
}

// 標示只參考替換範圍外完整的左右鄰詞，不影響候選排名。
static bool related(const zc_decoder *d, uint32_t left, uint32_t word, zc_entry e) {
    const zc_lm *lm=d->lm;
    double uni=zc_prior(d,e,word);
    double base=zc_model_prob(d->personal,uni,zc_lm_bi(lm,zc_lm_find(lm,"<s>",3),word));
    return base>0 && zc_model_prob(d->personal,uni,zc_lm_bi(lm,left,word))>=2*base;
}

static const char *label(const zc_session *s, option o) {
    // 未打聲調的預覽來自試算，最後一格還不在 s->cells 裡。
    if (o.physical || o.note || (!candidate_preview(s) && !word_menu(s))) return NULL;
    if (o.raw) return "reading";
    if (o.corrected) return "corrected";
    if (!s->privacy && !s->paused && zc_personal_usage(s->model,NULL,o.word).word_evidence>=4)
        return "personal";
    const zc_lm *lm=s->d->lm;
    zc_entry e=text(o.word);
    e.length=(uint8_t)o.length;
    uint32_t w=zc_lm_find(lm,o.word,e.bytes);
    double weight=s->opt.document_weight;
    if (!o.at && !s->privacy && !s->paused && *s->confirmed.word && weight>0 && weight<=1) {
        double uni=zc_prior(s->d,e,w);
        double base=zc_model_prob(s->model,uni,zc_lm_bi(lm,zc_lm_find(lm,"<s>",3),w));
        uint32_t id=zc_lm_find(lm,s->confirmed.word,strlen(s->confirmed.word));
        if (base>0 && (1-weight)*base+weight*zc_model_prob(s->model,uni,zc_lm_bi(lm,id,w))>=2*base)
            return "related";
    }
    // 全拼一次可收多個詞，例如 nihaoshijie 的「世界」要看試算出的前文「你好」。
    const zc_session *context=candidate_preview(s) && s->py_n && s->touch_preview ? s->touch_preview : s;
    for (size_t i=0; i<context->count; ++i) {
        segment g=context->path[i];
        if (g.partial || *context->cells[g.start].literal) continue;
        if (g.end==o.at && related(s->d,zc_lm_find(lm,g.word,g.e.bytes),w,e)) return "related";
        if (g.start==o.at+o.length && related(s->d,w,zc_lm_find(lm,g.word,g.e.bytes),g.e)) return "related";
    }
    return zc_lm_uni(lm,w)>=1e-4 ? "common" : NULL;
}

static bool palette(const zc_session *s) {
    return s->menu_kind==PALETTE_MENU || s->menu_kind==SYMBOL_MENU;
}

static bool menu_title(zc_session *s, zc_snapshot *out) {
    if (palette(s)) return zc_palette_title(s,out);
    if (s->menu_kind==ENGLISH_MENU) out->title="按 Tab 補全或修正拼字 · Esc 關閉";
    else out->title=zc_root_title(s);
    if (!word_menu(s)) return true;
    const char prefix[]="修改「";
    const char *suffix="」 · Tab 切換詞長";
    if (s->opt.style.candidate_tab==ZC_CAND_GRID)
        suffix=s->style_grid ? "」" : "」 · Tab 展開多排";
    size_t suffix_bytes=strlen(suffix)+1;
    char *title=realloc(s->title,sizeof(prefix)-1+strlen(s->preedit)+suffix_bytes);
    if (!title) return false;
    s->title=title;
    memcpy(title,prefix,sizeof(prefix)-1);
    size_t used=sizeof(prefix)-1, end=out->start+out->length;
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.end<=out->start || g.start>=end) continue;
        zc_entry piece=g.e;
        if (g.end-g.start>1)
            piece=zc_slice(g.e,out->start>g.start ? out->start-g.start : 0,
                           (g.end<end ? g.end : end)-g.start);
        if (piece.bytes) memcpy(title+used,piece.surface,piece.bytes);
        used+=piece.bytes;
    }
    memcpy(title+used,suffix,suffix_bytes);
    out->title=title;
    return true;
}

// 這個候選就是組字區裡目前的字。
static bool shown(const zc_session *s, option o) {
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.start>o.at || g.end<=o.at) continue;
        zc_entry e=g.end-g.start>1 ? zc_slice(g.e,o.at-g.start,o.at-g.start+1) : g.e;
        return strlen(o.word)==e.bytes && !memcmp(o.word,e.surface,e.bytes);
    }
    return false;
}

static bool render(zc_session *s, zc_snapshot *out) {
    zc_syllable pending = zc_pending(&s->comp);
    zc_nine_snapshot(s,out);
    if (out->nine.pending && !s->opt.nine_segment) pending=out->nine.readings[0];
    char prefixed[sizeof(pending.text)+1], roots[ZC_ROOT_TEXT];
    const char *temp = *s->latin ? latin_text(s) : pending.text;
    if (s->symbol_prefix && !*s->latin && !out->nine.pending) {
        strcpy(prefixed,pending.text);
        strcat(prefixed,"`");
        temp=prefixed;
    }
    if (s->py_n) {
        temp=s->py;
        if (s->opt.kind!=ZC_KIND_ZHUYIN) temp=zc_root_preview(s->opt.table,s->py,roots);
        else if (s->opt.layout==ZC_XIAOHE) {
            if (!zc_sp_preview(s->py,s->py_n,&s->py_preview,&s->py_preview_cap)) return false;
            temp=s->py_preview;
        }
    }
    size_t bytes = strlen(temp)+1;
    for (size_t i = 0; i < s->count; ++i) bytes += s->path[i].e.bytes;
    char *buf = zc_grow(s->preedit,&s->byte_cap,bytes,1);
    if (!buf) return false;
    s->preedit = buf;
    size_t cursor = 0, pos=0, extra=0, ignored=0;
    measure(temp,strlen(temp),&extra,&ignored);
    out->corrected=s->corrected;
    for (size_t i = 0; i < s->count; ++i) {
        segment g = s->path[i];
        cell *c=s->cells+g.start;
        size_t begin=pos;
        measure(g.word,g.e.bytes,&pos,&ignored);
        bool mark=(g.e.correction || c->changed) && (c->span!=g.end-g.start || c->boundary);
        if (extra && g.start<=s->cursor && s->cursor<g.end) {
            size_t cut=begin+s->cursor-g.start;
            if (mark && cut>begin) s->corrected[out->corrected_count++]=(zc_range){begin,cut};
            begin=cut+extra;
            pos+=extra;
        }
        if (mark) s->corrected[out->corrected_count++]=(zc_range){begin,pos};
        if (g.end <= s->cursor) cursor += g.e.bytes;
        else if (g.start < s->cursor) cursor += zc_slice(g.e,0,s->cursor-g.start).bytes;
        memcpy(buf,g.word,g.e.bytes);
        buf += g.e.bytes;
    }
    *buf = 0;
    size_t len = strlen(temp);
    memmove(s->preedit+cursor+len,s->preedit+cursor,bytes-len-cursor);
    memcpy(s->preedit+cursor,temp,len);
    measure(s->preedit,cursor+len,&out->cursor,&out->utf16);
    out->pending = temp==s->phonetic.text ? s->phonetic : pending;
    if (!s->english && *s->latin && temp==s->latin && !s->options) {
        if (*s->suffix) out->suggestion_edit=(zc_hint){out->cursor-len,len,s->replacement};
        if (s->choice==AUTO && strspn(temp,"0123456789,./;-:")==len &&
            (strpbrk(temp,"0123456789") || !strcmp(temp,".") || !strcmp(temp,","))) {
            size_t cut;
            bool raw;
            if (mixed_tone(mixed_before(s),temp,' ',AUTO,&cut,&s->hint,&raw)==MIXED_RESOLVED && !raw)
                out->reading_hint=(zc_hint){out->cursor-len+cut,len-cut,s->hint.text};
        }
    }
    if (s->rewrite_offset && s->suggestion) {
        size_t replaced=0;
        measure(s->suggestion,s->rewrite_offset-(sizeof(" → ")-1),&replaced,&ignored);
        out->suggestion_edit=(zc_hint){out->cursor-replaced,replaced,s->suggestion+s->rewrite_offset};
    }
    s->pending_bytes=len;
    out->english_autocomplete=s->opt.english_autocomplete;
    out->english_pending=s->english && *s->latin && !s->n;
    out->english_can_start=s->opt.english_autocomplete && s->english && !composing(s) &&
                           !s->blocked && !s->privacy && !s->paused;
    out->preedit = s->preedit;
    out->commit = s->commit ? s->commit : "";
    out->composing = zc_session_composing(s);
    out->english = s->english;
    out->full_width=s->full_width;
    out->caps_lock = s->caps;
    out->caps_english = s->caps_english;
    out->paused = s->paused;
    out->output_simplified=s->opt.output_simplified;
    out->revision=s->request_id;
    if (s->commit && *s->commit) out->context_id=s->pending_id;
    if (s->options) {
        option o = s->menu[s->highlight];
        out->start = o.at;
        out->length = o.length;
        out->auto_listed=s->passive_menu && s->opt.kind==ZC_KIND_QUICK;
        out->preview=candidate_preview(s);
        if (out->preview) out->title="Shift＋數字選字 · Esc 收起";
        else if (!out->auto_listed && !menu_title(s,out)) return false;
        out->columns=columns(s)>1 ? columns(s) : 0;
        out->step_keys=!out->preview && !out->auto_listed && can_step(s) && !strpbrk(s->keys,"jk");
        size_t size=page_size(s), keyed, span=key_span(s,&keyed);
        if (size>ZC_PAGE_MAX) return false;
        out->pages=(s->options+size-1)/size;
        out->page=s->highlight/size;
        out->highlight=out->preview || out->auto_listed || zc_table_waiting(s) ? -1 : (int)(s->highlight%size);
        out->first_id=out->page*size;
        // 自動列出的候選標數字，字母仍要打注音或字根。
        const char *keys=s->passive_menu && !s->opt.table ? "1234567890" : s->keys;
        for (size_t j=out->first_id; j<s->options && out->count<size; ++j) {
            if (out->auto_listed && shown(s,s->menu[j])) out->highlight=(int)out->count;
            if (s->menu_kind!=ENGLISH_MENU)
                out->keys[out->count]=s->passive_menu && s->opt.table ? zc_table_label(s,j,out->count) :
                    j>=keyed && j-keyed<span ? keys[j-keyed] : '\1';
            out->notes[out->count]=s->menu[j].physical ? "原始按鍵" :
                s->menu[j].custom ? "我的詞彙" : s->menu[j].note;
            out->labels[out->count]=label(s,s->menu[j]);
            out->ids[out->count]=palette(s) ? s->menu[j].id : j;
            out->items[out->count++] = s->menu[j].display ? s->menu[j].display : s->menu[j].word;
        }
    }
    return true;
}



static bool english_seen(const char *const *items, size_t count, const char *word) {
    for (size_t i=0; i<count; ++i) {
        const char *a=items[i], *b=word;
        while (*a && (*a|32)==(*b|32)) { ++a; ++b; }
        if (!*a && !*b) return true;
    }
    return false;
}

static bool english_menu(zc_session *s) {
    if (s->privacy || s->paused || *s->accepted || s->dismissed || strlen(s->latin)<2) {
        if (s->menu_kind==ENGLISH_MENU) zc_close_menu(s);
        return true;
    }
    if (s->options) return true;
    s->style_grid=false; // 中文候選按 Tab 展開的多排不帶到英文補字
    zc_english_view v=english_view(s);
    // 自訂詞依原拼法列出，保留只差大小寫的不同詞。系統補全和拼字修正再依小寫去重。
    // 直排最多 6 筆；多排、橫排多幾筆不太占畫面，跟著每頁候選數（8、9 或 10）。只列一頁。
    size_t limit=columns(s)>1 ? s->opt.candidate_page_size : 6;
    const char *custom[11], *items[13];
    size_t count=s->local_blocked ? 0 : zc_custom_suggest(s->model->custom,s->latin,custom,limit+1);
    size_t pre=0, cor=0;
    for (size_t i=0; i<count && pre<limit; ++i)
        if (strcmp(custom[i],s->latin)) items[pre++]=custom[i];
    zc_english_candidate prefixes[21], corrections[9];
    size_t np=pre==limit ? 0 : zc_english_prefix(v,s->latin,limit+1+pre,prefixes);
    for (size_t i=0; i<np && pre<limit; ++i) {
        const char *w=prefixes[i].text;
        if (strcmp(w,s->latin) && !english_seen(items,pre,w)) items[pre++]=w;
    }
    size_t nc=zc_custom_english(s->model->custom,s->latin,false) ? 0 :
              zc_english_correct(v,s->latin,9,corrections);
    for (size_t i=0; i<nc && cor<3; ++i) {
        const char *w=corrections[i].text;
        if (!english_seen(items,pre+cor,w)) items[pre+cor++]=w;
    }
    if (pre+cor) s->menu_kind=ENGLISH_MENU;
    for (size_t i=0; i<pre && i<limit-cor; ++i)
        if (!zc_offer(s,text(items[i]),s->cursor,0,true)) return false;
    for (size_t i=0; i<cor; ++i)
        if (!zc_offer(s,text(items[pre+i]),s->cursor,0,true)) return false;
    return true;
}

static void mixed_suggestion(zc_session *s) {
    size_t n=strlen(s->latin);
    if (s->options || *s->accepted || s->choice==PHONETIC || n<2 || latin_text(s)!=s->latin ||
        zc_custom_english(s->model->custom,s->latin,false)) return;
    zc_english_candidate c[5];
    zc_english_view view=english_view(s);
    size_t count=zc_english_prefix(view,s->latin,5,c);
    const char *word=NULL;
    for (size_t i=0; i<count; ++i) {
        size_t len=strlen(c[i].text);
        if (len>=n+2 || (len==n && strcmp(c[i].text,s->latin))) { word=c[i].text; break; }
    }
    if (!word && zc_english_correct(view,s->latin,1,c)) word=c[0].text;
    if (!word) return;
    strcpy(s->replacement,word);
    strcpy(s->suffix,s->latin);
    strcat(s->suffix," → ");
    strcat(s->suffix,word);
}

static bool worthwhile(const zc_session *s, zc_completion c, size_t typed) {
    if (c.confidence<s->d->tuning.min_conf || c.entry.length<=typed) return false;
    if (!s->d->tuning.attention_cost) return true;
    size_t keys=0;
    for (size_t j=typed; j<c.entry.length; ++j) {
        zc_syllable y;
        if (!zc_personal_reading(s->model,c.index,j,&y)) return false;
        // 速成兩碼自動收字，一碼要再按空白。
        keys+=s->opt.kind==ZC_KIND_QUICK ? 2 : strlen(y.text)/3+1;
    }
    return keys>=2 && c.confidence*(keys-1)>s->d->tuning.attention_cost;
}

// 跨分段補全只在合併詞群的先驗超過原切法時顯示。個人學習可改變詞群內的選擇。
static double path_mass(const zc_session *s, size_t from, size_t a, const row *choices, double mass) {
    const zc_lm *lm=s->d->lm;
    for (size_t i=from; i+1<s->count; ++i) {
        segment g=s->path[i];
        uint32_t id=zc_lm_find(lm,g.word,g.e.bytes);
        double uni=zc_prior(s->d,g.e,id), p;
        if (g.start==a && (s->d->after_number || s->d->document_weight)) {
            double evidence;
            zc_context_completion(s->d,g.e,id,uni,&p,&evidence);
        } else {
            const char *prev=g.start==a ? "<s>" : s->path[i-1].word;
            uint32_t left=zc_lm_find(lm,prev,strlen(prev));
            p=zc_model_prob(s->model,uni,zc_lm_bi(lm,left,id));
        }
        mass*=p;
        if (choices) mass*=exp(-zc_penalty(choices,g.start-a,g.end-g.start,g.e));
    }
    return mass;
}

// 補全顯示後其他輸入框可能重載自訂詞庫或變更片語。保留要補的音節，不借用詞庫索引。
static bool remember_completion(zc_session *s, zc_completion c, size_t start) {
    size_t typed=s->n-start;
    if (typed>=c.entry.length) return false;
    size_t n=c.entry.length-typed;
    zc_syllable *tail=zc_grow(s->completion,&s->completion_cap,n,sizeof(*tail));
    if (!tail) return false;
    s->completion=tail;
    for (size_t j=0; j<n; ++j)
        if (!zc_personal_reading(s->model,c.index,typed+j,tail+j)) return false;
    s->completion_start=start;
    s->completion_count=n;
    return true;
}

static bool tail_suggestion(zc_session *s, size_t a) {
    bool rewrite=s->opt.kind==ZC_KIND_ZHUYIN && (s->preview || s->d->tuning.rewrite_prefix);
    if (s->opt.chinese_completion_off && !rewrite) return true;
    size_t last=s->count-1, start=s->path[last].start;
    for (size_t i=start; i<s->n; ++i) if (*s->cells[i].fixed) return true;
    size_t first=last;
    while (first && s->path[first-1].start>=a && s->n-s->path[first-1].start<zc_limit(s->d)) {
        segment prev=s->path[first-1];
        size_t j=prev.start;
        while (j<prev.end && !*s->cells[j].fixed) ++j;
        if (j<prev.end) break;
        --first;
    }
    row *choices=NULL;
    if (first<last && (s->model->fields[CORRECTIONS].used || s->d->local_count)) {
        choices=calloc(s->n-a,sizeof(*choices));
        if (!choices) return false;
        zc_choices(s->d,s->input+a,s->n-a,choices);
    }
    zc_completion best={0}, tail;
    segment g=s->path[last];
    const zc_entry *left=start>a ? &s->path[last-1].e : NULL;
    bool found=zc_complete_at(s->d,s->input+a,s->n-a,start-a,left,&g.e,&tail);
    if (found && worthwhile(s,tail,s->n-start)) best=tail;
    bool explicit_tail=best.confidence>0 && s->n-start>=2 && zc_custom_has(s->model->custom,tail.entry);
    // 詞條最多 255 個音節。原樣顯示的多字元注音不可能與同長的詞面相同。
    char displayed[UINT8_MAX*4];
    for (size_t i=first; i<last; ++i) {
        size_t at=s->path[i].start, bytes=0;
        for (size_t j=i; j<=last; ++j) {
            segment part=s->path[j];
            if (part.e.bytes>sizeof(displayed)-bytes) { bytes=0; break; }
            memcpy(displayed+bytes,part.word,part.e.bytes);
            bytes+=part.e.bytes;
        }
        if (!bytes) continue;
        zc_entry text_shown={.surface=displayed,.bytes=bytes};
        left=at>a ? &s->path[i-1].e : NULL;
        zc_completion c;
        if (!zc_complete_at(s->d,s->input+a,s->n-a,at-a,left,&text_shown,&c)) continue;
        // explicitAppend 從最長範圍開始，不對跨段的自訂詞再折算分詞比例。
        if (zc_custom_has(s->model->custom,c.entry) && worthwhile(s,c,s->n-at)) {
            best=c;
            start=at;
            break;
        }
        if (!found || explicit_tail) continue;
        double current=path_mass(s,i,a,choices,tail.mass);
        if (c.mass<=current) continue;
        c.confidence*=c.mass/(c.mass+current);
        if (c.confidence>best.confidence && worthwhile(s,c,s->n-at)) {
            best=c;
            start=at;
        }
    }
    free(choices);
    if (best.confidence>0) {
        // Tab 要求同音改寫預覽時也不能把已停用的續字存成可接受的建議。
        if (s->opt.chinese_completion_off) return true;
        s->suffix_offset=zc_slice(best.entry,0,s->n-start).bytes;
        s->suggestion=copy_word(best.entry);
        return s->suggestion && remember_completion(s,best,start);
    }
    if (!rewrite) return true;
    // 同音改寫必須由 Tab 要求。只從分詞邊界起算，不能跨手選鎖或字面文字。
    size_t from=first;
    for (size_t i=first; i<=last; ++i) {
        size_t at=s->path[i].start, typed=s->n-at;
        if (typed<2 || typed>=zc_limit(s->d)) continue;
        zc_completion c;
        left=at>a ? &s->path[i-1].e : NULL;
        if (!zc_complete_at(s->d,s->input+a,s->n-a,at-a,left,NULL,&c) ||
            c.confidence<s->d->tuning.min_rewrite_conf || c.confidence<=best.confidence || !worthwhile(s,c,typed)) continue;
        zc_entry prefix=zc_slice(c.entry,0,typed);
        size_t bytes=0;
        for (size_t j=i; j<=last; ++j) {
            segment part=s->path[j];
            if (part.e.bytes>prefix.bytes-bytes || memcmp(prefix.surface+bytes,part.word,part.e.bytes)) break;
            bytes+=part.e.bytes;
        }
        if (bytes==prefix.bytes) continue;
        best=c;
        from=i;
    }
    if (!best.confidence) return true;
    size_t bytes=0;
    for (size_t j=from; j<=last; ++j) bytes+=s->path[j].e.bytes;
    char *msg=malloc(bytes+sizeof(" → ")+best.entry.bytes);
    if (!msg) return false;
    s->suggestion=msg;
    for (size_t j=from; j<=last; ++j) {
        segment part=s->path[j];
        memcpy(msg,part.word,part.e.bytes);
        msg+=part.e.bytes;
    }
    memcpy(msg," → ",sizeof(" → ")-1);
    msg+=sizeof(" → ")-1;
    s->rewrite_offset=msg-s->suggestion;
    memcpy(msg,best.entry.surface,best.entry.bytes);
    msg[best.entry.bytes]=0;
    return remember_completion(s,best,s->path[from].start);
}

static bool suggest_tail(zc_session *s, bool enclosed) {
    size_t a=s->path[s->count-1].start;
    if (*s->cells[a].literal) return true;
    while (a && !*s->cells[a-1].literal) --a;
    if (s->opt.kind==ZC_KIND_ZHUYIN && !enclosed && s->n-a>=4 && !s->privacy && !s->paused && !s->py_n && !zc_nine_pending(s->nine)) {
        if (!zc_repair_hint(s,a)) return false;
        if (s->repair_length) return true;
    }
    if (s->auto_changed) return true;
    if (zc_layout_rows(s,a,s->n,0,0,0,false) &&
        zc_use_rows(s->d,s->rows+a,s->n-a,0)!=ZC_DECODE_OK) return false;
    if (!begin_scoring(s,a,s->n)) { s->d->lattice=NULL; return false; }
    bool ok=tail_suggestion(s,a);
    zc_ranking *r=&s->ranking;
    if (ok && !enclosed && !s->suggestion && r->hint.count) {
        s->suggestion=join(r->replacement," → ",r->hint.text);
        s->neural_suggestion=true;
        s->rewrite_offset=strlen(r->replacement)+strlen(" → ");
        ok=s->suggestion!=NULL;
    }
    end_scoring(s);
    s->d->lattice=NULL;
    return ok;
}

// Tab 用來斷詞或換字的輸入習慣，中文提示改用句尾的 → 接受。混打的英文補字仍用 Tab。
static bool hints_use_right(const zc_session *s) {
    return !zc_by_char(s->opt.kind) && s->opt.style.tab!=ZC_TAB_DEFAULT && !s->english && !*s->latin;
}

static bool suggest(zc_session *s) {
    free(s->suggestion);
    s->suggestion=NULL;
    s->root_hint=s->root_hint_stale=false;
    s->suffix_offset=s->rewrite_offset=s->completion_count=0;
    s->neural_suggestion=false;
    s->repair_length=0;
    s->suffix[0]=0;
    if (s->english) return english_menu(s);
    if (*s->latin) { mixed_suggestion(s); return true; }
    if (s->opt.kind!=ZC_KIND_ZHUYIN) {
        if (s->opt.chinese_completion_off || s->privacy || s->paused || s->symbol_prefix) return true;
        if (zc_by_char(s->opt.kind)) return zc_cangjie_suggest(s);
        if (s->py_n) return true;
    }
    // 剛用 → 回到句尾時，→ 不接受提示。沒有別的鍵可用就先不顯示。
    if (s->arrived && hints_use_right(s)) return true;
    if (zc_seg_active(s) || !s->count || !at_tail(s) || (s->options && !s->passive_menu) || *zc_pending(&s->comp).text) return true;
    if (s->cursor==s->n) {
        if (s->opt.kind==ZC_KIND_QUICK && !zc_root_suggest(s,NULL)) return false;
        return s->suggestion || suggest_tail(s,false);
    }
    // 游標後面只剩右括號、右引號（（我現｜））：補全與同音替換只看游標前的音節，算完再還原。
    // 拼字修正和次佳提示會改寫整段結尾的分詞，這裡不提供。
    size_t n=s->n, count=s->count;
    while (s->count && s->path[s->count-1].start>=s->cursor) --s->count;
    bool ok=true;
    if (s->count && s->path[s->count-1].end==s->cursor) {
        s->n=s->cursor;
        ok=suggest_tail(s,true);
    }
    s->n=n;
    s->count=count;
    return ok;
}

bool zc_lock_word(zc_session *s, size_t at, size_t length, const char *word, zc_source source) {
    zc_entry w = text(word);
    if (!length || at > s->n || length > s->n-at) return false;
    for (size_t i = 0; i < length; ++i) {
        size_t bytes = zc_slice(w,i,i+1).bytes;
        if (!bytes || bytes > 4) return false;
    }
    unlock(s,at,at+length,RELEASE_LOCK);
    for (size_t i = 0; i < length; ++i) {
        zc_entry c = zc_slice(w,i,i+1);
        memcpy(s->cells[at+i].fixed,c.surface,c.bytes);
        s->cells[at+i].fixed[c.bytes] = 0;
    }
    s->cells[at].span = length;
    s->cells[at].source = source;
    return true;
}

static bool accept(zc_session *s) {
    if (!s->suggestion) return true;
    if (zc_by_char(s->opt.kind)) return zc_cangjie_accept(s);
    if (s->passive_menu) zc_close_menu(s);
    if (s->root_hint) {
        // 自訂詞可能沒有任何速成碼。只插入尚未顯示的字，讓使用者可以逐字修改。
        const char *suffix=s->suggestion+s->suffix_offset;
        return zc_reserve(s,s->n+strlen(suffix)) && insert_text(s,suffix);
    }
    if (s->repair_length) {
        if (!s->rows && !reserve_rows(s,s->capacity,ZC_MAX_READINGS)) return false;
        return zc_accept_repair(s);
    }
    if (s->neural_suggestion) {
        zc_ranking *r=&s->ranking;
        for (size_t i=r->hint_at; i<s->n; ++i) if (s->cells[i].span) return true;
        for (size_t i=0; i<r->hint.count; ++i) {
            zc_segment g=r->hint.segments[i];
            size_t at=r->hint_at+g.start;
            zc_entry e=zc_slice(text(r->hint.text),g.start,g.end);
            char word[sizeof(r->hint.text)];
            memcpy(word,e.surface,e.bytes);
            word[e.bytes]=0;
            if (!zc_lock_word(s,at,g.end-g.start,word,ZC_MANUAL)) return false;
            s->cells[at].suggested=true;
        }
        r->hint.count=0;
        return true;
    }
    s->preview=false;
    if (!zc_reserve(s,s->n+s->completion_count)) return false;
    for (size_t j=0; j<s->completion_count; ++j)
        zc_insert_cell(s,(cell){.reading=s->completion[j]});
    // 補的音節插在游標前；游標後面可能還有右括號。
    return zc_lock_word(s,s->completion_start,s->cursor-s->completion_start,
                     s->suggestion+s->rewrite_offset,ZC_COMPLETION);
}

// 省調選字提交前，取原音可到達、讀音權重最高的普通詞條。只有修正讀音的詞
// 不學，包在裡面的手選則用該選項自己的詞庫讀音。
static size_t learned_entry(zc_session *s, segment g) {
    size_t len=g.end-g.start;
    bool untoned=false;
    for (size_t i=g.start; i<g.end; ++i) untoned |= s->cells[i].untoned;
    if (!untoned) {
        if (s->generation==s->model->generation && s->revision==s->model->revision) return g.e.index;
        zc_entry e;
        matches it=zc_matches(s->d,s->input+g.start,len);
        while (zc_next(s->d,&it,&e)) if (zc_same(e,g.e)) return e.index;
        return SIZE_MAX;
    }
    zc_layout_rows(s,g.start,g.end,g.start,g.end,0,false);
    s->d->lattice=s->rows+g.start;
    zc_walk walk;
    zc_walk_init(&walk,s->d,0,len);
    matches range;
    zc_entry best={.index=SIZE_MAX};
    while (zc_walk_next(&walk,s->d,s->input+g.start,&range)) {
        if (range.length!=len) continue;
        zc_entry e;
        while (zc_next(s->d,&range,&e))
            if (!e.correction && e.prw>best.prw && zc_same(e,g.e)) best=e;
    }
    s->d->lattice=NULL;
    return best.index;
}

// 前文確認核對原本的讀音，簡體輸出則一律按詞條讀音決定多音字。
// 兩者遇到省調都要先還原詞庫聲調。近音路徑已在 input 留下實際的讀音。
bool zc_resolve_segment(zc_session *s, segment g, bool for_output, zc_syllable *out) {
    bool untoned=false;
    for (size_t i=g.start; i<g.end; ++i) untoned|=s->cells[i].untoned;
    if ((for_output || untoned) && (s->cells[g.start].changed || s->cells[g.start].near_lock)) {
        memcpy(out,s->input+g.start,(g.end-g.start)*sizeof(*out));
        return true;
    }
    size_t index=untoned ? learned_entry(s,g) : SIZE_MAX;
    for (size_t i=g.start; i<g.end; ++i) {
        zc_syllable *y=out+(i-g.start);
        *y=s->cells[i].reading;
        if (index!=SIZE_MAX && !zc_personal_reading(s->model,index,i-g.start,y)) {
            memset(out,0,(g.end-g.start)*sizeof(*out));
            return false;
        }
        if (index==SIZE_MAX && s->cells[i].untoned) y->text[0]=0;
    }
    return !untoned || index!=SIZE_MAX;
}

static bool learn_path(zc_session *s) {
    zc_observation *path = calloc(s->n,sizeof(*path));
    zc_selection *picks = calloc(s->n,sizeof(*picks)), *rejects = calloc(s->n,sizeof(*rejects));
    zc_entry *manual=NULL;
    bool need_context=s->auto_changed || s->opt.rerank || s->opt.spatial.weight>0;
    // 跨音手選本身不學習，鄰詞的手選更正仍須保留解析後的讀音。
    for (size_t i=0; !need_context && i<s->count; ++i) need_context=s->cells[s->path[i].start].near_lock;
    zc_syllable *context=need_context ? calloc(s->n,sizeof(*context)) : NULL;
    bool ok = path && picks && rejects && (!need_context || context);
    zc_commit ev = {.path=path,.selected=picks,.rejected=rejects,.context=context,.context_len=s->n};
    for (size_t i = 0; ok && i < s->count; ++i) {
        segment g = s->path[i];
        // 重切留下的半個詞不增加計數。若它仍可單獨成詞，保留供手選更正使用的相鄰詞與讀音。
        bool context_only=g.partial && s->cells[g.start].seg.count && s->cells[g.start].untoned;
        size_t index=g.source==ZC_SKIP && !context_only ? SIZE_MAX : learned_entry(s,g);
        if (index==SIZE_MAX && g.source==ZC_MANUAL && g.e.index==SIZE_MAX) {
            if (!manual) manual=calloc(s->n,sizeof(*manual));
            if (!context) ev.context=context=calloc(s->n,sizeof(*context));
            if (!manual || !context) { ok=false; break; }
            manual[ev.count]=g.e;
            memcpy(context+g.start,s->input+g.start,(g.end-g.start)*sizeof(*context));
            path[ev.count++]=(zc_observation){SIZE_MAX,ZC_MANUAL};
        } else if (index==SIZE_MAX) {
            if (context && (s->cells[g.start].changed || s->cells[g.start].near_lock))
                memcpy(context+g.start,s->input+g.start,(g.end-g.start)*sizeof(*context));
            for (size_t j = g.start; j < g.end; ++j) path[ev.count++] = (zc_observation){SIZE_MAX,ZC_SKIP};
        } else {
            zc_source source=g.suggested && g.source==ZC_MANUAL ? ZC_SUGGESTED : g.source;
            path[ev.count++]=(zc_observation){index,source};
            // 零成本的鄰鍵沒有觸發修正標記，學習仍使用原本按下的音。
            if (s->opt.spatial.weight>0)
                for (size_t j=g.start; j<g.end; ++j)
                    if (*s->cells[j].taken.text && !s->cells[j].untoned) context[j]=s->input[j];
            // 神經選到只列在輕聲的助詞時，學習仍用輸入的聲調。
            if (s->opt.rerank && !s->cells[g.end-1].untoned)
                context[g.end-1]=s->input[g.end-1];
        }
        for (size_t j = g.start; j < g.end; ++j) {
            cell c = s->cells[j];
            if (c.rejected_len) rejects[ev.rejected_count++] = (zc_selection){j,c.reject};
            if (g.source==ZC_SKIP || c.near_lock || c.source != ZC_MANUAL || c.span >= g.end-g.start || j+c.span > g.end) continue;
            matches it = zc_matches(s->d,s->input+j,c.span);
            zc_entry e, w = zc_slice(g.e,j-g.start,j+c.span-g.start);
            while (zc_next(s->d,&it,&e))
                if (zc_same(e,w)) { picks[ev.selected_count++] = (zc_selection){j,e.index}; break; }
        }
    }
    if (ok) ok = zc_commit_resolved(s->model,&ev,manual,&s->undo);
    free(manual);
    free(path);
    free(picks);
    free(rejects);
    free(context);
    return ok;
}

static bool trim_punct(const cell *c) {
    return *c->literal && !c->literal[1] && strchr("\"'()[]{}<>,!?;",*c->literal);
}

// 只從送出時仍完整、來源可追蹤的詞學習。網址、檔案路徑不能在分隔符兩側拆開學。
static bool learn_english(zc_session *s) {
    zc_english_commit events[64];
    char words[64][49], keys[64][49];
    size_t count=0, chunks=0, valid=0;
    bool chinese=false;
    for (size_t at=0; at<s->n && count<64;) {
        cell *c=s->cells;
        if (!*c[at].literal) { chinese=true; ++at; continue; }
        if (!strcmp(c[at].literal," ")) { ++at; continue; }
        size_t a=at;
        while (at<s->n && *c[at].literal && strcmp(c[at].literal," ")) ++at;
        size_t b=at;
        while (a<b && trim_punct(c+a)) ++a;
        while (b>a && trim_punct(c+b-1)) --b;
        if (a==b) continue;
        ++chunks;
        if (b-a<3 || b-a>48) continue;
        zc_english_commit ev={.text=words[count],.explicit_pick=true};
        bool tracked=true;
        for (size_t i=a; i<b; ++i) {
            if (!c[i].tracked) { tracked=false; break; }
            words[count][i-a]=c[i].literal[0];
            ev.assisted |= c[i].assisted;
            ev.explicit_pick &= c[i].explicit_pick;
        }
        words[count][b-a]=0;
        if (!tracked || !english(ev.text,keys[count])) continue;
        ++valid;
        size_t j=0;
        while (j<count && strcmp(keys[j],keys[count])) ++j;
        if (j<count) continue;
        ev.suspicious=zc_english_suspicious(s->opt.dictionary,ev.text);
        events[count++]=ev;
    }
    if (!count || (valid==1 && !events[0].explicit_pick && !s->space_commit && !chinese && chunks==1)) return true;
    return zc_personal_english(s->model,events,count);
}

// 混打暫存的字面文字已在畫面上，送出時只把它接進既有分詞。
// 保留兩邊已顯示的神經選字與學習來源。被游標切開的詞兩半都不學。
static bool commit_latin_path(zc_session *s, size_t at, size_t added) {
    size_t i=0;
    while (i<s->count && s->path[i].end<=at) ++i;
    bool split=i<s->count && s->path[i].start<at;
    segment cut=split ? s->path[i] : (segment){0};
    size_t right=i+split, tail=s->count-right, dest=right+added+split;
    // 每段至少占一格，reserve 已保留足夠空間；先移開後段，讓 append_seg 填入中間。
    memmove(s->path+dest,s->path+right,tail*sizeof(segment));
    s->count=i;
    bool ok=!split || append_seg(s,cut.start,at,zc_slice(cut.e,0,at-cut.start),true);
    for (size_t j=at; ok && j<at+added; ++j)
        ok=append_seg(s,j,j+1,text(s->cells[j].literal),true);
    if (split) {
        if (ok) ok=append_seg(s,at+added,cut.end+added,
                              zc_slice(cut.e,at-cut.start,cut.end-cut.start),true);
        free(cut.word);
    }
    if (!ok) {
        for (size_t j=0; j<tail; ++j) free(s->path[dest+j].word);
        return false;
    }
    for (size_t j=0; j<tail; ++j) {
        s->path[dest+j].start+=added;
        s->path[dest+j].end+=added;
    }
    s->count+=tail;
    memmove(s->input+at+added,s->input+at,(s->n-at-added)*sizeof(*s->input));
    for (size_t j=at; j<at+added; ++j) s->input[j]=s->cells[j].reading;
    return true;
}

static bool commit(zc_session *s, bool blur) {
    // 聲調選填這時才完成末音節，Enter 與失焦都要和按聲調鍵一樣評分。
    if (finish_untoned(s)) s->allow_rerank=true;
    if (blur) zc_reset(&s->comp);
    size_t before=s->n, at=s->cursor;
    bool keep=s->opt.rerank && *s->latin && s->count && !s->dirty;
    bool literal=at && *s->cells[at-1].literal;
    flush_latin(s,blur);
    // i 加空白及識別字尾的數字有時會改判前一格，這時仍要重新斷詞。
    if (keep && s->n>before && (!at || literal || !*s->cells[at-1].literal)) {
        if (!commit_latin_path(s,at,s->n-before)) return false;
    } else if (!refresh(s)) return false;
    if (!render(s,&(zc_snapshot){0})) return false;
    zc_document next={0};
    zc_document_tail(s,&next);
    zc_undo_free(s->undo);
    s->undo = NULL;
    bool learn=!s->privacy && !s->paused && !s->learning_cleared && !s->opt.no_learning;
    if (learn && s->opt.kind!=ZC_KIND_ZHUYIN) {
        if (!blur && !zc_root_learn(s)) return false;
    } else if (learn) {
        bool chinese=false;
        for (size_t i=0; i<s->count; ++i) chinese |= s->path[i].source!=ZC_SKIP;
        for (size_t i=0; i<s->n; ++i) chinese |= s->cells[i].rejected_len!=0;
        if (chinese && !learn_path(s)) return false;
        if (s->opt.mixed_input && !s->local_blocked && !zc_learn_keys(s)) return false;
        if ((s->opt.english_autocomplete || s->opt.mixed_input) && !s->local_blocked && !learn_english(s)) return false;
    }
    if (!zc_output(s,!s->privacy && !s->paused && !s->english,&next)) return false;
    reset(s);
    zc_offer_document(s,next);
    return true;
}

static bool commit_prediction(zc_session *s, size_t index) {
    const char *word=s->predictions[index];
    char *sent=s->opt.output_simplified ? zc_tw2s(word,NULL,0) : copy_word(text(word));
    if (!sent) return false;
    zc_undo_free(s->undo);
    s->undo=NULL;
    if (!s->privacy && !s->paused && !s->opt.no_learning &&
        !zc_personal_follow_undo(s->model,s->predicted_left,word,&s->undo)) {
        free(sent);
        return false;
    }
    zc_document next={0};
    size_t n=0,ignored=0;
    measure(word,strlen(word),&n,&ignored);
    if (!s->privacy && !s->paused && n<=ZC_CONTEXT_WORD) strcpy(next.word,word);
    zc_document_text(s,word,&next);
    s->commit=sent;
    reset(s);
    zc_offer_document(s,next);
    return true;
}

bool zc_offer(zc_session *s, zc_entry e, size_t at, size_t len, bool raw) {
    option *menu = zc_grow(s->menu,&s->menu_cap,s->options+1,sizeof(*menu));
    if (!menu) return false;
    s->menu = menu;
    char *w = copy_word(e);
    if (!w) return false;
    menu[s->options++] = (option){.word=w,.at=at,.length=len,.raw=raw};
    return true;
}

static bool offer_reading(zc_session *s, zc_entry e, size_t at, size_t len, bool near) {
    if (!zc_offer(s,e,at,len,false)) return false;
    if (!near && len<=ZC_CUSTOM_LENGTH && zc_custom_has(s->model->custom,e)) {
        char key[ZC_CUSTOM_LENGTH*sizeof(zc_syllable)];
        s->menu[s->options-1].custom=reading_key(s->model,e.index,key) &&
            zc_custom_has_reading(s->model->custom,e,key);
    }
    if (!s->rows) return true;
    // 候選開著時其他輸入框也能更新片語，不能保留借用的索引。
    option *o=s->menu+s->options-1;
    o->reading_count=len=e.length;
    o->readings=malloc(len*sizeof(*o->readings));
    if (!o->readings) return false;
    for (size_t j=0; j<len; ++j)
        if (!zc_personal_reading(s->model,e.index,j,o->readings+j)) return false;
    if (!near && len==o->length && s->opt.spatial.weight>0)
        for (size_t j=0; j<len; ++j) o->corrected |= zc_touch_match(s,at+j,o->readings[j])!=NULL;
    if (near) {
        o->note=malloc(sizeof("近音")+len*sizeof(*o->readings));
        if (!o->note) return false;
        strcpy(o->note,"近音");
        for (size_t j=0; j<len; ++j) {
            strcat(o->note," ");
            char keys[12];
            strcat(o->note,s->opt.layout>=ZC_PINYIN ?
                   zc_py_display(o->readings[j],false,keys) : o->readings[j].text);
        }
    }
    return true;
}

// 只放開與重選範圍重疊的鎖。候選的左右文仍須符合其餘手選。
static void candidate_locks(zc_session *s, size_t a, size_t b, size_t at, size_t len) {
    size_t skip=0;
    for (size_t i=a; i<b; ++i) {
        size_t span=s->cells[i].span;
        if (lock_overlaps(i,span,at,at+len)) skip=i+span;
        s->locks[i]=i<skip ? (zc_entry){0} : text(s->cells[i].fixed);
        if (i>=skip) {
            s->locks[i].length=(uint8_t)span;
            s->locks[i].exact_span=s->cells[i].segmentation;
        }
    }
    s->d->locks=s->locks+a;
}

static bool append_near(zc_session *s, size_t a, size_t b, size_t at, size_t len, size_t first,
                        bool symbol_edit) {
    zc_candidates list;
    if (!begin_scoring(s,a,b)) return false;
    candidate_locks(s,a,b,at,len);
    s->d->candidate_mode=symbol_edit ? ZC_SYMBOL_EDIT : ZC_NEAR;
    zc_decode_status status=zc_candidates_lattice(s->d,s->rows+a,b-a,NULL,s->d->tuning.beam,
                                                  symbol_edit ? 1 : ZC_MAX_NEAR_COST,
                                                  at-a,at-a+len,&list);
    s->d->candidate_mode=ZC_EXACT;
    end_scoring(s);
    if (status!=ZC_DECODE_OK) return false;
    size_t split=s->options;
    for (size_t i=0; i<list.count; ++i) {
        zc_entry e=list.items[i].entry;
        size_t j=first;
        while (j<split && !zc_same(text(s->menu[j].word),e)) ++j;
        if (j==split && !offer_reading(s,e,at,len,true)) return false;
    }
    return true;
}

// 從實際輸入展開，整詞只允許一個符號不同，視窗外仍用原來的鎖定和讀音。
static bool symbol_candidates(zc_session *s, size_t a, size_t b, size_t at, size_t len, size_t first) {
    if (len<4 || len>8) return true;
    for (size_t i=at; i<at+len; ++i) if (!zc_legal(&s->cells[i].reading)) return true;
    if (!s->rows && !reserve_rows(s,s->capacity,ZC_MAX_READINGS)) return false;
    zc_layout_rows(s,a,b,at,at+len,0,false);
    zc_reading_row saved[8];
    zc_hypothesis edits[8][ZC_SYMBOL_READINGS];
    memcpy(saved,s->rows+at,len*sizeof(*saved));
    for (size_t j=0; j<len; ++j) {
        size_t n=zc_symbol_readings(s->cells[at+j].reading,edits[j]);
        s->rows[at+j]=(zc_reading_row){.items=edits[j],.count=n};
    }
    bool ok=append_near(s,a,b,at,len,first,true);
    memcpy(s->rows+at,saved,len*sizeof(*saved));
    return ok;
}

static bool near_candidates(zc_session *s, size_t a, size_t b, size_t at, size_t len, size_t first) {
    size_t split=s->options;
    if (s->opt.fuzzy_select) {
        zc_layout_rows(s,a,b,at,at+len,s->opt.fuzzy_select,false);
        bool widened=false;
        for (size_t i=at; i<at+len; ++i) widened |= s->variants[i].wide>s->variants[i].exact;
        if (widened && !append_near(s,a,b,at,len,first,false)) return false;
    }
    if (!symbol_candidates(s,a,b,at,len,first)) return false;
    // 第一頁最多為近音預留三格，原音不足一頁時依序填滿。
    size_t n=s->options-split, head=10-(n<3 ? n : 3);
    if (n && split-first>head) {
        option lead[3];
        size_t take=10-head;
        memcpy(lead,s->menu+split,take*sizeof(option));
        memmove(s->menu+first+head+take,s->menu+first+head,(split-first-head)*sizeof(option));
        memcpy(s->menu+first+head,lead,take*sizeof(option));
    }
    return true;
}

// 單一音節的組字條也會顯示長詞開頭。先找原音或近音清單裡已有的字，
// 連同讀音與附註一起移到第一個，讓 ↓ 再 Enter 保留畫面上的字。
static bool shown_first(zc_session *s, size_t at, size_t first) {
    const cell *c=s->cells+at;
    if (*c->literal || (c->abbreviated && !zc_legal(&c->reading))) return true;
    zc_entry shown={0};
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.start==at && g.end==at+1) { shown=g.e; break; }
    }
    if (!shown.bytes || zc_slice(shown,0,1).bytes!=shown.bytes) return true;
    size_t i=first;
    while (i<s->options && !zc_same(shown,text(s->menu[i].word))) ++i;
    if (i==s->options) {
        // 舊詞庫的「突然」有 ㄊㄨ，單字「突」只有 ㄊㄨˊ（#381）。
        // 只補同音節其他聲調的普通單字，採讀音權重最高者。
        zc_hypothesis tones[ZC_MAX_READINGS];
        size_t n=zc_expand(ZC_STANDARD,c->reading,true,0,tones);
        zc_entry best={0};
        for (size_t j=0; j<n; ++j) {
            if (!strcmp(tones[j].reading.text,c->reading.text)) continue;
            matches it=zc_matches(s->d,&tones[j].reading,1);
            zc_entry e;
            while (zc_next(s->d,&it,&e))
                if (!e.correction && e.prw>best.prw && zc_same(shown,e)) best=e;
        }
        if (!best.bytes) return true;
        // 標準排列原本可能只走精確讀音。跨音手選要保留詞庫讀音供鎖定與提交。
        if (!s->rows && !reserve_rows(s,s->capacity,ZC_MAX_READINGS)) return false;
        if (!offer_reading(s,best,at,1,true)) return false;
    }
    if (i>first) {
        option o=s->menu[i];
        memmove(s->menu+first+1,s->menu+first,(i-first)*sizeof(o));
        s->menu[first]=o;
    }
    return true;
}

static bool candidates(zc_session *s, size_t at, size_t len) {
    if (s->opt.kind!=ZC_KIND_ZHUYIN) return zc_root_candidates(s,at,len);
    size_t a = at, b = at+len, first = s->options;
    while (a && !*s->cells[a-1].literal) --a;
    while (b < s->n && !*s->cells[b].literal) ++b;
    zc_candidates list;
    if (!begin_scoring(s,a,b)) return false;
    candidate_locks(s,a,b,at,len);
    zc_layout_rows(s,a,b,at,at+len,0,false);
    bool graph=zc_seg_touches(s,at,len);
    zc_decode_status status=graph ? zc_seg_candidates(s,a,b,at,len,&list) : s->rows ?
        zc_candidates_lattice(s->d,s->rows+a,b-a,NULL,s->d->tuning.beam,0,at-a,at-a+len,&list) :
        zc_candidates_in_context(s->d,s->input+a,b-a,NULL,s->d->tuning.beam,at-a,at-a+len,&list);
    end_scoring(s);
    if (status!=ZC_DECODE_OK) return false;
    // 標示用候選的實際讀音，置頂則用使用者打的讀音，省調與跨音不算。
    char key[ZC_CUSTOM_LENGTH*sizeof(zc_syllable)]={0};
    if (len<=ZC_CUSTOM_LENGTH && zc_custom_longest(s->model->custom)) {
        for (size_t j=0; j<len; ++j) {
            if (s->cells[at+j].untoned) { *key=0; break; }
            if (j) strcat(key," ");
            strcat(key,s->cells[at+j].reading.text);
        }
    }
    const blob *picked=len==1 ? get(s->model,PICKED,s->cells[at].reading.text) : NULL;
    zc_pin_candidates(s->d,list.count,picked,key);
    for (size_t i = 0; i < list.count; ++i) {
        zc_entry e = list.items[i].entry;
        if (graph && s->split && e.length!=1) continue;
        if (!offer_reading(s,e,at,len,false)) return false;
    }
    for (size_t i=first; i+1<s->options; ++i) {
        const char *w=s->menu[i].word;
        if ((!strstr(w,"他") && !strstr(w,"她") && !strstr(w,"你") && !strstr(w,"妳")) ||
            zc_pinned(s->d,picked,key,text(w))) continue;
        char preferred[UINT8_MAX*4+1];
        if (strlen(w)>=sizeof(preferred)) continue;
        strcpy(preferred,w);
        if (!probe_pronoun(s->model,s->path,s->count,at,len,preferred)) return false;
        if (!strcmp(w,preferred)) continue;
        for (size_t j=i+1; j<s->options; ++j) {
            if (strcmp(s->menu[j].word,preferred)) continue;
            option o=s->menu[i];
            s->menu[i]=s->menu[j];
            s->menu[j]=o;
            break;
        }
    }
    if (!graph && !near_candidates(s,a,b,at,len,first)) return false;
    if (b-a==1 && !zc_seg_active(s) && !shown_first(s,at,first)) return false;
    size_t count=s->options-first;
    if (s->opt.mixed_input) {
        size_t bytes=0;
        bool second=false;
        for (size_t i=at; i<at+len; ++i) {
            const char *keys=s->cells[i].keys;
            if (!*keys) { bytes=0; break; }
            bytes+=strlen(keys);
            if (mixed_keys_second(s->opt.layout,keys,len==1) ||
                (len==1 && at && *keys>='0' && *keys<='9' && digit_cell(&s->cells[at-1]))) second=true;
        }
        if (bytes) {
            char *word=malloc(bytes+1);
            if (!word) return false;
            size_t off=0;
            for (size_t i=at; i<at+len; ++i) {
                const char *keys=s->cells[i].keys;
                strcpy(word+off,keys);
                off+=strlen(keys);
            }
            bool ok=zc_offer(s,text(word),at,len,true);
            free(word);
            if (!ok) return false;
            option *last=s->menu+s->options-1;
            last->physical=true;
            if (second && count>1) {
                option saved=*last;
                memmove(s->menu+first+2,s->menu+first+1,(count-1)*sizeof(option));
                s->menu[first+1]=saved;
            }
        }
    }
    if (len!=1) return true;
    char keys[12];
    cell *c=s->cells+at;
    const char *raw=s->opt.layout>=ZC_PINYIN ? zc_py_display(c->reading,c->untoned,keys) : c->reading.text;
    return zc_offer(s,text(raw),at,1,true);
}

static bool offer_mixed(zc_session *s, const char *w) {
    if (!*w) return true;
    for (size_t i=0; i<s->options; ++i) if (!strcmp(w,s->menu[i].word)) return true;
    return zc_offer(s,text(w),s->cursor,0,true);
}

static bool offer_mixed_reading(zc_session *s, const zc_syllable *reading, size_t at, size_t limit) {
    zc_candidates list;
    if (zc_candidates_in_context(s->d,reading,1,NULL,s->d->tuning.beam,0,1,&list)!=ZC_DECODE_OK) return false;
    zc_pin_candidates(s->d,list.count,get(s->model,PICKED,reading->text),reading->text);
    char word[sizeof(s->latin)+4];
    memcpy(word,s->latin,at);
    for (size_t i=0; i<list.count && i<limit; ++i) {
        zc_entry e=list.items[i].entry;
        if (e.bytes>4) continue;
        memcpy(word+at,e.surface,e.bytes);
        word[at+e.bytes]=0;
        if (!offer_mixed(s,word)) return false;
    }
    return true;
}

static bool mixed_menu(zc_session *s) {
    s->menu_kind=MIXED_MENU;
    if (!offer_mixed(s,s->latin)) return false;
    s->tone_count=0;
    s->retyped_count=0;
    if (!*s->accepted) {
        mixed_context context=mixed_before(s);
        if (mixed_tone_candidate(context,s->latin,&s->tone_at,&s->tone_candidate)) {
            if (!offer_mixed_reading(s,&s->tone_candidate,s->tone_at,5)) return false;
            s->tone_count=s->options-1;
        }
        // 保留原文與既有斷詞候選的位置。改錯的同音字另列四個，預設一頁可見。
        if (s->choice==AUTO && mixed_retyped_reading(context,s->latin,RETYPE_MANUAL,&s->retyped)) {
            size_t before=s->options;
            if (!offer_mixed_reading(s,&s->retyped,0,4)) return false;
            s->retyped_count=s->options-before;
        }
    }
    zc_syllable y=mixed_spelling(s->opt.layout,s->latin,0);
    if (!offer_mixed(s,y.text)) return false;
    size_t n=strlen(s->latin);
    if (n>=2 && n<=4 && mixed_tone_digit(s->opt.layout,s->latin[n-1])) {
        char base[4];
        memcpy(base,s->latin,n-1);
        base[n-1]=0;
        y=mixed_spelling(s->opt.layout,base,s->latin[n-1]);
        if (!offer_mixed(s,y.text)) return false;
    }
    zc_english_candidate items[5];
    zc_english_view v=english_view(s);
    size_t count=zc_english_prefix(v,s->latin,5,items);
    for (size_t i=0; i<count; ++i) if (!offer_mixed(s,items[i].text)) return false;
    count=zc_english_correct(v,s->latin,3,items);
    for (size_t i=0; i<count; ++i) if (!offer_mixed(s,items[i].text)) return false;
    return true;
}

static bool syllable_menu(zc_session *s, size_t start) {
    cell c=s->cells[start];
    s->menu_kind=SYLLABLE_MENU;
    if (!zc_offer(s,text(c.reading.text),start,c.width,true)) return false;
    if (*c.keys) {
        if (!zc_offer(s,text(c.keys),start,c.width,true)) return false;
        s->menu[s->options-1].physical=true;
    }
    static const char *tones[]={"","ˊ","ˇ","ˋ","˙"};
    size_t base=strlen(c.reading.text)/3*3;
    for (size_t i=0; i<5; ++i) {
        zc_syllable y=c.reading;
        strcpy(y.text+base,tones[i]);
        if (strcmp(y.text,c.reading.text) && !zc_offer(s,text(y.text),start,c.width,true)) return false;
    }
    zc_candidates list;
    const char *left=NULL;
    char preceding[5]={0};
    if (start && !*s->cells[start-1].literal) {
        for (size_t i=0; i<s->count; ++i) {
            segment g=s->path[i];
            if (g.end!=start) continue;
            zc_entry w=zc_slice(g.e,start-1-g.start,start-g.start);
            if (w.bytes && w.bytes<=4) { memcpy(preceding,w.surface,w.bytes); left=preceding; }
        }
    }
    if (zc_candidates_in_context(s->d,&c.reading,1,left,s->d->tuning.beam,0,1,&list)!=ZC_DECODE_OK) return false;
    for (size_t i=0; i<list.count; ++i)
        if (!zc_offer(s,list.items[i].entry,start,c.width,false)) return false;
    return true;
}

// 換詞長時維持原本的錨點；多字詞清單末尾接游標旁的單字。
static bool anchored(zc_session *s, size_t anchor, size_t len, bool before) {
    zc_close_menu(s);
    s->before=before;
    size_t at=before ? anchor-len : anchor;
    for (size_t j=at; j<at+len; ++j) if (*s->cells[j].literal) return true;
    if (!candidates(s,at,len)) return false;
    if (len==1 || !s->options) return true;
    s->split=s->options;
    return candidates(s,before ? anchor-1 : anchor,1);
}

static size_t unit_start(const zc_session *s, size_t pos) {
    return zc_literal_start(s->cells,s->n,pos);
}

static size_t unit_end(const zc_session *s, size_t pos) {
    return zc_literal_end(s->cells,s->n,pos);
}

static bool symbol_menu(zc_session *s, size_t pos, bool full) {
    size_t at=unit_start(s,pos), len=unit_end(s,at)-at;
    if (full && len>2) return true;
    char *current=malloc(len*sizeof s->cells[0].literal+1);
    if (!current) return false;
    size_t bytes=0;
    for (size_t i=at; i<at+len; ++i) {
        const char *w=s->cells[i].literal;
        memcpy(current+bytes,w,strlen(w));
        bytes+=strlen(w);
    }
    current[bytes]=0;
    bool ok=full ? zc_open_symbol_at(s,current,at,len) : zc_offer(s,text(current),at,len,true);
    free(current);
    if (!ok || full) return ok;
    current=s->menu[0].word;
    if (len==1) {
        zc_syllable alt=zc_lone_key(s,at);
        const char *original=s->cells[at].literal_key;
        const char *key=*original ? original : alt.text;
        if (*key && !zc_offer(s,text(key),at,1,true)) return false;
        char extra[]={s->cells[at].extra_key,0};
        if (*extra && !zc_offer(s,text(extra),at,1,true)) return false;
    }
    if ((s->opt.style.punctuation==ZC_PUNCT_STANDARD || s->opt.style.punctuation==ZC_PUNCT_CHEWING) &&
        (!strcmp(current,"＼") || !strcmp(current,"／")))
        return zc_offer(s,text(!strcmp(current,"＼") ? "／" : "＼"),at,len,true);
    const char *const *group=zc_symbol_group(current);
    if (!group) return true;
    for (; *group; ++group)
        if (strcmp(*group,current) && !zc_offer(s,text(*group),at,len,true)) return false;
    return true;
}

static void follow_bracket(zc_session *s, size_t at, const char *word) {
    const char *old_pair=NULL, *new_pair=NULL;
    int family=zc_bracket(s->cells[at].literal,&old_pair);
    int replacement=zc_bracket(word,&new_pair);
    // 用原本的族別找配對，但允許同側跨族替換，例如「」換成（）。
    if (!family || !replacement || (family>0)!=(replacement>0) || !strcmp(s->cells[at].literal,word)) return;
    size_t depth=0;
    while (family>0 ? at+1<s->n : at>0) {
        at=family>0 ? at+1 : at-1;
        char *other=s->cells[at].literal;
        int side=zc_bracket(other,NULL);
        if (side==family) ++depth;
        if (side!=-family) continue;
        if (depth) { --depth; continue; }
        if (!strcmp(other,old_pair)) {
            strcpy(other,new_pair);
            // 混打配對時記下的半形鍵只對原括號有效。
            s->cells[at].literal_key[0]=0;
            s->cells[at].extra_key=0;
        }
        break;
    }
}

static bool open_words(zc_session *s, size_t length, size_t pos, bool before) {
    size_t anchor=pos+before;
    if (length) {
        if (length>(before ? anchor : s->n-anchor) || length>zc_limit(s->d)) return true;
        return anchored(s,anchor,length,before);
    }
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.start<=pos && pos<g.end) {
            if (!anchored(s,anchor,before ? anchor-g.start : g.end-anchor,before)) return false;
            if (s->options) return true;
            break;
        }
    }
    size_t limit=before ? anchor : s->n-anchor;
    if (limit>zc_limit(s->d)) limit=zc_limit(s->d);
    for (size_t len=limit; len; --len) {
        if (!anchored(s,anchor,len,before)) return false;
        for (size_t i=0; i<(s->split ? s->split : s->options); ++i)
            if (!s->menu[i].note) return true;
    }
    return true;
}

static bool open_menu(zc_session *s, size_t length) {
    s->style_grid=false;
    zc_close_menu(s);
    zc_syllable pending = zc_pending(&s->comp);
    if (*s->latin && !s->english) {
        if (!s->latin[1] && !*s->accepted && strchr("=+@#$%*|",*s->latin) &&
            !zc_phonetic_key(s->opt.layout,*s->latin)) {
            flush_latin(s,false);
            return symbol_menu(s,s->cursor-1,false);
        }
        return mixed_menu(s);
    }
    if (*pending.text) return zc_offer(s,text(pending.text),s->cursor,0,true);
    if (!s->n) return true;
    bool before = s->opt.candidate_before_cursor || s->cursor==s->n;
    size_t pos = before && s->cursor ? s->cursor-1 : s->cursor;
    size_t start=syllable_at(s,pos);
    if (start!=SIZE_MAX && !s->cells[start].unfinished) return syllable_menu(s,start);
    if (*s->cells[pos].literal) return symbol_menu(s,pos,false);
    return open_words(s,length,pos,before);
}

// Tab 依詞長由短到長。方向鍵從尾端接到較短的詞，反向則停在較長詞的最後一項。
static bool next_length(zc_session *s, bool longer, bool arrow) {
    if (!word_menu(s)) return true;
    bool before=s->before, mixed=s->split!=0;
    size_t len=s->menu[0].length, anchor=s->menu[0].at+(before ? len : 0);
    size_t limit=before ? anchor : s->n-anchor;
    if (limit>zc_limit(s->d)) limit=zc_limit(s->d);
    for (size_t i=0; i<limit; ++i) {
        if (longer) len=len>=limit ? 1 : len+1;
        else len=len<=1 ? limit : len-1;
        if (arrow && mixed && len==1) continue;
        if (!anchored(s,anchor,len,before)) return false;
        if (s->options) {
            if (arrow && longer) s->highlight=(s->split ? s->split : s->options)-1;
            break;
        }
    }
    return true;
}

static bool step_word(zc_session *s, bool forward) {
    if (!can_step(s)) return true;
    size_t at=s->menu[0].at;
    if (forward) at+=s->menu[0].length;
    if (forward ? at>=s->n : !at) return true;
    if (forward==s->opt.candidate_before_cursor) {
        size_t pos=forward ? at : at-1;
        size_t start=syllable_at(s,pos);
        if (start!=SIZE_MAX) at=forward ? start+s->cells[start].width : start;
        else if (*s->cells[pos].literal) at=forward ? unit_end(s,pos) : unit_start(s,pos);
        else for (size_t i=0; i<s->count; ++i) {
            segment g=s->path[i];
            if (g.start<=pos && pos<g.end) {
                at=forward ? g.end : g.start;
                break;
            }
        }
    }
    s->cursor=at;
    return open_menu(s,0);
}

// 手選只替換選中的範圍。若切開的是自動換音的詞，剩下的片段仍保留
// 顯示時的讀音與修正標記，不能把重新解碼後的同字誤當作原音學習。
typedef struct {
    segment seg;
    zc_syllable reading;
    bool changed;
} shown_cell;

static bool keep_part(zc_session *s, shown_cell *shown, segment g, size_t a, size_t b) {
    if (a==b) return true;
    bool changed=s->cells[g.start].changed;
    if (a!=g.start || b!=g.end) {
        zc_entry piece=zc_slice(g.e,a-g.start,b-g.start);
        bool exact=true;
        for (size_t j=a; j<b; ++j)
            if (s->cells[j].untoned || strcmp(s->input[j].text,s->cells[j].reading.text)) exact=false;
        changed &= !exact;
        piece.correction=g.e.correction;
        if (zc_seg_active(s)) {
            exact=false;
            g.partial=true;
        }
        g.source=ZC_SKIP;
        if (exact) {
            matches it=zc_matches(s->d,s->input+a,b-a);
            zc_entry e;
            while (zc_next(s->d,&it,&e)) {
                if (!zc_same(e,piece)) continue;
                piece=e;
                g.source=ZC_PASSIVE;
                if (!e.correction) break;
            }
        }
        g.start=a;
        g.end=b;
        g.e=piece;
    }
    g.word=copy_word(g.e);
    if (!g.word) return false;
    g.e.surface=g.word;
    shown[a].seg=g;
    shown[a].changed=changed;
    return true;
}

static void release_shown(shown_cell *shown, size_t n) {
    if (!shown) return;
    for (size_t i=0; i<n; ++i) free(shown[i].seg.word);
    free(shown);
}

// 在替換前擷取，避免「2 」變成「ㄉ」時把右側片段和讀音錯移一格。
static bool capture_shown(zc_session *s, size_t lo, size_t hi, shown_cell **out) {
    if (!lo && hi==s->n) return true;
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (zc_slice(g.e,0,g.end-g.start).bytes!=g.e.bytes) return true;
    }
    shown_cell *shown=calloc(s->n,sizeof(*shown));
    if (!shown) return false;
    *out=shown;
    for (size_t i=0; i<s->n; ++i) shown[i].reading=s->input[i];
    for (size_t i=0; i<s->count; ++i) {
        segment g=s->path[i];
        if (g.start<lo && !keep_part(s,shown,g,g.start,g.end<lo ? g.end : lo)) return false;
        if (g.end>hi && !keep_part(s,shown,g,g.start>hi ? g.start : hi,g.end)) return false;
    }
    return true;
}

static bool refresh_pick(zc_session *s, shown_cell *shown, size_t lo, size_t hi, size_t old_hi) {
    bool ok;
    s->picking=true;
    ok=refresh(s);
    s->picking=false;
    if (!ok || !shown) return ok;
    // 新詞跨過選取邊界（例如較長的詞包住手選）時，保留整條新路徑。
    size_t first=0,last=0;
    while (first<s->count && s->path[first].start<lo) ++first;
    while (last<s->count && s->path[last].end<=hi) ++last;
    if (first>=last || s->path[first].start!=lo || s->path[last-1].end!=hi) return true;
    // 先保留新選的片段，再依替換前後的長度差接回左右兩側。
    size_t count=s->count;
    s->count=0;
    s->auto_changed=false;
    for (size_t i=0; i<count; ++i) {
        segment g=s->path[i];
        if (i>=first && i<last) continue;
        size_t old=g.start<lo ? g.start : old_hi+(g.start-hi);
        // follow_bracket 也可能改了選取範圍外的另一半，接回原顯示時不能還原它。
        bool edited_literal=*s->cells[g.start].literal && shown[old].seg.word &&
                            strcmp(g.word,shown[old].seg.word);
        if ((s->cells[g.start].local_match || edited_literal) && shown[old].seg.end==old+g.end-g.start) {
            free(shown[old].seg.word);
            shown[old].seg=g;
            shown[old].changed=s->cells[g.start].changed;
        } else free(g.word);
    }
    size_t prefix=0;
    for (size_t i=0; i<lo; ++i) if (shown[i].seg.word) ++prefix;
    memmove(s->path+prefix,s->path+first,(last-first)*sizeof *s->path);
    for (size_t i=0; i<s->n; ++i) {
        if (i>=lo && i<hi) {
            if (i==lo) s->count+=last-first;
        } else {
            size_t old=i<lo ? i : old_hi+(i-hi);
            s->input[i]=shown[old].reading;
            s->cells[i].changed=shown[old].changed;
            segment g=shown[old].seg;
            if (g.word) {
                g.end=i+(g.end-g.start);
                g.start=i;
                s->path[s->count++]=g;
                shown[old].seg.word=NULL;
            }
        }
        s->auto_changed |= s->cells[i].changed;
    }
    if (s->opt.rerank && !s->privacy && !s->paused)
        zc_remember_display(&s->ranking,s->input,s->n,s->path,s->count);
    return true;
}

static bool choose_palette(zc_session *s, option o) {
    size_t bytes=strlen(o.word);
    if (bytes>SIZE_MAX-s->n-80 || !zc_reserve(s,s->n+bytes+80)) return false;
    if (s->menu_kind==SYMBOL_MENU) {
        zc_reset(&s->comp);
        if (o.length==1) follow_bracket(s,o.at,o.word);
        s->cursor=o.at+o.length;
        while (s->cursor>o.at) zc_erase_cell(s,s->cursor-1);
        if (!insert_text(s,o.word)) return false;
        zc_remember_palette(s,o.word);
    } else {
        bool direct=!composing(s);
        // flush_latin 也會關閉選單。保留文字直到插入完成。
        char *word=copy_word(text(o.word));
        if (!word) return false;
        bool kaomoji=s->tab==KAOMOJI;
        bool keep=zc_phrase_tab(s) && (s->opt.cjk_latin_space || s->opt.cjk_digit_space);
        if (keep) {
            char **list=zc_grow(s->verbatim,&s->verbatim_cap,s->verbatim_count+1,sizeof(*list));
            if (!list) { free(word); return false; }
            s->verbatim=list;
        }
        zc_remember_palette(s,word);
        flush_latin(s,false);
        if (!flush_pending(s)) { free(word); return false; }
        size_t at=s->cursor;
        s->palette_commit=direct || strpbrk(word,"\r\n");
        bool ok=insert_text(s,word);
        if (ok && keep) s->verbatim[s->verbatim_count++]=word;
        else free(word);
        if (!ok) return false;
        if (kaomoji && !direct) s->kaomoji=(zc_range){at,s->cursor};
    }
    zc_close_menu(s);
    return true;
}

// 我2 天 → 我ㄉ天。只有鍵後確實有空白，或單鍵加空白已出字時，才建立偏好。
static bool pick_key_symbol(zc_session *s, option o) {
    if (!s->opt.mixed_input || o.length!=1 || strlen(o.word)!=3) return false;
    cell *old=s->cells+o.at;
    cell c={0};
    size_t end=o.at+1;
    if (*old->literal) {
        c.reading=zc_lone_key(s,o.at);
        c.keys[0]=*old->literal;
        if (end<s->n && !strcmp(s->cells[end].literal," ")) {
            c.keys[1]=' ';
            ++end;
        }
    } else {
        if (!old->keys[0] || old->keys[1]!=' ' || old->keys[2]) return false;
        c.keys[0]=old->keys[0];
        c.reading=mixed_spelling(s->opt.layout,c.keys,' ');
        c.keys[1]=' ';
    }
    if (strcmp(c.reading.text,o.word)) return false;
    if (c.keys[1]) c.zhuyin_key=KEY_PICKED;
    s->cursor=end;
    while (s->cursor>o.at) zc_erase_cell(s,s->cursor-1);
    raw_syllable(s,c);
    return true;
}

static bool choose_item(zc_session *s, size_t id) {
    if (id >= s->options) return true;
    option o = s->menu[id];
    if (palette(s)) return choose_palette(s,o);
    if (zc_by_char(s->opt.kind) && s->py_n) return zc_cangjie_pick(s,id);
    if (s->menu_kind==ENGLISH_MENU) {
        strcpy(s->accepted,o.word);
    } else if (s->menu_kind==MIXED_MENU && id && id<=s->tone_count+s->retyped_count) {
        bool retry=id>s->tone_count;
        size_t at=retry ? 0 : s->tone_at;
        insert_ascii(s,s->latin,at,0,false);
        cell c={.reading=retry ? s->retyped : s->tone_candidate};
        strcpy(c.keys,s->latin+at);
        zc_insert_cell(s,c);
        if (!zc_lock_word(s,s->cursor-1,1,o.word+at,ZC_MANUAL)) return false;
        clear_latin(s);
    } else if (s->menu_kind==MIXED_MENU) {
        s->accepted[0]=0;
        s->choice=AS_TYPED;
        if (strcmp(o.word,s->latin)) {
            if (!strcmp(o.word,mixed_spelling(s->opt.layout,s->latin,0).text)) s->choice=PHONETIC;
            else strcpy(s->accepted,o.word);
        } else if (mixed_eten_equals(s->opt.layout,s->latin)) {
            // 手選原鍵只確定這個符號，下一鍵恢復自動判斷。
            flush_latin(s,false);
            return true;
        }
    } else if (o.physical) {
        size_t n=strlen(o.word);
        if (!zc_reserve(s,s->n+n+2)) return false;
        s->cursor=o.at+o.length;
        for (size_t i=0; i<o.length; ++i) zc_erase_cell(s,s->cursor-1);
        insert_ascii(s,o.word,n,0,true);
    } else if (s->menu_kind==SYLLABLE_MENU) {
        s->cursor=o.at+o.length;
        if (id) {
            cell c=s->cells[o.at];
            while (s->cursor>o.at) zc_erase_cell(s,s->cursor-1);
            if (o.raw) {
                zc_syllable y={0};
                strcpy(y.text,o.word);
                raw_syllable(s,(cell){.reading=y});
            } else {
                c.width=0;
                c.history=NULL;
                c.prefix=false;
                c.zhuyin_key=c.keys[0] && c.keys[1]==' ' && !c.keys[2] ? KEY_DECLINED : KEY_DEFAULT;
                *c.literal=0;
                zc_insert_cell(s,c);
                if (!zc_lock_word(s,o.at,1,o.word,ZC_MANUAL)) return false;
            }
        }
    } else if (o.raw) {
        if (!o.length) {
            // 手選原樣注音已確定為字面文字，下一鍵不能再接回組音。
            zc_reset(&s->comp);
            if (!insert_text(s,o.word)) return false;
        } else if (!pick_key_symbol(s,o)) {
            if (o.length==1 && *s->cells[o.at].literal) follow_bracket(s,o.at,o.word);
            s->cursor=o.at+o.length;
            while (s->cursor>o.at) zc_erase_cell(s,s->cursor-1);
            if (!insert_text(s,o.word)) return false;
        }
    } else {
        for (size_t i = 0; i < s->count; ++i) {
            segment g = s->path[i];
            if (g.e.correction && g.e.index!=SIZE_MAX && g.start<=o.at && o.at<g.end &&
                (g.start!=o.at || g.end!=o.at+o.length || !zc_same(g.e,text(o.word)))) {
                s->cells[g.start].reject = g.e.index;
                s->cells[g.start].rejected_len = g.end-g.start;
            }
        }
        if (o.readings && zc_seg_touches(s,o.at,o.length)) {
            if (!zc_seg_select(s,o.at,o.length,o.readings,o.reading_count)) return false;
            o.length=o.reading_count;
        }
        if (s->opt.advance_after_select && !s->keep_cycle) {
            size_t end=o.at+o.length;
            s->cursor=s->before && end<s->n ? unit_end(s,end) : end;
        }
        if (!zc_lock_word(s,o.at,o.length,o.word,ZC_MANUAL)) return false;
        if (o.readings) {
            for (size_t i=0; i<o.length; ++i) {
                cell *c=s->cells+o.at+i;
                c->locked_reading=o.readings[i];
                c->near_lock=o.note!=NULL || o.corrected;
                if (s->opt.layout==ZC_HSU && !c->near_lock) c->reading=o.readings[i];
            }
        }
    }
    zc_close_menu(s);
    return true;
}

static bool choose(zc_session *s, size_t id) {
    if (id>=s->options) return true;
    option o=s->menu[id];
    bool literal=o.raw || s->menu_kind==SYLLABLE_MENU;
    if (!o.length || (literal && !s->opt.rerank)) return choose_item(s,id);
    size_t n=s->n, hi=o.at+o.length;
    if (literal && o.length==1 && hi<n && !strcmp(s->cells[hi].literal," ") &&
        strlen(o.word)==3 && !strcmp(zc_lone_key(s,o.at).text,o.word)) ++hi;
    shown_cell *shown=NULL;
    bool ok=capture_shown(s,o.at,hi,&shown) && choose_item(s,id);
    if (ok && s->dirty && s->n>=n-hi)
        ok=refresh_pick(s,shown,o.at,s->n-(n-hi),hi);
    release_shown(shown,n);
    return ok;
}

static bool move_highlight(zc_session *s, bool down) {
    size_t i=s->highlight, n=s->options;
    // 英文候選只有一頁一橫列時，↑↓ 照舊逐項移動。
    unsigned cols=s->menu_kind==ENGLISH_MENU && columns(s)>=n ? 1 : columns(s);
    size_t size=page_size(s);
    size_t lo=i/size*size, hi=n<lo+size ? n : lo+size, at=i-lo;
    if (down && lo+(at/cols+1)*cols<hi) {
        s->highlight=i+cols<hi ? i+cols : hi-1;
    } else if (down && hi<n) {
        s->highlight=hi+at%cols<n ? hi+at%cols : n-1;
    } else if (!down && at>=cols) {
        s->highlight=i-cols;
    } else if (!down && lo) {
        size_t prev=lo-size+(size-1)/cols*cols+at%cols;
        s->highlight=prev<lo ? prev : lo-1;
    } else if (word_menu(s)) return next_length(s,!down,true);
    else s->highlight=down ? 0 : n-1;
    return true;
}

bool zc_turns_page(const zc_session *s, const char *k) {
    return !strcmp(k,"PageDown") || !strcmp(k,"PageUp") || (columns(s)==1 && (!strcmp(k,"Left") || !strcmp(k,"Right")));
}

static bool move_one(zc_session *s, bool forward) {
    if (forward && s->highlight+1<s->options) ++s->highlight;
    else if (!forward && s->highlight) --s->highlight;
    else if (word_menu(s)) return next_length(s,!forward,true);
    else s->highlight=forward ? 0 : s->options-1;
    return true;
}

static void change_page(zc_session *s, bool forward) {
    size_t size=page_size(s), pages=(s->options+size-1)/size;
    s->highlight=(s->highlight/size+(forward ? 1 : pages-1))%pages*size;
}

// Shift＋數字由外殼依預覽當頁的候選 ID 送 ZC_SELECT。字面符號照常組字，不能推測使用者按了 Shift。
static void preview_request(zc_session *s, zc_request *r) {
    if (r->action==ZC_VIEW || r->action==ZC_CONTEXT || r->action==ZC_DISPLAY ||
        r->action==ZC_SELECT || r->action==ZC_PAGE) return;
    if (r->action==ZC_KEY) {
        const char *k=r->key;
        size_t size=page_size(s);
        if (!strcmp(k,"Escape")) { r->action=ZC_CLOSE; return; }
        if (!strcmp(k,"PageUp") || !strcmp(k,"PageDown")) {
            change_page(s,k[4]=='D');
            r->action=ZC_PAGE;
            r->index=s->highlight/size;
            return;
        }
    }
    zc_close_menu(s);
}

static bool menu_key(zc_session *s, const char *k) {
    if (palette(s)) {
        if (!strcmp(k,"Tab") || !strcmp(k,"BackTab")) return zc_cycle_palette(s,*k=='T' ? 1 : -1);
        // 倚天的 = 是 ㄦ，只從 ` 開的符號表轉入 Emoji。↑ 修改既有符號時保留替換範圍（#467）。
        if (s->menu_kind==SYMBOL_MENU && !s->menu[0].length && !strcmp(k,"=") &&
            s->opt.kind==ZC_KIND_ZHUYIN && s->opt.layout==ZC_ETEN && !s->opt.disable_emoji && !s->privacy) {
            zc_close_menu(s);
            return zc_open_palette(s,false,s->cursor,0);
        }
        if ((s->menu_kind==PALETTE_MENU && !strcmp(k,"=")) ||
            (s->menu_kind==SYMBOL_MENU && (s->opt.style.punctuation==ZC_PUNCT_DEFAULT || s->opt.style.punctuation==ZC_PUNCT_CANGJIE) && !s->menu[0].length && !strcmp(k,"`"))) {
            zc_close_menu(s);
            flush_latin(s,false);
            if (!flush_pending(s)) return false;
            s->palette_commit=!composing(s);
            literal(s,k);
            return true;
        }
    }
    size_t n=s->options, i=s->highlight, size=page_size(s);
    if (!strcmp(k,"Escape") || !strcmp(k,"Backspace") || !strcmp(k,"Delete")) zc_close_menu(s);
    else if (!strcmp(k,"Enter")) return choose(s,i) && (!s->opt.style.enter_commit || commit(s,false));
    else if (!strcmp(k," ") && (s->opt.style.space_select || (palette(s) && *s->keys==' '))) return choose(s,i); // 大易的空白是選字鍵
    else if (!strcmp(k,"Home")) s->highlight=0;
    else if (!strcmp(k,"End")) s->highlight=n-1;
    else if (!strcmp(k,"Up") || !strcmp(k,"Down")) return move_highlight(s,*k=='D');
    else if (columns(s)>1 && (!strcmp(k,"Left") || !strcmp(k,"Right"))) {
        size_t col=i%size%columns(s);
        if (*k=='L' && col) --s->highlight;
        if (*k=='R' && col+1<columns(s) && i%size<size-1 && i+1<n) ++s->highlight;
    } else if (!strcmp(k,"PageDown") || !strcmp(k,"Right") || !strcmp(k," "))
        change_page(s,true);
    else if (!strcmp(k,"PageUp") || !strcmp(k,"Left")) change_page(s,false);
    else if (!strcmp(k,"Tab")) {
        if (s->opt.style.candidate_tab==ZC_CAND_GRID) s->style_grid=true;
        else if (s->opt.style.candidate_tab==ZC_CAND_NEXT) return move_one(s,true);
        else return next_length(s,true,false);
    }
    else if (!k[1]) {
        const char *p=strchr(s->keys,*k);
        size_t at, span=key_span(s,&at), pos=p ? (size_t)(p-s->keys) : (size_t)(*k-'0'+9)%10;
        if (p || (*k>='0' && *k<='9')) return pos>=span || choose(s,at+pos);
        if (*k=='j' || *k=='k') return step_word(s,*k=='k');
    }
    return true;
}

// 已經以聲調結尾的數字，看到後面的時間、日期或千分位才知道是數字。
// 只回頭改沒有手選鎖定的格子，保留接在後面的數字與游標右方組字。
static void revise_digits(zc_session *s, char k) {
    if (s->choice!=AUTO || k<'0' || k>'9' || !s->cursor) return;
    bool colon=!*s->latin && !strcmp(s->cells[s->cursor-1].literal,"：");
    if (!colon) {
        if (!*s->latin || s->latin[1] || !strchr(".,/-",*s->latin)) return;
        if (mixed_tone_digit(s->opt.layout,k)) {
            zc_syllable y;
            size_t cut;
            bool raw;
            if (mixed_tone(mixed_before(s),s->latin,k,AUTO,&cut,&y,&raw)==MIXED_RESOLVED) return;
        }
    }
    size_t end=s->cursor-colon, at=end;
    while (at && s->cells[at-1].tracked && strchr("0123456789",*s->cells[at-1].literal)) --at;
    if (!at) return;
    cell c=s->cells[--at];
    size_t len=strlen(c.keys);
    if (*c.literal || *c.fixed || len<2 || strspn(c.keys,"0123456789")!=len ||
        !mixed_tone_digit(s->opt.layout,c.keys[len-1])) return;
    if (at && !*s->cells[at-1].literal && (colon || *s->latin=='-' || at+1<end)) return;
    if (colon) {
        zc_erase_cell(s,end);
        strcpy(s->latin,":");
    }
    zc_erase_cell(s,at);
    size_t cursor=s->cursor;
    s->cursor=at;
    insert_ascii(s,c.keys,len,0,false);
    s->cursor=cursor+len;
}

// 沒有單字的音節以字面注音暫存。要把它和新音節一起放回整段試打，
// 例如「吃不消」的 ㄅㄨ˙ 只出現在三音節詞中，單查「不消」找不到。
// 只暫借原有格子，不做真正刪除，以免解除手選或改動拒絕紀錄。
static zc_decode_status try_join_prefix(zc_session *s, size_t start, cell c) {
    if (start==SIZE_MAX || !s->cells[start].prefix) return ZC_NO_PATH;
    cell raw[4]; // 聲母、介音、韻母、聲調
    size_t width=s->cursor-start, bytes=(s->n-s->cursor)*sizeof(cell);
    if (!width || width>sizeof(raw)/sizeof(*raw)) return ZC_NO_PATH;
    memcpy(raw,s->cells+start,width*sizeof(cell));
    memmove(s->cells+start+1,s->cells+s->cursor,bytes);
    s->cells[start]=(cell){.reading=raw[0].reading,.untoned=raw[0].untoned};
    s->n-=width-1;
    s->cursor=start+1;
    zc_decode_status result=trial_run(s,&c,true);
    s->n+=width-1;
    s->cursor=start+width;
    memmove(s->cells+s->cursor,s->cells+start+1,bytes);
    memcpy(s->cells+start,raw,width*sizeof(cell));
    return result;
}

// 回傳這一鍵是否留下可用下一鍵修正的原樣音節。
static bool finish_reading(zc_session *s, cell c) {
    size_t start=before_syllable(s);
    if (try_join_prefix(s,start,c)==ZC_DECODE_OK) {
        cell first={.reading=s->cells[start].reading,.untoned=s->cells[start].untoned};
        while (s->cursor>start) zc_erase_cell(s,s->cursor-1);
        zc_insert_cell(s,first);
        zc_insert_cell(s,c);
        return false;
    }
    matches it=zc_matches(s->d,&c.reading,1);
    zc_entry e;
    if (!zc_next(s->d,&it,&e)) {
        // 刪掉片語的一部分可能已留下無解的音節。此時仍收成音節，方便補回缺字。
        if (trial_run(s,&c,false)==ZC_NO_PATH && trial_run(s,NULL,true)!=ZC_NO_PATH) {
            // 本身沒有對應單字的音節，仍可能跟前一鍵合成有效讀音。
            if (zc_merging(s) && s->cursor && s->cursor==s->n) {
                size_t old=s->n, width=old<ZC_TOUCH_WINDOW ? old : ZC_TOUCH_WINDOW;
                cell tail[ZC_TOUCH_WINDOW];
                memcpy(tail,s->cells+old-width,width*sizeof(*tail));
                s->cells[s->n++]=c;
                ++s->cursor;
                s->merge_dirty=true;
                if (zc_remerge(s) && s->cells[s->n-1].merge.count) return false;
                s->n=s->cursor=old;
                memcpy(s->cells+old-width,tail,width*sizeof(*tail));
            }
            c.prefix=trial_run(s,&c,true)==ZC_DECODE_OK;
            if (c.prefix) *c.keys=0;
            raw_syllable(s,c);
            return !c.prefix;
        }
    }
    zc_insert_cell(s,c);
    return false;
}

// 直接輸入的聲調沒有對應字時保留注音，再按一次相同聲調才照字面留下。
// 九宮格必須先試完這組鍵的所有拼法，不能只看排第一個的讀音。
static void complete_symbol(zc_session *s, cell c) {
    if (strstr(c.reading.text,"˙")) zc_reachable_reading(mixed_before(s),&c.reading);
    if (!c.untoned && s->opt.error_hint && !s->opt.mixed_input && !s->opt.toneless &&
        s->opt.layout<ZC_PINYIN && strlen(c.reading.text)>=6 &&
        strcmp(s->retry_symbol.text,c.reading.text) && trial_run(s,&c,true)==ZC_NO_PATH &&
        try_join_prefix(s,before_syllable(s),c)==ZC_NO_PATH && trial_run(s,NULL,true)!=ZC_NO_PATH) {
        zc_syllable y=c.reading;
        if (!zc_reachable_reading(mixed_before(s),&y)) {
            s->refused_symbol=c.reading;
            const char *p=y.text,*end=p+strlen(p);
            uint32_t r;
            while (p<end && zc_next_scalar(&p,end,&r) && zc_class_of(r)!=ZC_TONE)
                zc_symbol(&s->comp,r);
            return;
        }
    }
    finish_reading(s,c);
}

bool zc_finish_nine(zc_session *s, int tone) {
    zc_nine_choices readings=zc_nine_list(s->nine,false,tone);
    if (!readings.count) return false;
    s->nine->count=0;
    cell c={.reading=readings.items[0],.untoned=!tone};
    if (readings.count>1) c.nine=readings;
    s->allow_rerank=true;
    complete_symbol(s,c);
    return true;
}

static bool finish_untoned(zc_session *s) {
    if (zc_nine_pending(s->nine)) return zc_finish_nine(s,0);
    if (!s->opt.toneless || s->english) return false;
    zc_syllable y=zc_pending(&s->comp);
    cell c={.reading=y,.untoned=true,.abbreviated=zc_abbreviable(s,y)};
    if (!zc_legal(&y) && !c.abbreviated) return false;
    zc_touch_finish(s,&c);
    zc_reset(&s->comp);
    finish_reading(s,c);
    return true;
}

// 閉括號跟著同一組字區內尚未配對的開括號，忽略中間已成對的巢狀括號。
static bool half_bracket(const zc_session *s, char key, bool fallback, bool *paired) {
    if (!strchr(")]}",key)) return fallback;
    const char *opens=key==')' ? "(（〔【〈《［｛︵﹙︹︻﹝︷﹛" : "[{「『﹁﹃“‘";
    const char *closes=key==')' ? ")）〕】〉》］｝︶﹚︺︼﹞︸﹜" : "]}」』﹂﹄”’";
    size_t depth=0;
    for (size_t i=s->cursor; i; --i) {
        const char *t=s->cells[i-1].literal;
        if (!*t) continue;
        if (strstr(closes,t)) ++depth;
        else if (strstr(opens,t)) {
            if (!depth) { *paired=true; return !t[1]; }
            --depth;
        }
    }
    return fallback;
}

// dfu3 可能暫時解成「起」。句點後再接英數時，將未鎖定的自動改錯接回原文。
static void restore_retyped_token(zc_session *s, char k) {
    if (!s->cursor || s->choice!=AUTO || *s->accepted || s->latin[1]) return;
    if (!strchr("0123456789abcdefghijklmnopqrstuvwxyz",k|32)) return;
    const cell *c=&s->cells[s->cursor-1];
    if (!c->retyped || *c->fixed || *c->literal) return;
    size_t n=strlen(c->keys);
    if (!n || !mixed_tone_digit(s->opt.layout,c->keys[n-1]) || strspn(c->keys,"abcdefghijklmnopqrstuvwxyz0123456789")!=n) return;
    memcpy(s->latin,c->keys,n);
    strcpy(s->latin+n,".");
    zc_erase_cell(s,s->cursor-1);
}

static bool mixed_has_tone_digit(zc_session *s) {
    for (const char *p=s->latin; *p; ++p)
        if (mixed_tone_digit(s->opt.layout,*p)) return true;
    return false;
}

static void type_mixed(zc_session *s, char k) {
    if (*s->latin=='.') restore_retyped_token(s,k);
    size_t n=strlen(s->latin);
    if (*s->accepted || n==64) {
        flush_latin(s,false);
        n=0;
    }
    if (s->choice==PHONETIC && k!=' ' && !mixed_tone_digit(s->opt.layout,k)) {
        char joined[66];
        memcpy(joined,s->latin,n);
        joined[n]=k;
        joined[n+1]=0;
        if (!*mixed_spelling(s->opt.layout,joined,0).text) {
            cell c={.reading=mixed_spelling(s->opt.layout,s->latin,' ')};
            if (*c.reading.text && n<=3) {
                strcpy(c.keys,s->latin);
                raw_syllable(s,c);
                clear_latin(s);
                n=0;
            }
        }
    }
    if (k>='0' && k<='9') {
        revise_digits(s,k);
        n=strlen(s->latin);
    }
    if (!n && (mixed_tone_digit(s->opt.layout,k) || k=='@' || k=='_')) {
        restore_token_digits(s);
        n=strlen(s->latin);
    }
    if (k==' ' || mixed_tone_digit(s->opt.layout,k)) {
        size_t split;
        zc_syllable y;
        bool raw=false;
        // 自訂英文詞裡的數字不結束音節。明確選回注音時仍用原本的聲調規則。
        char joined[66];
        memcpy(joined,s->latin,n);
        joined[n]=k==' ' ? 0 : k;
        joined[n+1]=0;
        bool literal_word=s->choice!=PHONETIC && zc_custom_english(s->model->custom,joined,k!=' ');
        if (n==1 && k==' ' && !literal_word && zc_prefer_key(s,&y)) {
            raw_syllable(s,(cell){.reading=y,.keys={*s->latin,' '},.zhuyin_key=KEY_APPLIED});
            clear_latin(s);
            return;
        }
        bool resolved=false, retyped=false;
        if (n && !literal_word) {
            mixed_context context=mixed_before(s);
            mixed_tone_result result=mixed_tone(context,s->latin,k,s->choice,&split,&y,&raw);
            resolved=result==MIXED_RESOLVED;
            // 中文後的四鍵可能是兩鍵英文接注音，也可能是一個完整音節多按一鍵。
            bool retry_split=context.n && resolved && !raw && split==2 && n==4;
            mixed_retype mode=retry_split ? RETYPE_SPLIT : RETYPE_AUTO;
            zc_syllable corrected;
            // 已判斷為原文的聲調數字不在下一鍵重試。
            if ((result==MIXED_NO_MATCH || retry_split) && s->choice==AUTO && !mixed_has_tone_digit(s) &&
                mixed_retyped_reading(context,joined,mode,&corrected)) {
                y=corrected;
                retyped=true;
                split=0;
                resolved=true;
            }
        }
        if (resolved) {
            if (split) insert_ascii(s,s->latin,split,0,false);
            cell c={.reading=y,.retyped=retyped};
            memcpy(c.keys,s->latin+split,n-split);
            c.keys[n-split]=k;
            if (raw && n==1 && k==' ' && s->choice==PHONETIC) c.zhuyin_key=KEY_PICKED;
            if (raw) raw_syllable(s,c);
            else finish_reading(s,c);
            clear_latin(s);
            return;
        }
        if (!n || k==' ') {
            if (n && raw) {
                insert_ascii(s,s->latin,n,0,false);
                clear_latin(s);
            } else flush_latin(s,false);
            insert_ascii(s,&k,1,0,false);
            return;
        }
    }
    if (!strcmp(s->latin,"0")) {
        restore_token_digits(s);
        n=strlen(s->latin);
    }
    const char *punct=zc_punct(s->opt.layout,k);
    if (punct && !(n && strchr("_^",k))) {
        bool as_typed=n && latin_text(s)==s->latin;
        bool join=n && strchr(":\\'",k) && (as_typed || zc_english_has(english_view(s),s->latin));
        if (!n && k==':' && s->cursor && s->cells[s->cursor-1].tracked &&
            strchr("0123456789",*s->cells[s->cursor-1].literal)) join=true;
        if (!join) {
            flush_latin(s,false);
            bool paired=false;
            if (half_bracket(s,k,as_typed && k!='<' && k!='>',&paired)) {
                insert_ascii(s,&k,1,0,false);
                if (paired) strcpy(s->cells[s->cursor-1].literal_key,punct);
            } else {
                insert_text(s,punct);
                if (paired || k=='<' || k=='>' || (!s->full_width && s->opt.shift_symbol_halfwidth)) s->cells[s->cursor-1].literal_key[0]=k;
            }
            return;
        }
    }
    s->latin[n]=k;
    s->latin[n+1]=0;
}

// 僅允許從沒有未完成音節的位置起頭，長詞優先。退格、移動等操作會中斷追蹤。
static void track_untoned(zc_session *s, size_t n, size_t start, char key) {
    if (n==ZC_CUSTOM_LENGTH) {
        --n;
        memmove(s->run_keys,s->run_keys+1,n);
        memmove(s->run_start,s->run_start+1,n*sizeof(size_t));
    }
    s->run_start[n]=start;
    s->run_keys[n]=key;
    s->run_keys[n+1]=0;
    s->run_count=n+1;
}

static bool restore_english(zc_session *s, size_t n, const char *k) {
    if (strcmp(k," ") && strcmp(k,"Enter") && (k[1] || !zc_punct(s->opt.layout,*k))) return false;
    for (size_t i=0; i<n; ++i) {
        size_t at=s->run_start[i];
        if (at>s->cursor || !zc_custom_english(s->model->custom,s->run_keys+i,false)) continue;
        zc_reset(&s->comp);
        while (s->cursor>at) zc_erase_cell(s,s->cursor-1);
        for (size_t j=i; j<n; ++j) literal(s,(char[]){s->run_keys[j],0});
        if (*k!=' ') return false;
        literal(s," ");
        return true;
    }
    return false;
}

// 英文候選只有自訂或已學習的英文詞可用反悔鍵，其他照常退格／刪除。
static const char *english_forgettable(const zc_session *s) {
    if (s->privacy || s->paused) return NULL;
    const char *w=NULL;
    if (s->options && (s->menu_kind==ENGLISH_MENU || s->menu_kind==MIXED_MENU))
        w=s->menu[s->highlight].word;
    else if (!s->options && !s->english && *s->latin && *s->suffix) w=s->replacement;
    char normalized[49];
    if (!w || !english(w,normalized)) return NULL;
    if (zc_custom_english(s->model->custom,w,false) ||
        (get(s->model,ENGLISH,normalized) && !get(s->model,TOMBS,normalized))) return w;
    return NULL;
}

static bool forget_candidate(zc_session *s, zc_snapshot *out, const char *english_word) {
    size_t cursor=s->highlight;
    const char *w=english_word ? english_word : s->menu[cursor].word;
    if (!zc_forget_option(s,out,w,english_word!=NULL)) return false;
    if (!out->forgot && !out->vocab_changed) return true;
    if (english_word) {
        bool mixed=s->menu_kind==MIXED_MENU;
        zc_close_menu(s);
        s->dismissed=false;
        if (mixed && !mixed_menu(s)) return false;
    } else {
        for (size_t i=0; i<s->n; ++i) {
            size_t n=s->cells[i].span;
            if (!n || n>s->n-i) continue;
            const char *rest=w;
            for (size_t j=0; j<n; ++j) {
                const char *part=s->cells[i+j].fixed;
                if (strncmp(rest,part,strlen(part))) { rest=NULL; break; }
                rest+=strlen(part);
            }
            if (rest && !*rest) unlock(s,i,i+n,RELEASE_LOCK);
        }
        size_t len=s->menu[0].length, anchor=s->menu[0].at+(s->before ? len : 0);
        zc_close_menu(s);
        s->dirty=true;
        if (!refresh(s) || !anchored(s,anchor,len,s->before)) return false;
        bool exact=false;
        for (size_t i=0; i<(s->split ? s->split : s->options); ++i)
            if (!s->menu[i].note) exact=true;
        if (!exact) return open_menu(s,0);
    }
    if (s->options) s->highlight=cursor<s->options ? cursor : s->options-1;
    return true;
}

// 自訂詞以注音儲存，字根打的字沒有讀音可記。
static bool can_mark(const zc_session *s) {
    return s->opt.vocab_keys && !s->options && s->opt.kind==ZC_KIND_ZHUYIN;
}

static bool mark_key(zc_session *s, const char *k, zc_snapshot *out, bool *used) {
    *used=true;
    bool left=!strcmp(k,"ShiftLeft");
    if (left || !strcmp(k,"ShiftRight")) {
        if (!composing(s)) { out->handled=false; return true; }
        if (*zc_pending(&s->comp).text || *s->latin || s->english) return true;
        if (!s->marking) { s->anchor=s->cursor; s->marking=true; }
        size_t to=s->cursor;
        if (left && to) to=unit_start(s,to-1);
        else if (!left && to<s->n) to=unit_end(s,to);
        size_t length=to>s->anchor ? to-s->anchor : s->anchor-to;
        if (length>ZC_CUSTOM_LENGTH) out->notices[out->notice_count++]="最多選 32 個字";
        else s->cursor=to;
        return true;
    }
    if (s->marking) {
        size_t lo=s->anchor, hi=s->cursor;
        if (lo>hi) { lo=s->cursor; hi=s->anchor; }
        s->marking=false;
        if (!strcmp(k,"Enter") || !strcmp(k,"Escape")) {
            s->cursor=s->anchor;
            if (!strcmp(k,"Escape")) return true;
            char word[4*ZC_CUSTOM_LENGTH+1];
            if (!zc_add_mark(s,out,lo,hi,word)) return false;
            return !out->vocab_changed || zc_lock_word(s,lo,hi-lo,word,ZC_MANUAL);
        }
        if (!strcmp(k,"Backspace") || !strcmp(k,"Delete")) {
            s->cursor=hi;
            while (s->cursor>lo) zc_erase_cell(s,s->cursor-1);
            return true;
        }
    }
    *used=false;
    return true;
}

static const char *punct_of(const zc_session *s, char key) {
    if (s->opt.title_marks && key=='<') return "《";
    if (s->opt.title_marks && key=='>') return "》";
    return zc_punct(s->opt.layout,key);
}

// 組字中保留被寬度設定替換掉的按鍵，↓ 可換回原標點或鍵帽字元。
// 1 已處理，0 交給後續按鍵流程，-1 為記憶體不足。
static int width_key(zc_session *s, char key, const char *punct, zc_snapshot *out) {
    bool keycap=zc_keycap_halfwidth(&s->opt,key);
    bool shifted=strchr("~!@#$%^&*()_+{}|:\"<>?",key)!=NULL;
    if (!keycap && !shifted) return false;
    size_t n=strlen(s->latin);
    if (s->opt.mixed_input && n) {
        bool as_typed=!strcmp(latin_text(s),s->latin);
        if (keycap && !*s->accepted && n<64 && strchr(":\\'_^?&",key) &&
            (as_typed || (s->choice==AUTO && zc_english_has(english_view(s),s->latin)))) {
            s->latin[n]=key;
            s->latin[n+1]=0;
            out->handled=true;
            return true;
        }
        if (!keycap && (strchr("_^",key) || (as_typed && !strchr("<>",key)))) return false;
    }
    char half=(keycap || s->opt.layout>=ZC_PINYIN) ? key : key=='<' ? ',' : key=='>' ? '.' : key=='"' ? ';' : key;
    if (!composing(s)) {
        out->handled=half!=key;
        if (out->handled) {
            literal(s,(char[]){half,0});
            s->palette_commit=true;
        }
        return true;
    }
    out->handled=true;
    flush_latin(s,false);
    if (!flush_pending(s)) return -1;
    cell c={.literal={half,0}};
    const char *const *group=zc_symbol_group(c.literal);
    bool known=false;
    if (group) for (; *group; ++group) if (!strcmp(*group,punct)) known=true;
    if (!known) strcpy(c.literal_key,punct);
    if (key!=half) c.extra_key=key;
    zc_insert_cell(s,c);
    return true;
}

static const char *ctrl_punct(const char *key) {
    static const char *const items[]={"，","。","、","；","？","！","：","（","）"};
    const char *keys=ZC_CTRL_PUNCT_KEYS;
    _Static_assert(sizeof(ZC_CTRL_PUNCT_KEYS)-1==sizeof(items)/sizeof(*items),"ctrl punctuation keys");
    if (strncmp(key,"Ctrl+",5) || !key[5] || key[6]) return NULL;
    const char *p=strchr(keys,key[5]);
    return p ? items[p-keys] : NULL;
}

static bool append_pinyin(zc_session *s, char key) {
    char *keys=zc_grow(s->py,&s->py_cap,s->py_n+2,1);
    if (!keys) return false;
    s->py=keys;
    keys[s->py_n++]=key;
    keys[s->py_n]=0;
    return true;
}

static bool pinyin_reachable(zc_session *s, zc_syllable *y) {
    if (zc_reachable_reading(mixed_before(s),y)) return true;
    zc_hypothesis h[ZC_MAX_READINGS];
    size_t n=zc_expand(s->opt.layout,*y,false,s->opt.fuzzy_select,h);
    for (size_t i=1; i<n; ++i) {
        matches it=zc_matches(s->d,&h[i].reading,1);
        zc_entry e;
        if (it.sys.begin!=it.sys.end || zc_next_phrase(s->d,&it,true,&e)) return true;
    }
    return false;
}

// 聲調鍵和空白拒絕無效輸入，其他按鍵先將拼不成音節的字母照字面留下。
// 回傳 false 只表示配置失敗。拒收時保留按鍵，讓使用者修改。
static bool close_pinyin(zc_session *s, int tone, bool strict, zc_snapshot *out) {
    if (s->opt.kind!=ZC_KIND_ZHUYIN) return zc_root_close(s,strict,out);
    size_t a=s->cursor;
    while (a && !*s->cells[a-1].literal) --a;
    zc_layout_rows(s,a,s->cursor,0,0,0,false);
    size_t count=0;
    zc_syllable *parts=calloc(s->py_n,sizeof(*parts));
    if (!parts) return false;
    zc_document_scoring(s,a);
    s->d->after_number=after_number(s,a,false);
    zc_decode_status status=zc_py_split(s->d,s->rows+a,s->locks+a,s->cursor-a,
        s->opt.layout==ZC_XIAOHE,s->py,s->py_n,tone,parts,&count);
    s->d->after_number=s->d->before_number=false;
    s->d->document_weight=0;
    if (status==ZC_NO_PATH && !strict) {
        free(parts);
        s->py_n=0;
        return insert_text(s,s->py);
    }
    if (status!=ZC_DECODE_OK && status!=ZC_NO_PATH) { free(parts); return false; }
    if (status==ZC_NO_PATH || (tone && !pinyin_reachable(s,parts+count-1))) {
        free(parts);
        out->bell=s->opt.error_hint;
        return true;
    }
    s->py_n=0;
    s->allow_rerank=true;
    for (size_t i=0; i+1<count; ++i) zc_insert_cell(s,(cell){.reading=parts[i],.untoned=true});
    finish_reading(s,(cell){.reading=parts[count-1],.untoned=!tone});
    free(parts);
    return true;
}

static bool pinyin_key(zc_session *s, const char *k, zc_snapshot *out, bool *used) {
    size_t at=s->sp_at;
    s->sp_at=0;
    *used=false;
    if (s->english || s->options) return true;
    bool live=s->opt.layout==ZC_XIAOHE && s->py_toneless;
    int tone=!k[1] && *k>='1' && *k<='5' ? *k-'0' : 0;
    *used=true;
    if (!k[1] && *k>='a' && *k<='z') {
        if (!live || s->py_n!=1) return append_pinyin(s,*k);
        if (!zc_sp_pair(*s->py,*k)) { out->bell=s->opt.error_hint; return true; }
        if (!append_pinyin(s,*k) || !close_pinyin(s,0,true,out)) return false;
        s->sp_at=s->cursor;
        memcpy(s->sp_keys,s->py,2);
        return true;
    }
    if (!s->py_n) {
        // 雙拼逐字轉換後，只有緊接的數字能替剛收的音節加聲調。
        if (tone && at && at==s->cursor && !*s->cells[at-1].literal && s->cells[at-1].untoned) {
            zc_erase_cell(s,at-1);
            if (!append_pinyin(s,s->sp_keys[0]) || !append_pinyin(s,s->sp_keys[1]) ||
                !close_pinyin(s,tone,true,out)) return false;
            if (s->py_n) {
                if (!close_pinyin(s,0,true,out)) return false;
                s->sp_at=at;
            }
            return true;
        }
        if (live && !strcmp(k," ") && composing(s)) return commit(s,false);
        if (live && !strcmp(k,"Backspace") && s->cursor && s->cursor==s->n &&
            !*s->cells[s->cursor-1].literal) {
            char first=zc_sp_initial(s->cells[s->cursor-1].reading);
            zc_erase_cell(s,s->cursor-1);
            return !first || append_pinyin(s,first);
        }
        *used=false;
        return true;
    }
    if (!strcmp(k,"'")) return s->py[s->py_n-1]=='\'' || append_pinyin(s,'\'');
    if (tone) return close_pinyin(s,tone,true,out);
    if (!strcmp(k," ")) {
        if (!s->py_toneless) return close_pinyin(s,1,true,out);
        return close_pinyin(s,0,true,out) && (s->py_n || commit(s,false));
    }
    if (!strcmp(k,"Backspace")) { s->py[--s->py_n]=0; return true; }
    if (!strcmp(k,"Escape")) { s->py_n=0; return true; }
    *used=false;
    if (!close_pinyin(s,0,false,out) || !refresh(s)) return false;
    return strcmp(k,"Tab") || suggest(s);
}

static bool cycle_key(const zc_session *s, const char *k) {
    return (s->opt.style.tab==ZC_TAB_CYCLE && (!strcmp(k,"Tab") || !strcmp(k,"BackTab"))) ||
           (s->opt.style.up_cycle && !strcmp(k,"Up"));
}

// 手選可能改變重排結果，連按時仍以首次開出的順序前後移動。
static bool cycle_candidate(zc_session *s, bool back) {
    bool continuing=s->cycle.count!=0;
    if (continuing) {
        free(s->menu);
        s->menu=s->cycle.menu;
        s->menu_cap=s->cycle.cap;
        s->options=s->cycle.count;
        s->split=s->cycle.split;
        s->highlight=s->cycle.index;
        s->menu_kind=s->cycle.kind;
        s->before=s->cycle.before;
        s->cycle.menu=NULL;
        s->cycle.count=0;
    } else if (!open_menu(s,0)) return false;
    if (!s->options) return true;
    size_t limit=s->split ? s->split : s->options;
    if (!s->split && word_menu(s) && s->menu[limit-1].raw) --limit;
    if (!limit) { zc_close_menu(s); return true; }
    if (!continuing) {
        option o=s->menu[0];
        for (size_t i=0; i<s->count; ++i) {
            segment g=s->path[i];
            if (g.start>o.at || g.end<o.at+o.length) continue;
            zc_entry word=zc_slice(g.e,o.at-g.start,o.at-g.start+o.length);
            for (size_t j=0; j<limit; ++j) if (zc_same(word,text(s->menu[j].word))) {
                s->highlight=j;
                break;
            }
            break;
        }
    }
    s->highlight=(s->highlight+(back ? limit-1 : 1))%limit;
    option o=s->menu[s->highlight];
    if (o.at+o.length>s->n) { zc_close_menu(s); return true; }
    size_t cursor=s->cursor;
    s->keep_cycle=true;
    bool ok=choose(s,s->highlight);
    s->keep_cycle=false;
    s->cursor=cursor<s->n ? cursor : s->n;
    return ok;
}

static bool style_literal(zc_session *s, const char *word) {
    flush_latin(s,false);
    return flush_pending(s) && insert_text(s,word);
}

static bool append_commit(zc_session *s, const char *word) {
    char *next=join(s->commit ? s->commit : "","",word);
    if (!next) return false;
    free(s->commit);
    s->commit=next;
    return true;
}

static const char *wide_text(zc_input_style r, char ch, char buf[4]) {
    if (ch==' ') return "　";
    if ((r.punctuation==ZC_PUNCT_MS || r.punctuation==ZC_PUNCT_CHEWING) && ch=='\'') return "’";
    if (r.punctuation==ZC_PUNCT_CHEWING) {
        if (ch=='"') return "”";
        if (ch=='[') return "〔";
        if (ch==']') return "〕";
    }
    unsigned code=0xfee0u+(unsigned char)ch;
    buf[0]=(char)(0xe0|(code>>12));
    buf[1]=(char)(0x80|((code>>6)&63));
    buf[2]=(char)(0x80|(code&63));
    buf[3]=0;
    return buf;
}

// 微軟全形模式：中英文都要能用 ↓ 換同組符號。
static bool wide_symbol_composes(zc_input_style r, const char *wide) {
    const char *const *group=r.punctuation==ZC_PUNCT_MS ? zc_symbol_group(wide) : NULL;
    return group && group[0] && group[1];
}

static bool keep_punctuation(zc_session *s, char ch) {
    size_t n=strlen(s->latin);
    if (!s->opt.mixed_input || s->english || s->full_width || *zc_pending(&s->comp).text ||
        !n || *s->accepted || n+1>=sizeof(s->latin)) return false;
    if (strcmp(latin_text(s),s->latin) && !(s->choice==AUTO && zc_english_has(english_view(s),s->latin))) return false;
    s->latin[n]=ch;
    s->latin[n+1]=0;
    return true;
}

static bool style_key(zc_session *s, const char *k, zc_snapshot *out, bool *used) {
    zc_input_style r=s->opt.style;
    *used=true;
    if (!strcmp(k,"ShiftSpace")) {
        switch (r.shift_space) {
        case ZC_SHIFT_WIDTH: s->full_width=!s->full_width; return true;
        case ZC_SHIFT_SPACE:
            if (s->options) { change_page(s,true); return true; }
            if (!composing(s)) return append_commit(s," ");
            if (s->cursor==s->n) return commit(s,false) && append_commit(s," ");
            return style_literal(s," ");
        case ZC_SHIFT_SINGLE: if (!open_menu(s,1)) return false; break;
        default: break;
        }
        out->handled=zc_session_composing(s);
        return true;
    }
    bool printable=!k[1] && *k>=' ' && *k<='~';
    bool keypad=!strncmp(k,"KP",2) && k[2]>='!' && k[2]<='~' && !k[3];
    char buf[4];
    if (s->symbol_prefix) {
        if (!strcmp(k,"Escape") || !strcmp(k,"Backspace")) { s->symbol_prefix=false; return true; }
        if (!printable) {
            if (zc_print_key(k)) {
                s->symbol_prefix=false;
                return style_literal(s,k);
            }
            *used=false;
            return true;
        }
        s->symbol_prefix=false;
        if (zc_ms_raw(*k)) return style_literal(s,*k=='\'' ? "、" : wide_text(r,*k,buf));
        char ctrl[]="Ctrl+ ";
        ctrl[5]=*k;
        const char *p=ctrl_punct(ctrl);
        if (!p) p=zc_punct(s->opt.layout,*k);
        return style_literal(s,p ? p : wide_text(r,*k,buf));
    }
    if (s->full_width && s->english && s->menu_kind==ENGLISH_MENU && (printable || keypad)) zc_close_menu(s);
    if (s->options) {
        // 排成多欄的英文補字用自己的方向鍵規則（key()）：頭尾的 ← → 交給程式，↑↓ 換排。
        if (r.horizontal && !palette(s) && !(s->menu_kind==ENGLISH_MENU && columns(s)>1)) {
            if (!strcmp(k,"Left") || !strcmp(k,"Right")) return move_one(s,*k=='R');
            if (!strcmp(k,"Up") || !strcmp(k,"Down")) {
                // 四排以上的選字鍵只標反白所在的兩排，↑↓ 要能換排；翻頁用 PgUp／PgDn（#474）。
                if (tall_grid(s)) return move_highlight(s,*k=='D');
                change_page(s,*k=='D');
                return true;
            }
        }
        *used=false;
        return true;
    }
    if (!s->english && r.reopen_tone && (!strcmp(k,"ShiftDelete") || !strcmp(k,"ShiftBackspace"))) {
        if (*zc_pending(&s->comp).text) zc_backspace(&s->comp);
        else if (s->cursor && !*s->cells[s->cursor-1].literal) {
            zc_syllable reading=s->cells[s->cursor-1].reading;
            zc_erase_cell(s,s->cursor-1);
            const char *p=reading.text,*end=p+strlen(p);
            uint32_t c;
            while (zc_next_scalar(&p,end,&c)) if (zc_class_of(c)!=ZC_TONE) zc_symbol(&s->comp,c);
        } else out->handled=composing(s);
        return true;
    }
    if (!s->english && r.punctuation==ZC_PUNCT_MS && !strcmp(k,"`")) {
        flush_latin(s,false);
        s->symbol_prefix=true;
        return true;
    }
    if (!s->english && (cycle_key(s,k) || (r.tab==ZC_TAB_SEGMENT && !strcmp(k,"Tab")))) {
        out->handled=composing(s);
        if (!out->handled || *zc_pending(&s->comp).text) return true;
        return cycle_key(s,k) ? cycle_candidate(s,*k=='B') : zc_change_segmentation(s);
    }
    if (keypad && s->full_width) {
        const char *wide=wide_text(r,k[2],buf);
        return composing(s) ? style_literal(s,wide) : append_commit(s,wide);
    }
    if (!printable) { *used=false; return true; }
    bool raw=r.punctuation==ZC_PUNCT_MS && zc_ms_raw(*k);
    if (raw && keep_punctuation(s,*k)) return true;
    if (s->full_width && (raw || s->english)) {
        const char *wide=wide_text(r,*k,buf);
        if (s->english && *s->latin && !s->n) return commit(s,false) && append_commit(s,wide);
        return raw || composing(s) || wide_symbol_composes(r,wide) ? style_literal(s,wide) : append_commit(s,wide);
    }
    if (raw && !(s->english && *s->latin)) {
        if (!s->english && *zc_pending(&s->comp).text) {
            zc_reset(&s->comp);
            if (!composing(s)) return append_commit(s,k);
        }
        out->handled=composing(s);
        return !out->handled || style_literal(s,k);
    }
    bool upper=*k>='A' && *k<='Z';
    if (s->english) {
        if (r.caps_lower && s->caps && !s->opt.english_autocomplete && (upper || (*k>='a' && *k<='z')))
            return composing(s) ? style_literal(s,k) : append_commit(s,k);
        *used=false;
        return true;
    }
    if (upper && r.shift_letter==ZC_LETTER_COMMIT) return commit(s,false) && append_commit(s,k);
    if (upper && r.shift_letter==ZC_LETTER_LOWER) {
        char lower[]={(char)(*k-'A'+'a'),0};
        const char *word=s->full_width ? wide_text(r,*lower,buf) : lower;
        return composing(s) ? style_literal(s,word) : append_commit(s,word);
    }
    if (s->full_width && (upper || (*k==' ' ? !composing(s) :
        !zc_phonetic_key(s->opt.layout,*k) && !zc_punct(s->opt.layout,*k)))) {
        const char *wide=wide_text(r,*k,buf);
        return composing(s) || wide_symbol_composes(r,wide) ? style_literal(s,wide) : append_commit(s,wide);
    }
    if ((r.punctuation==ZC_PUNCT_STANDARD || r.punctuation==ZC_PUNCT_CHEWING) && *k=='\\')
        return keep_punctuation(s,*k) || style_literal(s,"＼");
    *used=false;
    return true;
}

static bool key(zc_session *s, const char *k, zc_snapshot *out) {
    size_t run=s->run_count;
    s->run_count=0;
    bool active = composing(s), repeat = s->tone_done, dropped = s->dropped;
    bool retype=s->may_retype;
    s->may_retype=false;
    char retry = s->refused;
    uint32_t tone = s->tone;
    s->tone_done = s->dropped = false;
    s->tone = s->refused = 0;
    bool roots=s->opt.kind!=ZC_KIND_ZHUYIN;
    if (roots && !s->symbol_prefix) { // ` 後面的鍵是符號，不是字根，也不是拼音
        if (zc_by_char(s->opt.kind) && s->suggestion && !strcmp(k,"Tab")) return accept(s);
        zc_root_result r=zc_root_key(s,&k,out);
        if (r==ZC_ROOT_NEXT) {
            // 還是同一次按鍵，commit 清掉的這些要留著。
            bool private_input=s->privacy, blocked=s->local_blocked, after_guess=s->root_after_guess;
            if (!commit(s,false)) return false;
            s->privacy=private_input;
            s->local_blocked=blocked;
            s->root_after_guess=after_guess;
            zc_join_document(s);
            r=zc_root_key(s,&k,out);
        }
        if (r==ZC_ROOT_MENU) return menu_key(s,k);
        if (r!=ZC_ROOT_PASS) return r==ZC_ROOT_DONE;
        if (!refresh(s)) return false;
        active=composing(s);
    } else if (!roots && !s->symbol_prefix && s->opt.layout>=ZC_PINYIN) {
        bool used;
        if (!pinyin_key(s,k,out,&used)) return false;
        if (used) return true;
        active=composing(s);
    }
    if (zc_nine_pending(s->nine) && !s->options) {
        if (!strcmp(k,"Backspace")) { --s->nine->count; return true; }
        if (!strcmp(k,"Escape")) { s->nine->count=0; return true; }
        if (zc_finish_nine(s,0)) {
            if (!refresh(s)) return false;
            if (!strcmp(k,"Tab") && !suggest(s)) return false;
        }
    }
    if (s->opt.style.version) {
        if (zc_keycap_halfwidth(&s->opt,*k) && !s->english && !s->full_width && !s->symbol_prefix && !s->options && !k[1]) {
            const char *p=punct_of(s,*k);
            int handled=p ? width_key(s,*k,p,out) : 0;
            if (handled) return handled>0;
        }
        bool used;
        if (!style_key(s,k,out,&used)) return false;
        if (used) return true;
    }
    bool shifted=false; // Shift＋←／→：英文候選不吃，交給程式選取文字
    if (!strcmp(k,"ShiftDelete") || !strcmp(k,"ShiftBackspace")) {
        if (s->opt.vocab_keys) {
            const char *word=english_forgettable(s);
            if (word || word_menu(s)) return forget_candidate(s,out,word);
        }
        k+=5;
    } else if ((!strcmp(k,"ShiftLeft") || !strcmp(k,"ShiftRight")) &&
               !can_mark(s)) {
        k+=5;
        shifted=true;
    }
    if (can_mark(s)) {
        bool used;
        if (!mark_key(s,k,out,&used)) return false;
        if (used) return true;
    }
    if (!strncmp(k,"KP",2) && k[2]>='!' && k[2]<='~' && !k[3]) {
        k+=2;
        if (!s->english) {
            if (s->options) return *k<'0' || *k>'9' || menu_key(s,k);
            out->handled=active;
            if (active) {
                flush_latin(s,false);
                if (!flush_pending(s)) return false;
                literal(s,k);
            }
            return true;
        }
    }
    const char *ctrl=ctrl_punct(k);
    if (ctrl) {
        out->handled=s->opt.ctrl_punct && !s->english;
        if (out->handled && !s->options) {
            flush_latin(s,false);
            if (!flush_pending(s)) return false;
            literal(s,ctrl);
        }
        return true;
    }
    if (s->options && s->menu_kind!=ENGLISH_MENU) return menu_key(s,k);
    bool printable = !k[1] && *k >= ' ' && *k <= '~';
    bool letter = printable && ((*k >= 'A' && *k <= 'Z') || (*k >= 'a' && *k <= 'z'));
    if (s->english) {
        bool boundary = !strcmp(k," ") || !strcmp(k,"Enter") || !strcmp(k,"Tab") || !strcmp(k,"BackTab") ||
            !strcmp(k,"Left") || !strcmp(k,"Right") || !strcmp(k,"Up") || !strcmp(k,"Down") ||
            !strcmp(k,"Home") || !strcmp(k,"End") || !strcmp(k,"PageUp") || !strcmp(k,"PageDown");
        bool open=s->opt.english_autocomplete && !s->paused && !s->privacy && !s->blocked;
        bool adjacent=(s->cursor && latin_cell(s->cells+s->cursor-1)) ||
                      (s->cursor<s->n && latin_cell(s->cells+s->cursor));
        size_t n=strlen(s->latin);
        if (open && (n || !adjacent)) {
            if (s->options && !strcmp(k,"Tab")) return choose(s,s->highlight);
            if (s->options && (!strcmp(k,"Down") || !strcmp(k,"Up"))) return menu_key(s,k);
            // 多排、橫排時 ← → 逐項移動反白（跨排）；第一項的 ← 和最後一項的 → 交給程式，不吃掉沒作用的鍵。
            if (s->options && !shifted && columns(s)>1) {
                if (!strcmp(k,"Right") && s->highlight+1<s->options) { ++s->highlight; return true; }
                if (!strcmp(k,"Left") && s->highlight) { --s->highlight; return true; }
            }
            // 中文組字裡的英文候選關閉後，再按 Esc 交給整段組字的清除設定。
            bool dismiss=!strcmp(k,"Escape") && (!s->n || s->options || *s->accepted);
            if (n && (!strcmp(k,"Backspace") || dismiss)) {
                zc_close_menu(s);
                s->dismissed=dismiss;
                if (*s->accepted) s->accepted[0]=0;
                else if (!s->dismissed) {
                    --n;
                    if (s->assisted>n) s->assisted=n;
                }
                s->latin[n]=0;
                return true;
            }
            if (letter && strlen(latin_text(s))<48) {
                zc_close_menu(s);
                if (*s->accepted) {
                    strcpy(s->latin,s->accepted);
                    s->accepted[0]=0;
                    s->assisted=n=strlen(s->latin);
                }
                s->dismissed=false;
                s->latin[n]=*k;
                s->latin[n+1]=0;
                return true;
            }
        }
        if (!s->n) {
            out->handled=n && !strcmp(k,"Enter");
            if (n) {
                s->space_commit=!strcmp(k," ");
                if (!commit(s,false)) return false;
            }
            if (boundary || printable) s->blocked=!boundary;
            if (letter && s->caps && s->opt.style.caps_lower) {
                out->handled=true;
                return append_commit(s,k);
            }
            return true;
        }
        if (n && !strcmp(k,"Tab")) return true;
        flush_latin(s,false);
        if (boundary || printable) s->blocked=!boundary;
    }
    if (!s->english && !strcmp(k,"=") && !s->opt.disable_emoji && s->opt.layout!=ZC_ETEN && !s->privacy) {
        const cell *prev=s->cursor ? s->cells+s->cursor-1 : NULL;
        bool ascii=prev && prev->tracked && prev->literal[0]>' ' && !prev->literal[1];
        if (!ascii && (!*s->latin || strcmp(latin_text(s),s->latin)))
            return zc_open_palette(s,false,s->cursor,0);
    }
    if (!s->english && !strcmp(k,"`")) {
        flush_latin(s,false);
        return zc_open_palette(s,true,s->cursor,0);
    }
    out->handled = active;
    // 非 ASCII 按鍵不交給注音或英文拼字，先把游標前的暫存按畫面順序收下。
    if (active && (unsigned char)*k>=128 && zc_print_key(k)) return style_literal(s,k);
    if (printable && !s->english && !s->full_width && (s->opt.shift_symbol_halfwidth || zc_keycap_halfwidth(&s->opt,*k))) {
        const char *punct=punct_of(s,*k);
        int handled=punct ? width_key(s,*k,punct,out) : 0;
        if (handled) return handled>0;
    }
    if (s->opt.mixed_input && !s->english) {
        size_t n=strlen(s->latin);
        if (!n) restore_pending(s);
        if (printable && !*zc_pending(&s->comp).text && *k!='`' && (active || *k!=' ')) {
            if (!active && !zc_phonetic_key(s->opt.layout,*k) && strchr("=+*%$#@|",*k)) return true; // 倚天的 = 是 ㄦ，照注音鍵收（#158）
            out->handled=true;
            type_mixed(s,*k);
            return true;
        }
        if (n && (!strcmp(k,"Backspace") || !strcmp(k,"Escape"))) {
            if (*s->accepted) s->accepted[0]=0;
            else if (n==1 || !strcmp(k,"Escape")) clear_latin(s);
            else s->latin[n-1]=0;
            return true;
        }
        if (n && (!strcmp(k,"Tab") || (!strcmp(k,"Right") && at_tail(s) &&
            *s->suffix && !strncmp(s->replacement,s->latin,n)))) {
            if (*s->suffix) strcpy(s->accepted,s->replacement);
            return true;
        }
        if (n && (!strcmp(k,"Left") || !strcmp(k,"Right") || !strcmp(k,"Home") ||
                  !strcmp(k,"End") || !strcmp(k,"Delete"))) flush_latin(s,false);
    }
    if (run && restore_english(s,run,k)) return true;
    if (s->opt.toneless && !s->english && active) {
        if (s->opt.layout==ZC_STANDARD && !strcmp(k,"'")) { finish_untoned(s); return true; }
        if (!strcmp(k,"Down") || !strcmp(k,"Home") || !strcmp(k,"End") ||
            !strcmp(k,"Left") || !strcmp(k,"Right") || !strcmp(k,"Tab")) {
            if (finish_untoned(s)) {
                if (!refresh(s)) return false;
                // 右鍵只接受按下前就已顯示的建議。Tab 可以直接接受剛完成的音節所算出的補全。
                if (!strcmp(k,"Tab") && !suggest(s)) return false;
            }
        }
    }
    if ((!strcmp(k,"Escape") || !strcmp(k,"Backspace")) && zc_undo_repair(s)) return true;
    if (!strcmp(k,"Enter")) return !active || commit(s,false);
    if (!strcmp(k,"Escape")) {
        if (s->preview) { s->preview=false; return true; }
        if (*zc_pending(&s->comp).text) zc_reset(&s->comp);
        else if (!zc_seg_clear(s) && !s->opt.esc_keep_composition) reset(s);
    } else if (!strcmp(k,"Backspace")) {
        if (s->kaomoji.end && s->cursor==s->kaomoji.end) {
            while (s->cursor>s->kaomoji.begin) zc_erase_cell(s,s->cursor-1);
            s->kaomoji=(zc_range){0};
            restore_pending(s);
            return true;
        }
        if (zc_undo_tail(s)) return true;
        restore_pending(s);
        if (!zc_backspace(&s->comp) && s->cursor) {
            if (zc_seg_backspace(s) || zc_merge_backspace(s)) return true;
            size_t at=unit_start(s,s->cursor-1);
            while (s->cursor>at) zc_erase_cell(s,s->cursor-1);
            restore_pending(s);
        }
    } else if (!strcmp(k,"Delete")) {
        if (!flush_pending(s)) return false;
        if (s->cursor<s->n) {
            size_t end=unit_end(s,s->cursor);
            while (end>s->cursor) zc_erase_cell(s,--end);
        }
    } else if (!strcmp(k,"Up")) {
        if (!s->english && s->n && !*s->latin && !*zc_pending(&s->comp).text) {
            size_t pos=s->cursor;
            if (pos && (s->opt.candidate_before_cursor || pos==s->n)) --pos;
            if (*s->cells[pos].literal && syllable_at(s,pos)==SIZE_MAX) return symbol_menu(s,pos,true);
        }
    } else if (!strcmp(k,"Down")) return open_menu(s,0);
    else if (!strcmp(k,"Tab")) {
        if (s->suggestion) return accept(s);
        s->preview=active && !s->english && at_tail(s) && !*zc_pending(&s->comp).text;
    }
    else if (!strcmp(k,"Right") && s->suggestion && !s->arrived && (!s->rewrite_offset || hints_use_right(s))) return accept(s);
    else if (!strcmp(k,"Home") || !strcmp(k,"End") || !strcmp(k,"Left") || !strcmp(k,"Right")) {
        if (*zc_pending(&s->comp).text) return true;
        if (!strcmp(k,"Home")) s->cursor = 0;
        if (!strcmp(k,"End")) s->cursor = s->n;
        if (!strcmp(k,"Left") && s->cursor) s->cursor=unit_start(s,s->cursor-1);
        if (!strcmp(k,"Right") && s->cursor<s->n) {
            s->cursor=unit_end(s,s->cursor);
            s->arrived=true;
        }
    } else if (printable) {
        if (s->english) { literal(s,k); return true; }
        if (*k == ' ' && tone) {
            if (!dropped && s->cursor) zc_erase_cell(s,s->cursor-1);
            char mark[] = {(char)0xcb,(char)(0x80|(tone&63)),0};
            literal(s,mark);
            s->cells[s->cursor-1].literal_key[0]=s->tone_key;
            return true;
        }
        if (*k==' ' || zc_phonetic_key(s->opt.layout,*k)) restore_pending(s);
        if (*k == ' ' && !*zc_pending(&s->comp).text) {
            if (s->n && (s->opt.space_inserts_space || (s->cursor && number_char(s->cells[s->cursor-1].literal)))) {
                literal(s," ");
                return true;
            }
            return open_menu(s,0);
        }
        if (retype && *k!=' ' && zc_phonetic_key(s->opt.layout,*k)) {
            zc_status status=retype_literal(s,*k);
            if (status!=ZC_IGNORED) return status==ZC_PENDING;
        }
        size_t start=s->opt.toneless && !*zc_pending(&s->comp).text ? s->cursor : SIZE_MAX;
        // 實體鍵與觸控注音用相同規則切分簡拼；共存模式的實體鍵仍由混打判斷。
        if (s->opt.toneless && (zc_punct(s->opt.layout,*k) ||
            (!s->opt.mixed_with_toneless && zc_break_symbol(s,s->comp.base,zc_fixed_symbol(s->opt.layout,*k)))))
            finish_untoned(s);
        zc_step step = zc_press(&s->comp,s->opt.layout,(unsigned char)*k);
        out->handled = true;
        if (step.status == ZC_NO_MEMORY) return false;
        if (s->opt.toneless && *k!=' ' && zc_custom_count(s->model->custom) &&
            (step.status==ZC_PENDING || step.status==ZC_COMPLETE))
            track_untoned(s,run,start,*k);
        if (step.status == ZC_PENDING) return true;
        if (step.status == ZC_COMPLETE) {
            zc_syllable y = step.done;
            if (strstr(y.text,"˙")) zc_reachable_reading(mixed_before(s),&y);
            if (!s->opt.toneless && s->opt.error_hint && *k != retry && strlen(zc_pending(&s->comp).text) > 3) {
                zc_decode_status status=trial_run(s,&(cell){.reading=y},true);
                if (status == ZC_DECODE_NO_MEMORY) return false;
                // 游標右邊的文字可能讓整段無解，左邊能接成詞頭時仍須保留聲調。
                if (status == ZC_NO_PATH && !zc_reachable_reading(mixed_before(s),&y) &&
                    try_join_prefix(s,before_syllable(s),(cell){.reading=y})==ZC_NO_PATH &&
                    trial_run(s,NULL,true)!=ZC_NO_PATH) {
                    s->refused = *k;
                    out->bell = true;
                    return true;
                }
            }
            bool abbreviated=s->opt.abbreviation && !zc_legal(&y) && zc_abbreviable(s,zc_pending(&s->comp));
            if (finish_reading(s,(cell){.reading=y,.abbreviated=abbreviated})) {
                swap_retype(s);
                s->may_retype=true;
            }
            zc_reset(&s->comp);
            s->tone_done = true;
        } else if (zc_class_of(step.symbol) == ZC_TONE) {
            if (repeat || !s->cursor || !*s->cells[s->cursor-1].literal ||
                !strchr("0123456789",s->cells[s->cursor-1].literal[0])) s->tone = step.symbol;
            s->tone_key=*k;
            if (!repeat) literal(s,k);
            s->tone_done = s->dropped = repeat;
        } else {
            const char *punct = punct_of(s,*k);
            if (!punct && !active) { out->handled = false; return true; }
            if (!flush_pending(s)) return false;
            if (!insert_text(s,punct ? punct : k)) return false;
            if (punct && !s->full_width && s->opt.shift_symbol_halfwidth) s->cells[s->cursor-1].literal_key[0]=*k;
        }
    } else if (strcmp(k,"Up") && strcmp(k,"PageDown") && strcmp(k,"PageUp") && strcmp(k,"BackTab"))
        out->handled = false;
    return true;
}

// #90 切到英文時只暫存未完成的注音。許氏按鍵歷史跟著組音器移動，保留退格能力。
static void swap_composer(zc_session *s) {
    zc_composer tmp=s->comp;
    s->comp=s->toggle.comp;
    s->toggle.comp=tmp;
}

static void mode(zc_session *s, bool english, bool restore) {
    s->symbol_prefix=false;
    zc_close_menu(s);
    if (english && !s->english) {
        finish_untoned(s);
        if (*zc_pending(&s->comp).text) swap_composer(s);
        if (*s->latin && latin_text(s)==s->phonetic.text) {
            strcpy(s->toggle.latin,s->latin);
            s->toggle.choice=s->choice;
            s->toggle.assisted=s->assisted;
            clear_latin(s);
        }
        if (s->nine) s->nine->count=0;
    }
    flush_latin(s,english);
    if (restore && !english && s->english) {
        if (*zc_pending(&s->toggle.comp).text) swap_composer(s);
        if (*s->toggle.latin) {
            strcpy(s->latin,s->toggle.latin);
            s->choice=s->toggle.choice;
            s->assisted=s->toggle.assisted;
            *s->toggle.latin=0;
        }
    }
    s->english = english;
    s->blocked = false;
}

static bool direct_symbols(zc_session *s, zc_request r, zc_snapshot *out) {
    const char *p=r.key, *end=p+strlen(p);
    while (p<end) {
        uint32_t sym;
        if (!zc_next_scalar(&p,end,&sym)) return false;
        if (!zc_class_of(sym)) { out->handled=false; continue; }
        restore_pending(s);
        if (!*zc_pending(&s->comp).text) s->pending_keys=NULL;
        zc_touch_slot key={.symbol=(uint16_t)sym};
        if (!zc_touch_prepare(s,&key,r.neighbors,r.near_count)) return false;
        sym=key.symbol;
        if (zc_break_symbol(s,s->comp.base,sym)) finish_untoned(s);
        if (!zc_touch_note(s,&key)) return false;
        zc_syllable before=zc_pending(&s->comp);
        zc_step step=zc_symbol(&s->comp,sym);
        if (step.status==ZC_COMPLETE) {
            cell c={.reading=step.done,.abbreviated=!zc_legal(&step.done) && zc_abbreviable(s,before)};
            zc_touch_finish(s,&c);
            zc_reset(&s->comp);
            complete_symbol(s,c);
        } else if (step.status!=ZC_PENDING) out->handled=false;
    }
    return true;
}

// 預覽和直接點詞都可能先完成游標前的鍵。借用原模型，在獨立組字狀態試算，
// 失敗時保留原按鍵、鎖定、候選與游標。試算不提交，不改動個人資料。
static zc_session *touch_copy(zc_session *s) {
    zc_options opt=s->opt;
    opt.chars=s->d->chars;
    // 預覽沿用既有的音節機率及未完成的九宮格按鍵。
    opt.abbreviation=false;
    opt.spatial=(zc_spatial_options){0};
    zc_session *t=zc_session_new(s->model,s->d->lm,opt);
    if (!t) return NULL;
    t->opt.abbreviation=s->opt.abbreviation;
    t->opt.spatial=s->opt.spatial;
    if (s->nine) {
        t->nine=malloc(sizeof(*t->nine));
        if (!t->nine) goto fail;
        *t->nine=*s->nine;
    }
    // 全拼可能一次收下多個音節，試算也要預留整串按鍵的空間。
    if (!zc_reserve(t,(s->opt.nine_segment ? 3 : 1)*s->n+16+s->py_n)) goto fail;
    if (s->n) memcpy(t->cells,s->cells,s->n*sizeof(*s->cells));
    t->n=s->n;
    t->cursor=s->cursor;
    t->comp.base=s->comp.base;
    t->pending_keys=s->pending_keys;
    t->digit_left=s->digit_left;
    t->confirmed=s->confirmed;
    t->document_enabled=s->document_enabled;
    t->privacy=s->privacy;
    t->paused=s->paused;
    t->local_blocked=s->local_blocked;
    t->display_columns=s->display_columns;
    t->dirty=true;
    return t;
fail:
    zc_session_free(t);
    return NULL;
}

static zc_session *touch_trial(zc_session *s) {
    zc_session *t=touch_copy(s);
    if (!t || !refresh(t)) goto fail;
    if (s->py_n) {
        t->py=copy_word(text(s->py));
        if (!t->py) goto fail;
        t->py_n=s->py_n;
        t->py_cap=s->py_n+1;
        // 不完整的拼音留在副本，不把末尾字母當成字面符號，也不預覽前一字。
        if (!close_pinyin(t,0,true,&(zc_snapshot){0})) goto fail;
    } else finish_untoned(t);
    if (!refresh(t)) goto fail;
    return t;
fail:
    zc_session_free(t);
    return NULL;
}

// #156：只預覽剛輸入的音節，不開符號或英文選單。聲調選填時借用手機的
// 試算，取走候選，保留原來的注音，讓下一鍵仍能補聲調、改韻母或退格。
static bool preview_candidates(zc_session *s) {
    if (s->options || s->english || s->symbol_prefix || *s->latin || zc_nine_pending(s->nine)) return true;
    zc_syllable pending=zc_pending(&s->comp);
    zc_session *t=s;
    if (s->py_n || *pending.text) {
        // 小鶴聲調選填每兩鍵就收音，剩下的一鍵還不能預覽。
        if (s->py_n) {
            if (!s->py_toneless || s->opt.layout!=ZC_PINYIN) return true;
        } else if (!s->opt.toneless || (!zc_legal(&pending) && !zc_abbreviable(s,pending))) return true;
        t=touch_trial(s);
        if (!t) return false;
    }
    bool ok=true;
    if (!t->py_n && t->cursor && !*t->cells[t->cursor-1].literal)
        ok=open_words(t,0,t->cursor-1,true);
    if (t!=s) {
        if (ok && t->options) {
            free(s->menu);
            s->menu=t->menu;
            s->menu_cap=t->menu_cap;
            s->options=t->options;
            s->split=t->split;
            s->before=t->before;
            t->menu=NULL;
            t->options=0;
        }
        if (s->py_n && s->options) s->touch_preview=t;
        else zc_session_free(t);
    }
    s->style_grid=false;
    s->passive_menu=s->options!=0;
    return ok;
}

bool zc_preview_pending(zc_session *s, zc_snapshot *out) {
    if (!s || !out) return false;
    *out=(zc_snapshot){0};
    zc_session_free(s->touch_preview);
    s->touch_preview=NULL;
    zc_syllable pending=zc_pending(&s->comp);
    if (!zc_nine_list(s->nine,false,0).count &&
        (!s->opt.toneless || (!zc_legal(&pending) && !zc_abbreviable(s,pending)))) return true;
    zc_session *t=touch_trial(s);
    if (!t) return false;
    s->touch_preview=t;
    return open_menu(t,0) && render(t,out) && zc_preedit_snapshot(t,out);
}

static bool fix_word(zc_session *s, size_t at, size_t len, const char *word, zc_snapshot *out) {
    zc_session *t=NULL;
    if (!len || (len>zc_limit(s->d) && !zc_seg_touches(s,at,len)) || s->py_n) goto rejected;
    t=touch_trial(s);
    if (!t) return false;
    if (zc_nine_pending(t->nine) || *zc_pending(&t->comp).text ||
        at>t->n || len>t->n-at) goto rejected;
    for (size_t i=at; i<at+len; ++i) if (*t->cells[i].literal) goto rejected;
    bool graph=zc_seg_touches(t,at,len);
    zc_entry match={0};
    if (graph) {
        if (!zc_seg_find(t,at,len,word,&match)) { zc_session_free(t); return false; }
        if (!match.length) goto rejected;
    } else {
        // 詞庫只查指定區間。只有確實能以原音組成的詞才交給手選流程。
        zc_layout_rows(t,at,at+len,at,at+len,0,false);
        t->d->lattice=t->rows;
        zc_walk walk;
        zc_walk_init(&walk,t->d,at,at+len);
        matches it;
        bool fits=false;
        while (!fits && zc_walk_next(&walk,t->d,t->input,&it)) {
            if (it.length!=len || walk.corrected[walk.depth]) continue;
            zc_entry e;
            while (zc_next(t->d,&it,&e)) {
                if (zc_same(e,text(word))) { fits=true; break; }
            }
        }
        t->d->lattice=NULL;
        if (!fits) goto rejected;
    }
    bool offered=graph ? offer_reading(t,match,at,len,false) : zc_offer(t,text(word),at,len,false);
    if (!offered || !choose(t,0) || !refresh(t)) {
        zc_session_free(t);
        return false;
    }
    if (graph) len=match.length;
    for (size_t i=0; i<t->count; ++i) {
        segment g=t->path[i];
        if (graph) {
            if (g.start>at || g.end<at+len || !zc_same(zc_slice(g.e,at-g.start,at-g.start+len),text(word))) continue;
        } else if (g.start!=at || g.end!=at+len || !zc_same(g.e,text(word))) continue;
        zc_close_menu(s);
        zc_touch_adopt(s,t);
        s->pending_keys=NULL;
        memcpy(s->cells,t->cells,t->n*sizeof(*t->cells));
        s->cursor=t->cursor;
        s->n=t->n;
        zc_reset(&s->comp);
        if (s->nine) s->nine->count=0;
        if (graph) {
            // 保留選取前後的片段與學習來源。重新整句解碼會把被切開的殘詞當成獨立輸入。
            clear_path(s);
            memcpy(s->path,t->path,t->count*sizeof(*t->path));
            s->count=t->count;
            t->count=0;
            memcpy(s->input,t->input,t->n*sizeof(*t->input));
            memcpy(s->locks,t->locks,t->n*sizeof(*t->locks));
            for (size_t j=0; j<s->n; ++j) s->locks[j].surface=s->cells[j].fixed;
            s->auto_changed=t->auto_changed;
            s->segment_dirty=true;
        } else s->dirty=true;
        s->appended=false;
        zc_session_free(t);
        return true;
    }
rejected:
    zc_session_free(t);
    out->notices[out->notice_count++]="沒有這個候選";
    return true;
}

static bool path_matches(const zc_session *s, const char *word) {
    for (size_t i=0; i<s->count; ++i) {
        const segment *g=s->path+i;
        if (strncmp(word,g->word,g->e.bytes)) return false;
        word+=g->e.bytes;
    }
    return !*word;
}

// 手機候選列可能顯示另一個輸入框評分的結果。只在試算時逐字限制詞面，
// 不限制斷詞，也不留下手選紀錄。對不上時要保留原本顯示的整條路徑。
static bool align_shown(zc_session *s, const char *word, bool *matched) {
    zc_session *t=touch_copy(s);
    if (!t) return false;
    const char *p=word, *end=p+strlen(word);
    bool ok=true;
    for (size_t i=0; i<t->n; ++i) {
        const char *start=p;
        uint32_t c;
        if (!zc_next_scalar(&p,end,&c)) goto done;
        t->locks[i]=*t->cells[i].literal ? (zc_entry){0} :
                    (zc_entry){.surface=start,.bytes=(size_t)(p-start),.length=1};
    }
    if (p!=end) goto done;
    if (!refresh_path(t,true)) { ok=false; goto done; }
    if (!path_matches(t,word)) goto done;
    clear_path(s);
    memcpy(s->path,t->path,t->count*sizeof(*s->path));
    s->count=t->count;
    t->count=0;
    memcpy(s->cells,t->cells,s->n*sizeof(*s->cells));
    memcpy(s->input,t->input,s->n*sizeof(*s->input));
    s->auto_changed=t->auto_changed;
    *matched=true;
done:
    zc_session_free(t);
    return ok;
}

// picked 表示使用者挑了這一句（例如把模型換掉的字選回來），比照接受提示鎖成手選再送出，下次才記得。
static bool commit_shown(zc_session *s, const char *word, bool picked, zc_snapshot *out) {
    out->handled=false;
    if ((!s->n && !s->py_n) || s->options || s->english || *s->latin) return true;
    for (size_t i=0; i<s->n; ++i) if (s->cells[i].span) return true;
    if (s->py_n && !close_pinyin(s,0,false,out)) return false;
    finish_untoned(s);
    if (*zc_pending(&s->comp).text || zc_nine_pending(s->nine) || s->py_n) return true;
    if (!refresh(s)) return false;
    out->handled=path_matches(s,word);
    if (!out->handled && !align_shown(s,word,&out->handled)) return false;
    if (!out->handled) return true;
    for (size_t i=0; picked && i<s->count; ++i) {
        segment g=s->path[i];
        if (*s->cells[g.start].literal) continue;
        if (!zc_lock_word(s,g.start,g.end-g.start,g.word,ZC_MANUAL)) return false;
        s->cells[g.start].suggested=s->dirty=true;
    }
    return commit(s,false);
}

// 接受觸控候選列的補全。重新核對整個詞，過時的候選和同音改寫都不能直接接受。
static bool accept_completion(zc_session *s, const char *word, zc_snapshot *out) {
    out->handled=false;
    if (!*word || s->english || *s->latin) return true;
    if (s->opt.kind!=ZC_KIND_ZHUYIN) {
        if (!s->suggestion || s->privacy || s->paused || strcmp(s->suggestion,word)) return true;
        out->handled=true;
        return accept(s);
    }
    if (s->py_n && !close_pinyin(s,0,false,out)) return false;
    if ((zc_nine_pending(s->nine) || *zc_pending(&s->comp).text) && !finish_untoned(s)) return true;
    zc_close_menu(s);
    if (!refresh(s)) return false;
    size_t cursor=s->cursor;
    // 括號內的補全畫面上看得到，就在游標前接受；其他位置照舊看組字最後。
    if (!at_tail(s)) s->cursor=s->n;
    if (!suggest(s)) { s->cursor=cursor; return false; }
    if (!s->suggestion || s->rewrite_offset || strcmp(s->suggestion,word)) {
        s->cursor=cursor;
        return true;
    }
    out->handled=true;
    return accept(s);
}

bool zc_rescore(zc_session *s) {
    if (!s || !s->n || s->dirty || !rank_allowed(s) ||
        s->generation!=s->model->generation || s->revision!=s->model->revision) return false;
    for (size_t i=0; i<s->n; ++i) if (s->cells[i].span) return false;
    s->allow_rerank=s->dirty=true;
    bool ok=refresh(s);
    s->allow_rerank=false;
    return ok;
}

// 句尾的 → 只接受按鍵前已顯示的改字建議。待定的注音、拼音或九宮格按鍵
// 可能在處理方向鍵時才收成音節，這次不能順便接受剛出現的建議。
static bool right_accepts_rewrite(const zc_session *s) {
    if (!s->opt.right_accepts_rewrite || s->opt.style.tab!=ZC_TAB_DEFAULT || s->english || s->arrived ||
        s->options || s->symbol_prefix || !at_tail(s) || s->dirty ||
        *zc_pending(&s->comp).text || s->py_n || zc_nine_pending(s->nine)) return false;
    if (*s->latin) return *s->suffix && strncmp(s->replacement,s->latin,strlen(s->latin));
    return s->suggestion && s->rewrite_offset;
}

bool zc_handle(zc_session *s, zc_request r, zc_snapshot *out) {
    if (!s || !out || (unsigned)r.action > ZC_UNHANDLED ||
        (r.action==ZC_KEY && (!r.key || !*r.key))) return false;
    if (r.near_count && !r.neighbors) return false;
    zc_collect_keys(s);
    if (!r.key) r.key="";
    if (candidate_preview(s)) preview_request(s,&r);
    // 重畫或翻頁仍要用全拼試算的前文。其他操作收起預覽時一併釋放。
    if (!candidate_preview(s) || !s->py_n || r.action==ZC_CLOSE || (r.action==ZC_SELECT && r.index<s->options)) {
        zc_session_free(s->touch_preview);
        s->touch_preview=NULL;
    }
    bool preview=s->opt.auto_candidates && !s->options && r.action==ZC_KEY &&
                 ((*r.key && !r.key[1]) || !strcmp(r.key,"Backspace"));
    if (r.action!=ZC_VIEW && r.action!=ZC_CONTEXT && r.action!=ZC_DISPLAY &&
        r.action!=ZC_BACKSPACE && !(r.action==ZC_KEY && (!strcmp(r.key,"Backspace") || !strcmp(r.key,"Escape"))))
        zc_forget_repair(s);
    if (r.action!=ZC_VIEW && r.action!=ZC_CONTEXT && r.action!=ZC_DISPLAY &&
        !(r.action==ZC_KEY && cycle_key(s,r.key))) clear_cycle(s);
    if (r.action==ZC_SYMBOL && r.group && *r.group) {
        if (!s->d->chars) {
            s->d->chars=s->opt.chars ? s->opt.chars : zc_charfreq_new(s->d->lex,s->d->lm);
            if (!zc_charfreq_matches(s->d->chars,s->d->lex,s->d->lm)) return false;
        }
        if (!s->nine) s->nine=zc_nine_new(s->d->lex,s->d->lm);
        if (!s->nine) return false;
    }
    *out = (zc_snapshot){.handled=true};
    if (r.action!=ZC_VIEW && r.action!=ZC_CONTEXT && r.action!=ZC_DISPLAY &&
        !(r.action==ZC_TOGGLE && r.restore && s->english)) {
        zc_reset(&s->toggle.comp);
        *s->toggle.latin=0;
    }
    if (r.action!=ZC_VIEW) {
        ++s->request_id;
        if (r.action!=ZC_SELECT) zc_clear_predictions(s);
    }
    s->palette_changed=s->root_changed=false;
    if (r.action!=ZC_VIEW && (r.action!=ZC_KEY || strcmp(r.key,"Backspace"))) s->kaomoji=(zc_range){0};
    free(s->notice);
    s->notice=NULL;
    if (r.action!=ZC_VIEW && r.action!=ZC_DISPLAY && r.action!=ZC_CONTEXT) {
        s->retry_symbol=s->refused_symbol;
        s->refused_symbol.text[0]=0;
    }
    if (!s->py_n) s->root_after_guess=false;
    if (r.action!=ZC_VIEW && r.action!=ZC_CONTEXT && r.action!=ZC_DISPLAY) {
        s->now_ms=r.at_ms;
        if (!r.at_ms || (r.action!=ZC_BACKSPACE && (r.action!=ZC_KEY || strcmp(r.key,"Backspace")))) {
            s->erased_at=0;
            s->spare_erases=0;
        }
    }
    if (r.action!=ZC_KEY && r.action!=ZC_VIEW) s->marking=false;
    s->allow_rerank=r.action==ZC_SYMBOL || r.action==ZC_BACKSPACE ||
        (r.action==ZC_KEY && (strlen(r.key)==1 || !strcmp(r.key,"Backspace")));
    if (r.action!=ZC_VIEW && r.action!=ZC_ACCEPT && (r.action!=ZC_KEY || (strcmp(r.key,"Tab") && strcmp(r.key,"Escape"))))
        s->preview=false;
    free(s->commit);
    s->commit = NULL;
    size_t extra=r.action==ZC_SYMBOL ? strlen(r.key) : 0;
    if (extra>(SIZE_MAX-16-s->n-s->py_n-s->run_count-64)/4) return false;
    if (s->opt.nine_segment && s->nine) extra+=s->n;
    if (!zc_reserve(s,s->n+16+extra*4+s->py_n+s->run_count+strlen(*s->accepted ? s->accepted : s->latin))) return false;
    s->privacy = r.private_input || (composing(s) && s->privacy);
    if (r.digit_known && !composing(s)) s->digit_left=r.digit_before;
    bool private_input=s->privacy; // commit 會重設組字狀態
    if (r.private_input || (r.action==ZC_PAUSE && r.on)) {
        zc_clear_document(s);
        if (s->opt.rerank && r.private_input && s->n) s->dirty=true;
        zc_ranking_reset(&s->ranking);
        if (!s->local_blocked && s->n) s->dirty=true;
        s->local_blocked=true;
        if (s->menu_kind==ENGLISH_MENU || s->menu_kind==MIXED_MENU ||
            zc_close_private_palette(s)) zc_close_menu(s);
    }
    if (r.action != ZC_KEY && r.action != ZC_VIEW && r.action != ZC_DISPLAY && r.action != ZC_CONTEXT) {
        s->sp_at=0;
        s->tone = s->refused = 0;
        s->run_count=0;
        s->may_retype = s->dropped = s->tone_done = false;
    }
    if (r.action!=ZC_KEY || strcmp(r.key,"Right")) s->arrived=false;
    // Tab、右鍵和直接接受沿用畫面上的補全，不能因其他輸入框更新而改選未顯示的詞。
    bool accepting=r.action==ZC_ACCEPT || (r.action==ZC_KEY && (!strcmp(r.key,"Tab") || !strcmp(r.key,"Right")));
    // 刪詞或清除紀錄之後，先更新畫面，不能改收另一個尚未顯示的詞。
    if (s->root_hint_stale && (accepting || r.action==ZC_ACCEPT_COMPLETION)) {
        r.action=ZC_VIEW;
        accepting=false;
    }
    bool rewrite=r.action==ZC_KEY && !strcmp(r.key,"Right") && right_accepts_rewrite(s);
    bool keep=rewrite || (accepting && s->suggestion && !s->dirty && !s->neural_suggestion &&
                          !(s->privacy && (s->repair_length || s->opt.kind!=ZC_KIND_ZHUYIN)));
    if (!keep) {
        if (!refresh(s)) return false;
        if (accepting && !suggest(s)) return false;
    }
    bool open=r.action==ZC_CANDIDATES && !zc_by_char(s->opt.kind); // 一次打一個字的輸入法，候選一直都列著
    if (s->py_n && ((r.action==ZC_COMMIT && !*r.key) || open || r.action==ZC_MOVE ||
        r.action==ZC_TOGGLE || (r.action==ZC_MODE && r.on) ||
        (r.action==ZC_CAPS_LOCK && r.on && !s->caps && s->opt.caps_lock_english))) {
        if (!close_pinyin(s,0,false,out) || !refresh(s)) return false;
    }
    size_t old_cursor=s->cursor;
    bool pending_number=pending_number_tail(s);
    bool pending_latin=*s->latin!=0;
    switch (r.action) {
    case ZC_SYMBOL:
        flush_latin(s,false);
        if ((r.group && *r.group) || zc_nine_pending(s->nine) || zc_seg_open(s))
            out->handled=zc_nine_symbol(s,r.key,r.group);
        else if (!direct_symbols(s,r,out)) return false;
        s->symbol_pending=*zc_pending(&s->comp).text || zc_nine_pending(s->nine);
        out->bell=*s->refused_symbol.text!=0;
        break;
    case ZC_BACKSPACE:
        zc_close_menu(s);
        if (!key(s,"Backspace",out)) return false;
        break;
    case ZC_NINE_READING:
        if (!(s->opt.nine_segment ? zc_seg_fix(s,r.index,r.key,r.length) : zc_fix_nine(s,r.index,r.key))) out->notices[out->notice_count++]="沒有這個讀音";
        break;
    case ZC_LITERAL:
        if (!zc_reserve(s,s->n+ZC_TAIL_BYTES) || !zc_literal_tail(s,r.length,r.key,out)) return false;
        break;
    case ZC_FIX:
        if (!fix_word(s,r.index,r.length,r.key,out)) return false;
        break;
    case ZC_KEY: {
        bool edit=!strcmp(r.key,"Backspace") || !strcmp(r.key,"Escape");
        if (!edit && s->symbol_pending) {
            // 九宮格由 key 依按鍵決定是否完成。實體字母不能接在觸控注音後面。
            if (s->opt.mixed_with_toneless && !zc_nine_pending(s->nine) &&
                finish_untoned(s) && !refresh(s)) return false;
            s->symbol_pending=false;
        }
        if (!key(s,rewrite ? "Tab" : r.key,out)) return false;
        // 標示只由 Shift＋←／→ 延續。操作習慣先處理掉的鍵也要結束標示，否則刪字後錨點會超出組字區。
        if (strcmp(r.key,"ShiftLeft") && strcmp(r.key,"ShiftRight")) s->marking=false;
        if (edit && !*zc_pending(&s->comp).text) s->symbol_pending=false;
        break;
    }
    case ZC_VIEW: break;
    case ZC_ACCEPT_COMPLETION:
        if (!accept_completion(s,r.key,out)) return false;
        break;
    case ZC_COMMIT:
        if (*r.key ? !commit_shown(s,r.key,r.on,out) : !commit(s,true)) return false;
        break;
    case ZC_CANCEL: reset(s); break;
    case ZC_PAUSE:
        if (s->opt.rerank && s->paused!=r.on) s->dirty=true;
        s->paused = r.on;
        if (r.on && s->english && s->n) flush_latin(s,false);
        else if (r.on && s->english && *s->latin && !commit(s,false)) return false;
        break;
    case ZC_TOGGLE: case ZC_MODE:
        s->caps_english = false;
        if (r.action == ZC_MODE) s->caps = false;
        mode(s,r.action == ZC_TOGGLE ? !s->english : r.on,r.action==ZC_TOGGLE && r.restore);
        break;
    case ZC_CAPS_LOCK:
        if (!s->opt.caps_lock_english) { out->handled = false; break; }
        if (r.on == s->caps) break;
        if (r.on && !s->english) {
            if (!commit(s,true)) return false;
            mode(s,true,false);
            s->caps_english = true;
        } else if (!r.on && s->caps_english) {
            mode(s,false,false);
            s->caps_english = false;
        }
        s->caps = r.on;
        break;
    case ZC_UNHANDLED:
        out->handled=false;
        break;
    case ZC_FORGET: case ZC_UNLEARN:
        if (*r.key && !strchr(r.key,'\t') && !zc_personal_remove(s->model,r.key,r.action==ZC_FORGET,NULL)) return false;
        zc_undo_free(s->undo);
        s->undo=NULL;
        s->dirty=true;
        if (r.action==ZC_FORGET) {
            bool mixed=s->menu_kind==MIXED_MENU;
            if (s->menu_kind==ENGLISH_MENU || mixed) zc_close_menu(s);
            if (mixed && !mixed_menu(s)) return false;
            if (!zc_notice(s,out,"已撤銷與「%s」有關的學習",r.key)) return false;
        }
        break;
    case ZC_UNDO_LEARN:
        out->handled = zc_personal_restore(s->model,s->undo);
        zc_undo_free(s->undo);
        s->undo = NULL;
        if (s->opt.rerank) s->dirty=true;
        break;
    case ZC_CONTEXT:
        zc_confirm_document(s,r,composing(s));
        break;
    case ZC_PREDICT:
        if (!composing(s) && !s->options && !zc_predict(s)) return false;
        break;
    case ZC_SELECT:
        if (s->prediction_count && !s->options && !composing(s)) {
            if (r.index>=s->prediction_count) out->notices[out->notice_count++]="沒有這個候選";
            else if (!commit_prediction(s,r.index)) return false;
            zc_clear_predictions(s);
            break;
        }
        zc_clear_predictions(s);
        if (palette(s)) {
            size_t i=0;
            while (i<s->options && s->menu[i].id!=r.index) ++i;
            r.index=i;
        }
        if (r.index>=s->options) out->notices[out->notice_count++]="沒有這個候選";
        else if (candidate_preview(s) && (s->py_n || *zc_pending(&s->comp).text)) {
            // 只有選取預覽的當下才收下尚未打聲調的音節，套用先前畫面上的候選。
            if (s->py_n) {
                if (!close_pinyin(s,0,true,out)) return false;
                if (s->py_n) { zc_close_menu(s); break; }
            } else if (!finish_untoned(s)) return false;
            if (!refresh(s)) return false;
            option o=s->menu[r.index];
            if (o.at+o.length>s->n) { zc_close_menu(s); break; }
        }
        if (!choose(s,r.index)) return false;
        break;
    case ZC_CANDIDATES:
        if (*s->latin && s->english) {
            s->dismissed=false;
            zc_close_menu(s);
        } else if (open) {
            if (finish_untoned(s) && !refresh(s)) return false;
            if (zc_nine_pending(s->nine)) break;
            if (!open_menu(s,r.index)) return false;
        }
        break;
    case ZC_PAGE:
        if (s->options && r.index<=(s->options-1)/page_size(s))
            s->highlight=r.index*page_size(s);
        break;
    case ZC_DISPLAY:
        if (r.index && r.index<=10) s->display_columns=(unsigned)r.index;
        break;
    case ZC_CLOSE:
        if (s->english && *s->latin) s->dismissed=true;
        zc_close_menu(s);
        break;
    case ZC_ACCEPT:
        if (s->menu_kind==ENGLISH_MENU) {
            if (!choose(s,s->highlight)) return false;
        } else if (*s->latin && *s->suffix) strcpy(s->accepted,s->replacement);
        else if (s->suggestion) {
            if (!accept(s)) return false;
        } else out->handled=false;
        break;
    case ZC_MOVE:
        finish_untoned(s);
        flush_latin(s,false);
        if (!*zc_pending(&s->comp).text && !zc_nine_pending(s->nine)) {
            zc_close_menu(s);
            s->cursor=unit_start(s,r.index);
        }
        break;
    }
    if (r.action==ZC_MODE || r.action==ZC_TOGGLE || r.action==ZC_CAPS_LOCK ||
        (r.action==ZC_KEY && !out->handled)) zc_clear_document(s);
    if (r.private_input || s->paused) s->digit_left=false;
    else if (!out->handled && (r.action==ZC_KEY || r.action==ZC_BACKSPACE)) {
        const char *k=r.key;
        if (!strncmp(k,"KP",2)) k+=2;
        s->digit_left=r.action==ZC_KEY && *k>='0' && *k<='9' && !k[1];
    }
    // 倉頡與匯入的碼表一次送一個字，標點也直接送出。只有還沒打完的碼、等著符號鍵的 `、開著的選單和英文單字會留著。
    if (zc_by_char(s->opt.kind) && !s->py_n && !s->symbol_prefix && !s->options && composing(s) &&
        (!s->english || !*s->latin) && !commit(s,false)) return false;
    if (!composing(s)) zc_leave_document(s);
    if (*s->root_recalled.text) {
        bool ok=!s->commit || zc_root_recall(s,out);
        *s->root_recalled.text=0;
        if (!ok) return false;
    }
    if (s->palette_commit) {
        if (!refresh(s) || !render(s,&(zc_snapshot){0})) return false;
        if (!zc_output(s,false,NULL)) return false;
        reset(s);
    }
    if (s->commit && !private_input && !zc_space_commit(s)) return false;
    if (!composing(s)) zc_clear_verbatim(s);
    if (s->segment_dirty && !s->options && !zc_resegment(s)) return false;
    out->personal_changed |= s->palette_changed || s->root_changed;
    if (pending_number!=pending_number_tail(s)) s->dirty=true;
    // 混打英數還在暫存時也要跟送出時同字。只在開始輸入和刪光時重算。
    if (pending_latin!=(*s->latin!=0) && lone_toned(s)) s->dirty=true;
    if (!s->dirty && !s->opt.rerank && old_cursor!=s->cursor && !s->options && !zc_seg_active(s)) {
        for (size_t i=0; i<s->n; ++i)
            if (s->cells[i].source==ZC_MANUAL && s->cells[i].span) { s->dirty=true; break; }
    }
    if (!refresh(s) || !suggest(s)) return false;
    if (preview && out->handled && !preview_candidates(s)) return false;
    if (!render(s,out)) return false;
    if (r.action==ZC_PREDICT) zc_prediction_snapshot(s,out);
    if (!zc_mark_snapshot(s,out) || !zc_preedit_snapshot(s,out)) return false;
    if (!s->rewrite_offset) s->preview=false;
    out->suggestion = s->suggestion ? s->suggestion+s->suffix_offset : s->suffix;
    out->suggestion_right = *out->suggestion && hints_use_right(s);
    return true;
}
