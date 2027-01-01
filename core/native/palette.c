// 兩個選單共用固定 ID 與最近使用排序，個人片語則取自目前的自訂詞庫。
#include "session_internal.h"
#include "custom_internal.h"
#include "palette_catalog.h"
#include "scalar.h"
#include <math.h>

enum { TAB_COUNT=sizeof catalog/sizeof *catalog,
       RECENT=TAB_COUNT, PHRASE_TAB, COMMON_TAB, CUSTOM_TAB=100,
       EQUALS_ID=1<<20, PHRASE_ID=2<<20, SYMBOL_ID=3<<20, CUSTOM_ID=4<<20 };
static const char *const kinds[]={"emoji","kaomoji","phrases"};

// Shift＋' 開符號選單時的預設第一頁：原始定義的「；」打頭，後面是方向鍵符號。
// 反引號入口不列這一頁，照舊從「最近」或「標點」開。項目都在目錄裡，ID 照目錄。
// 與 core/symbols 的 Common 同一份清單，兩邊測試互相比對。
static const char *const common_items[]={"；","←","→","↑","↓","↖","↗","↘","↙"};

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

// symbols.txt：一行一個分類，「分類名: 項目 項目」，項目以半形空格（U+0020）分隔；
// 全形空白（U+3000）是文字的一部分，不切分，項目可以是含全形空白的慣用詞句。
// # 開頭的行是註解，空白行略過。分類順序就是分頁順序，項目順序就是選單順序。
// 檔案空白、只有註解，或任何一行格式不對（沒有冒號、沒有項目、分類名重複或與「最近」同名、
// 含控制字元、不是有效的 UTF-8、超過上限），整份不用，退回內建目錄。
// 分隔只認半形空格，不用 isspace：那會把全形空白也切掉。格式與 core/symbols.Parse 相同，
// 兩邊共用同一組測試案例。
enum { MAX_CUSTOM_TABS=64, MAX_CUSTOM_ITEMS=4096, MAX_CUSTOM_RUNES=128, MAX_CUSTOM_NAME=32 };

static void free_tabs(struct zc_symbol_tab *tabs, size_t count) {
    for (size_t i=0; i<count; ++i) {
        free(tabs[i].name);
        for (size_t j=0; j<tabs[i].count; ++j) free(tabs[i].items[j]);
        free(tabs[i].items);
    }
    free(tabs);
}

void zc_free_symbol_tabs(zc_session *s) {
    free_tabs(s->custom_tabs,s->custom_count);
    s->custom_tabs=NULL;
    s->custom_count=0;
    s->custom_loaded=false;
}

static char *dup_range(const char *begin, const char *end) {
    char *out=malloc((size_t)(end-begin)+1);
    if (out) { memcpy(out,begin,(size_t)(end-begin)); out[end-begin]=0; }
    return out;
}

static size_t rune_count(const char *begin, const char *end) {
    size_t n=0;
    for (const char *p=begin; p<end; ++p) if ((*p&0xc0)!=0x80) ++n;
    return n;
}

static bool has_control(const char *begin, const char *end) {
    for (const char *p=begin; p<end; ++p)
        if ((unsigned char)*p<0x20 || *p==0x7f) return true;
    return false;
}

