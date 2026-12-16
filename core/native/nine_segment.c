#include "session_internal.h"
#include "scalar.h"

static bool open_at(const zc_session *s, size_t p) {
    return p<s->n && s->cells[p].seg.count && !s->cells[p].seg.fixed;
}

bool zc_seg_active(const zc_session *s) {
    if (s->opt.nine_segment && s->nine)
        for (size_t i=0; i<s->n; ++i) if (s->cells[i].seg.count) return true;
    return false;
}

bool zc_seg_open(const zc_session *s) {
    return s->cursor && open_at(s,s->cursor-1) && s->cells[s->cursor-1].seg.anchor<0;
}

// 重切前後用鍵數保存游標。其他音節和字面文字各佔一格。
static size_t coord(const zc_session *s, size_t end) {
    size_t pos=0;
    for (size_t i=0; i<end; ++i) pos+=s->cells[i].seg.count ? s->cells[i].seg.count : 1;
    return pos;
}

static void restore_cursor(zc_session *s, size_t pos) {
    size_t i=0;
    for (size_t k=0; i<s->n && k<pos; ++i)
        k+=s->cells[i].seg.count ? s->cells[i].seg.count : 1;
    s->cursor=i;
}

static int tone(int t) { return t>0 ? t : 0; }

static zc_nine_choices complete(const zc_session *s, const zc_group *keys, size_t w, int anchor) {
    return zc_spell(s->nine,keys,w,tone(anchor),false,false);
}

static bool partial(const cell *c) {
    return !c->seg.fixed && strlen(c->reading.text)/3>c->seg.count;
}

static void sync_rows(zc_session *s) {
    for (size_t i=0; i<s->n; ++i) {
        cell *c=s->cells+i;
        zc_nine_span *n=&c->seg;
        if (!n->count) continue;
        c->untoned=n->anchor<=0;
        if (n->fixed) {
            c->nine=(zc_nine_choices){.count=1,.complete=1,.items={c->reading}};
            continue;
        }
        bool tail=n->anchor<0 && !open_at(s,i+1);
        c->nine=zc_spell(s->nine,n->keys,n->count,tone(n->anchor),false,tail);
        if (!tail && !c->nine.count) c->nine=zc_spell(s->nine,n->keys,n->count,tone(n->anchor),false,true);
        size_t j=0;
        while (j<c->nine.count && strcmp(c->reading.text,c->nine.items[j].text)) ++j;
        if (j==c->nine.count) c->reading=c->nine.items[0];
    }
}

bool zc_seg_key(zc_session *s, zc_group key) {
    zc_close_menu(s);
    bool join=zc_seg_open(s);
    if (join) {
        zc_nine_span *n=&s->cells[s->cursor-1].seg;
        if (n->count<3) {
            n->keys[n->count++]=key;
            s->dirty=s->segment_dirty=true;
            return true;
        }
    }
    // 超過三鍵先暫放一格，joined 讓無法解碼時仍能識別原本正在續打的音節。
    zc_insert_cell(s,(cell){.seg={.keys={key},.count=1,.anchor=-1,.joined=join}});
    return true;
}

bool zc_seg_anchor(zc_session *s, int t) {
    if (!zc_seg_open(s)) return false;
    size_t a=s->cursor-1;
    while (a && open_at(s,a-1) && s->cells[a-1].seg.anchor<0) --a;
    // 每個音節最長三鍵，保留最近三鍵和四個邊界的可達性。
    zc_group keys[3];
    bool ok[4]={true};
    size_t count=0;
    for (size_t i=a; i<s->cursor; ++i) {
        zc_nine_span *n=&s->cells[i].seg;
        for (size_t j=0; j<n->count; ++j) {
            if (count>=3) memmove(keys,keys+1,2*sizeof(*keys));
            keys[count<3 ? count : 2]=n->keys[j];
            ++count;
            size_t len=count<3 ? count : 3;
            ok[count%4]=false;
            for (size_t w=1; w<=len; ++w) {
                if (ok[(count-w)%4] && complete(s,keys+len-w,w,0).count) {
                    ok[count%4]=true;
                    break;
                }
            }
        }
    }
    if (!ok[count%4]) return false;
    s->cells[s->cursor-1].seg.anchor=(int8_t)t;
    s->dirty=s->segment_dirty=true;
    zc_close_menu(s);
    return true;
}

bool zc_seg_backspace(zc_session *s) {
    if (!s->cursor) return false;
    size_t at=s->cursor-1;
    zc_nine_span *n=&s->cells[at].seg;
    if (!n->count) return false;
    zc_unlock_reading(s,at);
    n->fixed=false;
    if (n->anchor>=0) n->anchor=-1;
    else if (!--n->count) zc_erase_cell(s,at);
    return true;
}

