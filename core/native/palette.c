// 兩個選單共用固定 ID 與最近使用排序，個人片語則取自目前的自訂詞庫。
#include "session_internal.h"
#include "custom_internal.h"
#include "palette_catalog.h"
#include "scalar.h"
#include <math.h>

enum { TAB_COUNT=sizeof catalog/sizeof *catalog,
       RECENT=TAB_COUNT, PHRASE_TAB, EQUALS_ID=1<<20, PHRASE_ID=2<<20, SYMBOL_ID=3<<20 };
static const char *const kinds[]={"emoji","kaomoji","phrases"};

static size_t base(int tab) {
    size_t id=tab<FIRST_SYMBOL ? 0 : SYMBOL_ID;
    for (int i=tab<FIRST_SYMBOL ? 0 : FIRST_SYMBOL; i<tab; ++i) id+=catalog[i].count;
    return id;
}

const char *zc_palette_find(const char *word, bool symbols, int *tab, size_t *index) {
    for (int t=symbols ? FIRST_SYMBOL : FACES; t<(symbols ? TAB_COUNT : FIRST_SYMBOL); ++t)
        for (size_t i=0; i<catalog[t].count; ++i)
            if (!strcmp(catalog[t].items[i],word)) {
                if (tab) *tab=t;
                if (index) *index=i;
                return catalog[t].items[i];
            }
    return NULL;
}

static double decayed_score(recent_item x, int64_t now) {
    if (!x.at || now<=x.at) return x.score;
    return x.score*exp2(-((double)now-(double)x.at)/(14*86400));
}

// core/emoji.Rank。新項目從最後一位往前，分數超過前一名的 1.5 倍才交換。
static void remember(recent_list *list, const char *word, int64_t now, size_t limit) {
    recent_item *a=list->items;
    size_t pos=list->count, weakest=0;
    for (size_t i=0; i<list->count; ++i) {
        if (!a[i].at && now>0) a[i].at=now;
        if (a[i].word==word) pos=i;
        if (decayed_score(a[i],now)<=decayed_score(a[weakest],now)) weakest=i;
    }
    if (pos==list->count) {
        if (pos==limit) {
            --pos;
            memmove(a+weakest,a+weakest+1,(pos-weakest)*sizeof *a);
        } else ++list->count;
        a[pos]=(recent_item){.word=word};
    }
    a[pos]=(recent_item){word,decayed_score(a[pos],now)+1,now};
    for (size_t i=1; i<list->count; ++i) {
        recent_item x=a[i];
        size_t j=i;
        while (j && decayed_score(x,now)>1.5*decayed_score(a[j-1],now)) {
            a[j]=a[j-1];
            --j;
        }
        a[j]=x;
    }
}

static const char *kind(int tab) {
    return kinds[tab==PHRASE_TAB ? 2 : tab];
}

bool zc_phrase_tab(const zc_session *s) { return s->tab==PHRASE_TAB; }

void zc_remember_palette(zc_session *s, const char *word) {
    if (s->paused || s->privacy || s->local_blocked || s->opt.no_learning || s->opt.kind!=ZC_KIND_ZHUYIN) return;
    zc_personal *p=s->model;
    if (s->menu_kind==SYMBOL_MENU) {
        const char *item=zc_palette_find(word,true,NULL,NULL);
        if (!item) return;
        remember(&p->symbols,item,p->wall_time,SYMBOL_LIMIT);
    } else {
        if (!strcmp(word,"=")) return;
        if (s->tab!=PHRASE_TAB) {
            const char *item=zc_palette_find(word,false,NULL,NULL);
            if (!item) return;
            remember(&p->emoji,item,p->wall_time,EMOJI_LIMIT);
        }
        p->palette_tab=kind(s->tab);
    }
    s->palette_changed=true;
}

static json *phrases(const zc_session *s) {
    const zc_custom *v=s->model->custom;
    return s->opt.vocab_keys && v ? yyjson_obj_get(yyjson_doc_get_root(v->doc),"phrases") : NULL;
}

static int tabs(const zc_session *s, bool symbols, int *out) {
    int n=0;
    if (symbols) {
        if (!s->privacy && s->model->symbols.count) out[n++]=RECENT;
        for (int i=FIRST_SYMBOL; i<TAB_COUNT; ++i) out[n++]=i;
    } else {
        out[n++]=FACES;
        out[n++]=KAOMOJI;
        if (yyjson_arr_size(phrases(s))) out[n++]=PHRASE_TAB;
    }
    return n;
}

static int neighbor(const zc_session *s, int step) {
    int order[TAB_COUNT], n=tabs(s,s->menu_kind==SYMBOL_MENU,order);
    int at=0;
    for (int i=0; i<n; ++i) if (order[i]==s->tab) at=i;
    return order[(at+n+step)%n];
}