// 解析成功回傳分頁陣列並寫入 count；格式不對或記憶體不足回傳 NULL（退回內建目錄）。
static struct zc_symbol_tab *parse_symbols(const char *data, size_t bytes, size_t *count) {
    *count=0;
    if (bytes>=3 && !memcmp(data,"\xef\xbb\xbf",3)) { data+=3; bytes-=3; } // BOM
    const char *end=data+bytes;
    for (const char *p=data; p<end;) { // 整份先驗 UTF-8，含 NUL 在內的控制字元之後逐項擋
        uint32_t ch;
        if (!zc_next_scalar(&p,end,&ch)) return NULL;
    }
    struct zc_symbol_tab *tabs=NULL;
    size_t used=0, total=0;
    const char *line=data;
    while (line<end) {
        const char *nl=memchr(line,'\n',(size_t)(end-line));
        const char *lend=nl ? nl : end;
        const char *next=nl ? nl+1 : end;
        if (lend>line && lend[-1]=='\r') --lend;
        const char *p=line;
        while (p<lend && *p==' ') ++p;
        if (p<lend && *p!='#') {
            // 冒號可以是半形「:」或全形「：」，取先出現的那個。
            const char *colon=NULL;
            size_t colon_bytes=0;
            for (const char *q=line; q<lend; ++q) {
                if (*q==':') { colon=q; colon_bytes=1; break; }
                if (lend-q>=3 && !memcmp(q,"\xef\xbc\x9a",3)) { colon=q; colon_bytes=3; break; }
            }
            if (!colon) goto bad;
            const char *name_begin=line, *name_end=colon;
            while (name_begin<name_end && *name_begin==' ') ++name_begin;
            while (name_end>name_begin && name_end[-1]==' ') --name_end;
            if (name_begin==name_end || rune_count(name_begin,name_end)>MAX_CUSTOM_NAME ||
                has_control(name_begin,name_end) ||
                ((size_t)(name_end-name_begin)==strlen("最近") && !memcmp(name_begin,"最近",strlen("最近"))))
                goto bad;
            for (size_t i=0; i<used; ++i)
                if (strlen(tabs[i].name)==(size_t)(name_end-name_begin) &&
                    !memcmp(tabs[i].name,name_begin,(size_t)(name_end-name_begin))) goto bad;
            if (used>=MAX_CUSTOM_TABS) goto bad;
            struct zc_symbol_tab *grown=realloc(tabs,(used+1)*sizeof *tabs);
            if (!grown) goto bad;
            tabs=grown;
            tabs[used]=(struct zc_symbol_tab){0};
            if (!(tabs[used].name=dup_range(name_begin,name_end))) goto bad;
            ++used; // 之後失敗時 free_tabs 一併清掉這一頁
            const char *item=colon+colon_bytes;
            while (item<lend) {
                while (item<lend && *item==' ') ++item;
                if (item>=lend) break;
                const char *item_end=item;
                while (item_end<lend && *item_end!=' ') ++item_end;
                if (rune_count(item,item_end)>MAX_CUSTOM_RUNES || has_control(item,item_end)) goto bad;
                if (++total>MAX_CUSTOM_ITEMS) goto bad;
                struct zc_symbol_tab *tab=&tabs[used-1];
                char **items=realloc(tab->items,(tab->count+1)*sizeof *items);
                if (!items) goto bad;
                tab->items=items;
                if (!(tab->items[tab->count]=dup_range(item,item_end))) goto bad;
                ++tab->count;
                item=item_end;
            }
            if (!tabs[used-1].count) goto bad;
        }
        line=next;
    }
    if (!used) goto bad;
    *count=used;
    return tabs;
bad:
    free_tabs(tabs,used);
    return NULL;
}