bool zc_seg_clear(zc_session *s) {
    if (!s->opt.nine_segment) return false;
    size_t before=s->n;
    for (size_t i=s->n; i>0; --i) if (open_at(s,i-1)) zc_erase_cell(s,i-1);
    return before!=s->n;
}

// unit 將音節位置換算成圖上的位置。只展開要重切的範圍，讓左右文沿用畫面上的讀音。
typedef struct {
    size_t *unit, *next;
    zc_group *keys;
    int8_t *stop; // -2 無限制，-1 游標，其餘為聲調鍵
    uint8_t *whole;
    zc_reading_row *rows;
    const uint8_t **widths;
    zc_entry *locks;
    zc_hypothesis *items;
    uint8_t *spans;
} graph;

static void release(graph *g) {
    free(g->unit);
    free(g->next);
    free(g->keys);
    free(g->stop);
    free(g->whole);
    free(g->rows);
    free(g->widths);
    free(g->locks);
    free(g->items);
    free(g->spans);
}

static void add_arcs(graph *g, size_t pos, size_t width, zc_nine_choices list, int t) {
    zc_reading_row *r=g->rows+pos;
    size_t base=(size_t)(r->items-g->items);
    for (size_t i=0; i<list.count; ++i) {
        zc_hypothesis h[ZC_MAX_READINGS];
        size_t n=zc_expand(ZC_STANDARD,list.items[i],t<=0,0,h);
        memcpy(g->items+base+r->count,h,n*sizeof(*h));
        memset(g->spans+base+r->count,(int)width,n);
        r->count+=n;
    }
}

static bool build(zc_session *s, graph *g, size_t a, size_t b, size_t from, size_t to, bool selection) {
    g->unit=calloc(b-a+1,sizeof(size_t));
    if (!g->unit) return false;
    for (size_t i=a; i<b; ++i) {
        bool expand=from<=i && i<to && open_at(s,i);
        g->unit[i-a+1]=g->unit[i-a]+(expand ? s->cells[i].seg.count : 1);
    }
    size_t n=g->unit[b-a];
    enum { stride=3*2*ZC_NINE_MAX*5 };
    if (n>SIZE_MAX/stride) return false;
    g->next=calloc(n,sizeof(size_t));
    g->keys=calloc(n,sizeof(zc_group));
    g->stop=malloc(n+1);
    g->whole=calloc(n,1);
    g->rows=calloc(n,sizeof(*g->rows));
    g->widths=calloc(n,sizeof(*g->widths));
    g->locks=calloc(n,sizeof(*g->locks));
    g->items=calloc(n*stride,sizeof(*g->items));
    g->spans=malloc(n*stride);
    if (!g->next || !g->keys || !g->stop || !g->whole || !g->rows ||
        !g->widths || !g->locks || !g->items || !g->spans) return false;
    memset(g->stop,-2,n+1);
    zc_layout_rows(s,a,b,selection ? from : 0,selection ? to : 0,0,false);
    for (size_t p=a; p<b;) {
        size_t u=g->unit[p-a];
        cell *c=s->cells+p;
        if (p<from || p>=to || !open_at(s,p)) {
            g->rows[u]=s->rows[p];
            g->locks[u]=text(c->fixed);
            g->locks[u].length=(uint8_t)c->span;
            ++p;
            continue;
        }
        size_t q=p;
        while (q<to && open_at(s,q)) {
            zc_nine_span *seg=&s->cells[q].seg;
            memcpy(g->keys+g->unit[q-a],seg->keys,seg->count*sizeof(zc_group));
            ++q;
            if (seg->anchor>=0) g->stop[g->unit[q-a]]=seg->anchor;
            else if (!selection && q==s->cursor && open_at(s,q)) g->stop[g->unit[q-a]]=-1;
        }
        size_t end=g->unit[q-a];
        // 聲調鍵以前若恰好是一個完整音節，保留整個音節。選字範圍切到一半時不套用。
        bool clipped=p>a && open_at(s,p-1) && s->cells[p-1].seg.anchor<0;
        size_t start=u;
        for (size_t j=u+1; j<=end; ++j) {
            if (g->stop[j]==-2) continue;
            if (!clipped && g->stop[j]>=0 && j-start<=3 &&
                complete(s,g->keys+start,j-start,g->stop[j]).count)
                memset(g->whole+start,(int)(j-start),j-start);
            clipped=false;
            start=j;
        }
        for (size_t k=u; k<end; ++k) {
            g->rows[k]=(zc_reading_row){g->items+k*stride,0,true,false,{0}};
            g->widths[k]=g->spans+k*stride;
            for (size_t w=1; w<=3 && k+w<=end; ++w) {
                if (w>1 && g->stop[k+w-1]!=-2) break;
                if (g->whole[k] && w!=g->whole[k]) continue;
                int t=g->stop[k+w];
                bool tail=selection && k+w==end && t==-2 && !open_at(s,q);
                zc_nine_choices list=zc_spell(s->nine,g->keys+k,w,tone(t),false,tail);
                if (!list.count && w==1) list=zc_spell(s->nine,g->keys+k,1,0,false,true);
                if (w==1 && list.complete<list.count) g->rows[k].abbreviated=true;
                add_arcs(g,k,w,list,t);
            }
        }
        p=q;
    }
    return true;
}