static const char *name(int tab) {
    return tab==RECENT ? "最近" : tab==PHRASE_TAB ? "我的片語" : catalog[tab].name;
}

bool zc_palette_title(zc_session *s, zc_snapshot *out) {
    bool symbols=s->menu_kind==SYMBOL_MENU;
    char *title=join(symbols ? name(s->tab) : "",symbols ? " · Tab → " : "Tab → ",name(neighbor(s,1)));
    if (!title) return false;
    free(s->title);
    out->title=s->title=title;
    if (!symbols) out->kind=kind(s->tab);
    return true;
}

static char *phrase_label(const char *word) {
    char buf[4*24+1], *p=buf, *last=buf;
    const char *end=word+strlen(word);
    for (size_t i=0; word<end; ++i) {
        if (i==24) { strcpy(last,"…"); p=last+strlen(last); break; }
        last=p;
        const char *begin=word;
        uint32_t ch;
        if (!zc_next_scalar(&word,end,&ch)) return NULL;
        if (ch=='\n' || ch=='\r') {
            if (ch=='\r' && *word=='\n') ++word;
            memcpy(p,"⏎",3);
            p+=3;
        } else if (ch=='\t') *p++=' ';
        else { memcpy(p,begin,word-begin); p+=word-begin; }
    }
    *p=0;
    return join(buf,"","");
}

static bool add(zc_session *s, const char *word, size_t id, size_t at, size_t length) {
    if (!zc_offer(s,text(word),at,length,true)) return false;
    s->menu[s->options-1].id=id;
    return true;
}

static bool open_tab(zc_session *s, int tab, size_t at, size_t length) {
    s->tab=tab;
    s->menu_kind=tab<FIRST_SYMBOL || tab==PHRASE_TAB ? PALETTE_MENU : SYMBOL_MENU;
    if (tab==PHRASE_TAB) {
        size_t i,n;
        json *v;
        yyjson_arr_foreach(phrases(s),i,n,v) {
            const char *word=yyjson_get_str(yyjson_obj_get(v,"text"));
            uint64_t id=yyjson_get_uint(yyjson_obj_get(v,"id"));
            if (!word || id>SIZE_MAX-PHRASE_ID) continue;
            if (!add(s,word,PHRASE_ID+(size_t)id,at,length)) return false;
            option *o=s->menu+s->options-1;
            if (!(o->display=phrase_label(word))) return false;
        }
        return true;
    }
    if (tab==FACES && !s->opt.hide_equals && !add(s,"=",EQUALS_ID,at,length)) return false;
    size_t recent[EMOJI_LIMIT], used=0;
    if (tab==RECENT || tab<FIRST_SYMBOL) {
        const recent_list *list=tab==RECENT ? &s->model->symbols : &s->model->emoji;
        for (size_t i=0; i<list->count; ++i) {
            int t;
            size_t j;
            const char *w=zc_palette_find(list->items[i].word,tab==RECENT,&t,&j);
            if (!w || (tab!=RECENT && tab!=t)) continue;
            if (!add(s,w,base(t)+j,at,length)) return false;
            if (tab==RECENT && s->options==s->opt.candidate_page_size) break;
            recent[used++]=j;
        }
        if (tab==RECENT) return true;
    }
    for (size_t i=0; i<catalog[tab].count; ++i) {
        size_t j=0;
        while (j<used && recent[j]!=i) ++j;
        if (j==used && !add(s,catalog[tab].items[i],base(tab)+i,at,length)) return false;
    }
    return true;
}

bool zc_open_palette(zc_session *s, bool symbols, size_t at, size_t length) {
    int order[TAB_COUNT], n=tabs(s,symbols,order);
    int tab=order[0];
    if (!symbols && s->model->palette_tab)
        for (int i=0; i<n; ++i)
            if (!strcmp(kind(order[i]),s->model->palette_tab)) tab=order[i];
    return open_tab(s,tab,at,length);
}

bool zc_open_symbol_at(zc_session *s, const char *word, size_t at, size_t length) {
    int tab;
    size_t i;
    if (!zc_palette_find(word,true,&tab,&i)) return true;
    if (!open_tab(s,tab,at,length)) return false;
    s->highlight=i;
    return true;
}

bool zc_cycle_palette(zc_session *s, int step) {
    int tab=neighbor(s,step);
    size_t at=s->menu[0].at, length=s->menu[0].length;
    zc_close_menu(s);
    return open_tab(s,tab,at,length);
}

bool zc_close_private_palette(const zc_session *s) {
    return s->menu_kind==PALETTE_MENU || (s->menu_kind==SYMBOL_MENU && s->tab==RECENT);
}