// 開符號選單時確認自訂檔：宿主的 stamp 沒變就用快取，改過檔下次開表生效，不必重啟。
// 檔案不存在、空白或格式壞掉都退回內建目錄（custom_tabs 為 NULL）。
static void load_custom(zc_session *s) {
    if (!s->opt.symbol_file) {
        zc_free_symbol_tabs(s);
        s->custom_loaded=true;
        return;
    }
    zc_symbol_file file=s->opt.symbol_file(s->opt.symbol_host);
    if (s->custom_loaded && file.present && file.stamp==s->custom_stamp) return;
    zc_free_symbol_tabs(s);
    s->custom_loaded=true;
    s->custom_stamp=file.stamp;
    if (!file.present || !file.data) return;
    s->custom_tabs=parse_symbols(file.data,file.bytes,&s->custom_count);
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
        // 只記內建目錄裡的符號：自訂檔的慣用詞句（電話、地址）不寫進個人資料。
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

// 分頁來源只有一套：symbols.txt 解析成功時用檔案的分類，否則用內建目錄。
// 兩個入口進同一張表，差別只在起點：反引號照舊從「最近」（有紀錄時）或第一頁開；
// Shift＋' 從第一頁開（內建目錄時是「常用」），且不列「最近」，原始定義優先的順序不被最近使用打亂。
static int tabs(const zc_session *s, bool symbols, bool shift, int *out) {
    int n=0;
    if (symbols) {
        if (!shift && !s->privacy && s->model->symbols.count) out[n++]=RECENT;
        if (s->custom_tabs) {
            for (size_t i=0; i<s->custom_count; ++i) out[n++]=CUSTOM_TAB+(int)i;
        } else {
            if (shift) out[n++]=COMMON_TAB;
            for (int i=FIRST_SYMBOL; i<TAB_COUNT; ++i) out[n++]=i;
        }
    } else {
        out[n++]=FACES;
        out[n++]=KAOMOJI;
        if (yyjson_arr_size(phrases(s))) out[n++]=PHRASE_TAB;
    }
    return n;
}

static int neighbor(const zc_session *s, int step) {
    int order[MAX_CUSTOM_TABS+2], n=tabs(s,s->menu_kind==SYMBOL_MENU,s->symbol_shift,order);
    int at=0;
    for (int i=0; i<n; ++i) if (order[i]==s->tab) at=i;
    return order[(at+n+step)%n];
}

static const char *name(const zc_session *s, int tab) {
    if (tab>=CUSTOM_TAB) return s->custom_tabs[tab-CUSTOM_TAB].name;
    return tab==RECENT ? "最近" : tab==PHRASE_TAB ? "我的片語" : tab==COMMON_TAB ? "常用" : catalog[tab].name;
}

bool zc_palette_title(zc_session *s, zc_snapshot *out) {
    bool symbols=s->menu_kind==SYMBOL_MENU;
    char *title=join(symbols ? name(s,s->tab) : "",symbols ? " · Tab → " : "Tab → ",name(s,neighbor(s,1)));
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
    if (tab==COMMON_TAB) {
        for (size_t i=0; i<sizeof common_items/sizeof *common_items; ++i) {
            int t;
            size_t j;
            if (!zc_palette_find(common_items[i],true,&t,&j)) return false;
            if (!add(s,common_items[i],base(t)+j,at,length)) return false;
        }
        return true;
    }
    if (tab>=CUSTOM_TAB) {
        size_t id=CUSTOM_ID;
        for (int i=CUSTOM_TAB; i<tab; ++i) id+=s->custom_tabs[i-CUSTOM_TAB].count;
        const struct zc_symbol_tab *custom=&s->custom_tabs[tab-CUSTOM_TAB];
        for (size_t i=0; i<custom->count; ++i) {
            const char *word=custom->items[i];
            if (!add(s,word,id+i,at,length)) return false;
            // 慣用詞句太長時顯示同片語截斷，選取插入完整內容。
            if (rune_count(word,word+strlen(word))>24) {
                option *o=s->menu+s->options-1;
                if (!(o->display=phrase_label(word))) return false;
            }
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

bool zc_open_palette(zc_session *s, bool symbols, bool shift, size_t at, size_t length) {
    if (symbols) load_custom(s);
    s->symbol_shift=symbols && shift;
    int order[MAX_CUSTOM_TABS+2], n=tabs(s,symbols,shift,order);
    int tab=order[0];
    if (!symbols && s->model->palette_tab)
        for (int i=0; i<n; ++i)
            if (!strcmp(kind(order[i]),s->model->palette_tab)) tab=order[i];
    return open_tab(s,tab,at,length);
}

// ↑ 在符號上開完整選單：自訂檔生效時只認自訂分類裡的項目，分頁跟著檔案走。
bool zc_open_symbol_at(zc_session *s, const char *word, size_t at, size_t length) {
    load_custom(s);
    s->symbol_shift=false;
    if (s->custom_tabs) {
        for (size_t t=0; t<s->custom_count; ++t)
            for (size_t i=0; i<s->custom_tabs[t].count; ++i)
                if (!strcmp(s->custom_tabs[t].items[i],word)) {
                    if (!open_tab(s,CUSTOM_TAB+(int)t,at,length)) return false;
                    s->highlight=i;
                    return true;
                }
        return true;
    }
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