// 整句沒有詞典路徑時，各格先保留原切點。無法成音的格子才從左取最長合法拼法。
static void local_cuts(const zc_session *s, graph *g, size_t a, size_t b) {
    for (size_t p=a; p<b;) {
        size_t q=p+1;
        while (q<b && s->cells[q].seg.joined) ++q;
        size_t u=g->unit[p-a], end=g->unit[q-a];
        bool tail=!open_at(s,q) && g->stop[end]<0;
        if (end-u<=3 && (end-u==1 || zc_spell(s->nine,g->keys+u,end-u,tone(g->stop[end]),false,tail).count)) {
            g->next[u]=end;
        } else while (u<end) {
            size_t w=end-u>3 ? 3 : end-u;
            while (w>1 && !complete(s,g->keys+u,w,0).count) --w;
            g->next[u]=u+w;
            u+=w;
        }
        p=q;
    }
    for (size_t u=0; u<g->unit[b-a]; u=g->next[u]) {
        if (!g->whole[u]) continue;
        g->next[u]=u+g->whole[u];
        for (size_t j=u+1; j<g->next[u]; ++j) g->next[j]=0;
    }
}

static cell make_cell(const zc_group *keys, size_t n, int anchor, const zc_syllable *fixed) {
    cell c={.seg={.count=(uint8_t)n,.anchor=anchor<0 ? -1 : (int8_t)anchor,.fixed=fixed!=NULL}};
    memcpy(c.seg.keys,keys,n*sizeof(*keys));
    if (fixed) {
        c.reading=*fixed;
        if (anchor<=0) c.reading.text[strlen(c.reading.text)/3*3]=0;
    }
    return c;
}

static void replace(zc_session *s, size_t p, size_t q, const cell *cells, size_t count) {
    while (q>p) zc_erase_cell(s,--q);
    s->cursor=p;
    for (size_t i=0; i<count; ++i) zc_insert_cell(s,cells[i]);
}

// 圖上每個起點的 next 是下一個音節邊界。由右往左換掉切法改變的範圍。
static void apply(zc_session *s, graph *g, size_t a, size_t from, size_t to,
                  const zc_syllable *fixed, size_t count) {
    size_t q=to;
    while (q>from) {
        if (!open_at(s,q-1)) { --q; if (fixed) --count; continue; }
        size_t p=q-1;
        while (p>from && open_at(s,p-1)) --p;
        size_t u=g->unit[p-a], end=g->unit[q-a], old=p;
        if (!fixed) {
            while (old<q && g->next[u]==g->unit[old-a+1]) {
                s->cells[old++].seg.joined=false;
                u=g->next[u];
            }
        }
        size_t stop=q;
        if (!fixed) {
            while (stop>old && g->next[g->unit[stop-1-a]]==end) {
                s->cells[--stop].seg.joined=false;
                end=g->unit[stop-a];
            }
        }
        size_t n=0;
        for (size_t k=u; k<end; k=g->next[k]) ++n;
        if (fixed) count-=n;
        if (n) {
            replace(s,old,stop,NULL,0);
            for (size_t j=0; u<end; ++j) {
                size_t next=g->next[u];
                zc_insert_cell(s,make_cell(g->keys+u,next-u,g->stop[next],fixed ? fixed+count+j : NULL));
                u=next;
            }
        }
        q=p;
    }
}

bool zc_resegment(zc_session *s) {
    s->segment_dirty=false;
    if (!zc_seg_active(s)) return true;
    size_t cursor=coord(s,s->cursor);
    for (size_t i=0; i<s->n; ++i) {
        cell *c=s->cells+i;
        if (!open_at(s,i) || !*c->fixed) continue;
        c->seg.fixed=true;
        if (*c->locked_reading.text) c->reading=c->locked_reading;
        if (c->seg.anchor<=0) c->reading.text[strlen(c->reading.text)/3*3]=0;
    }
    sync_rows(s);
    for (size_t b=s->n; b;) {
        if (*s->cells[b-1].literal) { --b; continue; }
        size_t a=b;
        bool run=false;
        while (a && !*s->cells[a-1].literal) run|=open_at(s,--a);
        if (run) {
            graph g={0};
            if (!build(s,&g,a,b,a,b,false)) { release(&g); return false; }
            s->d->locks=g.locks;
            zc_document_scoring(s,a);
            zc_decode_status st=zc_graph_cuts(s->d,g.rows,g.widths,3,g.unit[b-a],g.next);
            s->d->locks=NULL;
            s->d->document_weight=0;
            if (st==ZC_NO_PATH) local_cuts(s,&g,a,b);
            else if (st!=ZC_DECODE_OK) { release(&g); return false; }
            apply(s,&g,a,a,b,NULL,0);
            release(&g);
        }
        b=a;
    }
    restore_cursor(s,cursor);
    sync_rows(s);
    s->segment_dirty=false;
    return true;
}

static zc_nine_readings options(const zc_session *s, size_t at) {
    const cell *c=s->cells+at;
    zc_group keys[3];
    size_t n=0;
    int anchor=-1;
    for (size_t i=at; n<3 && anchor<0 && (i==at || open_at(s,i)); ++i) {
        const zc_nine_span *seg=&s->cells[i].seg;
        for (size_t j=0; j<seg->count && n<3; ++j) {
            keys[n++]=seg->keys[j];
            if (j+1==seg->count) anchor=seg->anchor;
        }
    }
    zc_nine_readings result={.at=at};
    for (size_t j=0; j<=n; ++j) {
        if (j==c->seg.count) continue;
        size_t w=j ? j : c->seg.count;
        zc_nine_choices list=complete(s,keys,w,w==n ? anchor : 0);
        for (size_t k=0; k<list.count; ++k) {
            size_t i=result.count++;
            result.keys[i]=(uint8_t)w;
            result.readings[i]=list.items[k];
            if (!result.current && !strcmp(c->reading.text,list.items[k].text)) result.current=i;
        }
    }
    return result;
}

bool zc_seg_fix(zc_session *s, size_t at, const char *word, size_t length) {
    if (at>=s->n || !s->cells[at].seg.count) return false;
    cell *c=s->cells+at;
    if (!length) length=c->seg.count;
    if (length==c->seg.count && partial(c) && strlen(word)==3*length) {
        zc_syllable y={0};
        strcpy(y.text,word);
        const char *p=word;
        zc_group keys[3]={0};
        size_t i=0;
        while (i<length && zc_legal_prefix(&y)) {
            uint32_t r;
            if (!zc_next_scalar(&p,word+length*3,&r)) break;
            zc_group *k=c->seg.keys+i;
            size_t j=0;
            while (j<k->count && k->symbols[j]!=r) ++j;
            if (j==k->count) break;
            keys[i++]=(zc_group){{(uint16_t)r},1};
        }
        if (i==length) {
            memcpy(c->seg.keys,keys,sizeof(keys));
            zc_close_menu(s);
            s->dirty=s->segment_dirty=true;
            return true;
        }
    }
    zc_nine_readings list=options(s,at);
    size_t i=0;
    while (i<list.count && (list.keys[i]!=length || strcmp(list.readings[i].text,word))) ++i;
    if (i==list.count) return false;
    size_t cursor=coord(s,s->cursor), q=at, total=0;
    zc_group keys[5];
    int anchor=-1;
    while (total<length) {
        zc_nine_span *seg=&s->cells[q++].seg;
        memcpy(keys+total,seg->keys,seg->count*sizeof(*keys));
        total+=seg->count;
        anchor=seg->anchor;
    }
    cell cells[2]={make_cell(keys,length,total==length ? anchor : -1,list.readings+i)};
    if (total>length) cells[1]=make_cell(keys+length,total-length,anchor,NULL);
    replace(s,at,q,cells,total>length ? 2 : 1);
    restore_cursor(s,cursor);
    zc_close_menu(s);
    return true;
}

void zc_seg_snapshot(const zc_session *s, zc_snapshot *out) {
    size_t key=0;
    bool first=true;
    for (size_t i=0; i<s->n; ++i) {
        const cell *c=s->cells+i;
        const zc_nine_span *n=&c->seg;
        if (!n->count) continue;
        zc_nine_segment seg={i,key,n->count,c->reading,n->anchor>=0,n->fixed,partial(c)};
        zc_nine_choices prefix={0};
        if (seg.partial) {
            prefix=zc_spell(s->nine,n->keys,n->count,0,true,false);
            if (prefix.count) seg.reading=prefix.items[0];
        }
        if (first && !n->fixed) {
            first=false;
            if (seg.partial) {
                out->nine=(zc_nine_readings){.at=i,.pending=true,.count=prefix.count};
                memcpy(out->nine.readings,prefix.items,prefix.count*sizeof(*prefix.items));
                memset(out->nine.keys,n->count,prefix.count);
            } else out->nine=options(s,i);
            out->nine.key=key;
        }
        s->segments[out->nine_count++]=seg;
        key+=n->count;
    }
    out->nine_segments=s->segments;
}

bool zc_seg_touches(const zc_session *s, size_t at, size_t len) {
    if (!s->opt.nine_segment || at>s->n || len>s->n-at) return false;
    for (size_t i=at; i<at+len; ++i) if (open_at(s,i)) return true;
    return false;
}

zc_decode_status zc_seg_candidates(zc_session *s, size_t a, size_t b, size_t at, size_t len,
                                    zc_candidates *list) {
    graph g={0};
    zc_decode_status st=ZC_DECODE_NO_MEMORY;
    if (build(s,&g,a,b,at,at+len,true)) {
        size_t n=g.unit[b-a];
        zc_decoder *d=s->d;
        st=zc_graph_begin(d,g.rows,g.widths,3,n);
        if (st==ZC_DECODE_OK) {
            for (size_t p=a; p<b; ++p) g.locks[g.unit[p-a]]=s->locks[p];
            d->locks=g.locks;
            d->local_count=0;
            st=zc_candidates_in_context(d,d->primary,n,NULL,8,g.unit[at-a],g.unit[at+len-a],list);
            d->locks=NULL;
            zc_graph_end(d);
        }
    }
    release(&g);
    return st;
}

static bool window(zc_session *s, size_t at, size_t len, graph *g, size_t *start, size_t *end) {
    size_t a=at,b=at+len;
    while (a && !*s->cells[a-1].literal) --a;
    while (b<s->n && !*s->cells[b].literal) ++b;
    if (!build(s,g,a,b,at,at+len,true)) return false;
    *start=g->unit[at-a];
    *end=g->unit[at+len-a];
    return true;
}

bool zc_seg_find(zc_session *s, size_t at, size_t len, const char *word, zc_entry *match) {
    graph g={0};
    size_t start,end;
    zc_decoder *d=s->d;
    if (!window(s,at,len,&g,&start,&end) ||
        zc_graph_begin(d,g.rows,g.widths,3,end)!=ZC_DECODE_OK) {
        release(&g);
        return false;
    }
    zc_walk w;
    zc_walk_init(&w,d,start,end);
    matches it;
    while (zc_walk_next(&w,d,d->primary,&it)) {
        if (w.pos[w.depth]!=end) continue;
        zc_entry e;
        while (zc_next(d,&it,&e))
            if (!e.correction && zc_same(e,text(word)) && (!match->length || e.prw>match->prw)) *match=e;
    }
    zc_graph_end(d);
    release(&g);
    return true;
}

// 選單保留完整讀音。選取時直接比對鍵圖，詞庫在選單開啟後更新仍能接受原選項。
static bool trace(graph *g, size_t u, size_t end, const zc_syllable *r, size_t n) {
    if (!n || u>=end) return !n && u==end;
    for (size_t j=0; j<g->rows[u].count; ++j) {
        if (strcmp(r->text,g->rows[u].items[j].reading.text)) continue;
        size_t next=u+(g->widths[u] ? g->widths[u][j] : 1);
        if (trace(g,next,end,r+1,n-1)) {
            g->next[u]=next;
            return true;
        }
    }
    return false;
}

bool zc_seg_select(zc_session *s, size_t at, size_t len, const zc_syllable *readings, size_t n) {
    graph g={0};
    size_t start,end;
    bool ok=window(s,at,len,&g,&start,&end) && trace(&g,start,end,readings,n);
    if (ok) {
        size_t cursor=coord(s,s->cursor);
        size_t a=at;
        while (a && !*s->cells[a-1].literal) --a;
        apply(s,&g,a,at,at+len,readings,n);
        restore_cursor(s,cursor);
        sync_rows(s);
    }
    release(&g);
    return ok;
}
