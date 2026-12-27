#include "store.h"
#include "search.h"
#include "repeat.h"
#include <math.h>

static size_t chars(const char *s) {
    size_t n = 0;
    for (; *s; ++s) n += (*s & 0xc0) != 0x80;
    return n;
}

static bool manual(segment g) { return g.source == ZC_MANUAL || g.source == ZC_COMPLETION; }

static void key_for(char *out, const zc_syllable *s, size_t start, size_t end) {
    *out = 0;
    for (size_t i = start; i < end; ++i) {
        if (i != start) *out++ = ' ';
        strcpy(out,s[i].text);
        out += strlen(out);
    }
}

#define KEY_SIZE ((MAX_CORRECTION+2)*sizeof(zc_syllable))
void zc_context_key(char *out, const zc_syllable *s, size_t n, size_t i, size_t j) {
    key_for(out,s,i,j);
    strcat(out,"\t");
    if (i && zc_legal(s+i-1)) strcat(out,s[i-1].text);
    strcat(out,"\t");
    if (j < n && zc_legal(s+j)) strcat(out,s[j].text);
}

static double decay(int64_t now, int64_t updated) {
    return now <= updated ? 1 : exp2(-(double)(now-updated)/(30*DAY));
}

bool zc_has_untoned(const zc_decoder *d, size_t n) {
    if (d->lattice) for (size_t i=0; i<n; ++i) if (d->lattice[i].untoned) return true;
    return false;
}

static bool compatible(const zc_reading_row *r, const char *key, size_t bytes) {
    if (!r) return !bytes;
    const char *y=r->items[0].reading.text;
    size_t len=strlen(y);
    if (r->untoned) {
        len=len/3*3;
        bytes=bytes/3*3;
    }
    return bytes==len && !memcmp(y,key,len);
}

// 更正鍵為「詞庫讀音、左鄰、右鄰」。三者只有省調的位置可以忽略聲調。
size_t zc_match_correction(const zc_decoder *d, const char *key, size_t at, size_t n) {
    size_t i=at;
    const zc_reading_row *lat=d->lattice;
    for (;;) {
        size_t bytes=strcspn(key," \t");
        if (i==n || i-at==MAX_CORRECTION || !compatible(lat+i,key,bytes)) return 0;
        ++i;
        key+=bytes;
        if (*key=='\t') break;
        if (*key!=' ') return 0;
        ++key;
    }
    const char *left=key+1, *sep=strchr(left,'\t');
    if (!sep || !compatible(at ? lat+at-1 : NULL,left,sep-left) ||
        !compatible(i<n ? lat+i : NULL,sep+1,strlen(sep+1))) return 0;
    return i-at;
}

static void prefer(const zc_personal *p, const blob *v, size_t i, size_t n, row *rows) {
    const correction *c=(const correction *)v->data;
    const char *key=v->data+sizeof(*c);
    if (zc_personal_forgotten(p,c->word) || chars(c->word)!=n) return;
    double cost=8*decay(p->now,c->updated)/n;
    for (size_t k=0; k<n; ++k) {
        choice *a=&rows[i+k].picked;
        if (!a->key || c->serial>a->serial || (c->serial==a->serial && strcmp(key,a->key)>0))
            *a=(choice){zc_slice(text(c->word),k,k+1),key,c->serial,cost};
    }
}

// 先依左右鄰音決定各位置的最新手選，之後分詞不同也不會重複扣分。
void zc_choices(const zc_decoder *d, const zc_syllable *s, size_t n, row *rows) {
    const zc_personal *p=d->probe ? NULL : d->personal;
    for (size_t i=0; i<n; ++i) rows[i].picked=(choice){0};
    if (!p || (!p->fields[CORRECTIONS].used && !d->local_count)) return;
    if (zc_has_untoned(d,n)) {
        for (node *x=p->fields[CORRECTIONS].head; x; x=x->next) {
            for (size_t i=0; i<n; ++i) {
                size_t len=zc_match_correction(d,x->key,i,n);
                if (len) prefer(p,x->v,i,len,rows);
            }
        }
        return;
    }
    for (size_t i=0; i<n; ++i) {
        for (size_t j=i+1; j<=n && j-i<=MAX_CORRECTION; ++j) {
            if (!zc_legal(s+j-1)) break;
            char key[KEY_SIZE];
            zc_context_key(key,s,n,i,j);
            // 同鍵以最後一處手選為準。即使停止學習，也不退回已存更正。
            const zc_local_pick *pick=NULL;
            for (size_t k=d->local_count; k>0; --k) {
                const zc_local_pick *item=d->local+k-1;
                if (item->length!=j-i || strcmp(item->key,key)) continue;
                pick=item;
                break;
            }
            if (!pick) {
                const blob *v=get(p,CORRECTIONS,key);
                if (v) prefer(p,v,i,j-i,rows);
                continue;
            }
            if (pick->forgotten) continue;
            for (size_t pos=i; pos<j; ++pos) {
                choice *a=&rows[pos].picked;
                if (a->key && a->serial==UINT64_MAX && strcmp(pick->key,a->key)<0) continue;
                *a=(choice){zc_slice(text(pick->word),pos-i,pos-i+1),pick->key,UINT64_MAX,8.0/(j-i)};
            }
        }
    }
}

double zc_penalty(const row *rows, size_t start, size_t len, zc_entry e) {
    double penalty = 0;
    for (size_t i = 0; i < len; ++i) {
        const choice *a = &rows[start+i].picked;
        if (!a->cost) continue;
        zc_entry actual = zc_slice(e,i,i+1);
        if (zc_same(a->character,actual)) continue;
        // 門牌的數字提示不分「零」與「〇」，讓原本的詞頻決定。手選有 key，仍分別記住。
        if (!a->key && zc_same(a->character,text("零")) && zc_same(actual,text("〇"))) continue;
        penalty += a->cost;
    }
    return penalty;
}

static bool contest(zc_personal *p, const zc_syllable *s, size_t n, segment g, bool force) {
    bool contested = false;
    size_t begin = g.start >= MAX_CORRECTION ? g.start-MAX_CORRECTION+1 : 0;
    for (size_t i = begin; i < g.end; ++i) {
        for (size_t j = i+1; j <= n && j-i <= MAX_CORRECTION; ++j) {
            if (!zc_legal(s+j-1)) break;
            if (j <= g.start) continue;
            char k[KEY_SIZE];
            zc_context_key(k,s,n,i,j);
            const blob *v = get(p,CORRECTIONS,k);
            if (!v) continue;
            const correction *old = (const correction *)v->data;
            if (zc_personal_forgotten(p,old->word) || chars(old->word) != j-i) continue;
            size_t a = i > g.start ? i : g.start, b = j < g.end ? j : g.end;
            if (zc_same(zc_slice(text(old->word),a-i,b-i),zc_slice(g.e,a-g.start,b-g.start))) continue;
            if (force || decay(p->now,old->updated) < 0.5) {
                contested |= force;
                drop(p,CORRECTIONS,k);
                continue;
            }
            contested = true;
            evidence u = decayed(old->usage,p->now);
            if (fmax(u.recent,u.lasting) < 1.125) drop(p,CORRECTIONS,k);
            else {
                correction *copy = malloc(v->n);
                if (!copy) { p->failed = true; return true; }
                memcpy(copy,old,v->n);
                u.recent = fmax(0,u.recent-0.75);
                u.lasting = fmax(0,u.lasting-0.75);
                copy->usage = u;
                putval(p,CORRECTIONS,k,copy,v->n);
                free(copy);
            }
        }
    }
    return contested;
}

static bool correct(zc_personal *p, const zc_syllable *s, size_t n, segment g,
                    const segment *path, size_t count) {
    if (g.source == ZC_SKIP || g.blocked) return true;
    char rk[UINT8_MAX*sizeof(zc_syllable)];
    key_for(rk,s,g.start,g.end);
    size_t len = g.end-g.start;
    bool pick = g.source == ZC_MANUAL && len <= MAX_CORRECTION &&
                strlen(g.word) <= 4*MAX_CORRECTION && chars(g.word) == len;
    for (size_t i = g.start; pick && i < g.end; ++i) pick = zc_legal(s+i);
    if (!confirm_pick(p,g.word,rk,s+g.start,len,pick)) return false;
    if (!pick || contest(p,s,n,g,false)) return true;
    const char *left = "", *right = "";
    for (size_t i = 0; i < count; ++i) {
        segment x = path[i];
        if (x.source == ZC_SKIP && x.e.index==SIZE_MAX) continue;
        if (x.start < g.start && x.end >= g.start) left = x.word;
        if (x.start <= g.end && x.end > g.end) right = x.word;
    }
    char key[KEY_SIZE];
    zc_context_key(key,s,n,g.start,g.end);
    const blob *v = get(p,CORRECTIONS,key);
    const correction *old = v ? (const correction *)v->data : NULL;
    size_t bytes = sizeof(correction)+strlen(key)+strlen(left)+strlen(right)+3;
    correction *c = calloc(1,bytes);
    if (!c) return false;
    if (old && !strcmp(old->word,g.word)) c->usage = old->usage;
    c->usage = accumulated(c->usage,p->now,0.75);
    c->updated = p->now;
    c->serial = ++p->serial;
    strcpy(c->word,g.word);
    char *tail = (char *)(c+1);
    strcpy(tail,key);
    tail += strlen(key)+1;
    strcpy(tail,left);
    strcpy(tail+strlen(left)+1,right);
    bool ok = putval(p,CORRECTIONS,key,c,bytes);
    free(c);
    return ok;
}

static void trim_corrections(zc_personal *p) {
    size_t count = p->fields[CORRECTIONS].used;
    if (count <= 2048) return;
    for (node *x = p->fields[CORRECTIONS].head; x; x = x->next) count -= !x->v;
    while (count > 2048 && !p->failed) {
        node *first = NULL;
        uint64_t serial = UINT64_MAX;
        for (node *x = p->fields[CORRECTIONS].head; x; x = x->next) {
            if (!x->v) continue;
            uint64_t id = ((const correction *)x->v->data)->serial;
            if (!first || id < serial || (id == serial && strcmp(x->key,first->key) < 0)) {
                first = x;
                serial = id;
            }
        }
        drop(p,CORRECTIONS,first->key);
        --count;
    }
}

static const char *left_of(const segment *path, size_t i) {
    return i && path[i-1].end == path[i].start ? path[i-1].word : "<s>";
}

static bool see(zc_personal *p, const zc_syllable *s, segment *path, size_t i, double weight) {
    segment a = path[i-1], b = path[i];
    if (a.end != b.start || b.end-a.start > MAX_PHRASE || a.e.bytes+b.e.bytes > 4*MAX_PHRASE) return true;
    char word[4*MAX_PHRASE+1], rk[MAX_PHRASE*sizeof(zc_syllable)];
    strcpy(word,a.word);
    strcat(word,b.word);
    if (chars(word) > MAX_PHRASE) return true;
    uint64_t seen = integer(get(p,SEEN,word));
    if (!manual(b) && !seen) return true;
    for (node *x = p->fields[TOMBS].head; x; x = x->next)
        if (x->v && strstr(word,x->key)) return true;
    key_for(rk,s,a.start,b.end);
    if (!setint(p,SEEN,word,++seen) || !observe(p,left_of(path,i-1),word,weight,false)) return false;
    if (seen < 2 || get(p,PHRASES,word) || zc_lex_has(p->lex,text(word)) ||
        zc_custom_has(p->custom,text(word))) return true;
    return putval(p,PHRASES,word,rk,strlen(rk)+1) && append_unique(p,ORDER,"",word) &&
           addnum(p,UNI,word,(double)seen) && addnum(p,TOTAL,"",(double)seen) &&
           addnum(p,USES,word,(double)seen);
}

static bool submit(zc_personal *p, zc_syllable *s, size_t n, segment *path, const zc_commit *ev) {
    size_t count = ev->count;
    for (size_t i = 0; i < ev->rejected_count; ++i) {
        zc_selection r = ev->rejected[i];
        zc_entry e;
        if (!zc_lex_entry(p->lex,r.index,&e) || !e.correction ||
            r.start > n || e.length > n-r.start) return false;
        char rk[UINT8_MAX*sizeof(zc_syllable)];
        if (!reading_key(p,e.index,rk)) return false;
        char *key = malloc(e.bytes+strlen(rk)+2);
        if (!key) return false;
        memcpy(key,e.surface,e.bytes);
        key[e.bytes] = '\t';
        strcpy(key+e.bytes+1,rk);
        setint(p,REJECTS,key,integer(get(p,REJECTS,key))+1);
        free(key);
        for (size_t j = 0; j < count+ev->selected_count; ++j)
            if (path[j].start < r.start+e.length && path[j].end > r.start) path[j].blocked = true;
    }
    for (size_t i = 0; i < count+ev->selected_count; ++i)
        if (!correct(p,s,n,path[i],path,count)) return false;
    trim_corrections(p);
    if (!learn_pronouns(p,path,count)) return false;
    for (size_t i = count; i < count+ev->selected_count; ++i) {
        segment g = path[i];
        if (g.blocked) continue;
        char rk[UINT8_MAX*sizeof(zc_syllable)];
        key_for(rk,s,g.start,g.end);
        if (!manual_pick(p,g.word,rk,g.end-g.start)) return false;
    }
    // 先依已晉升的詞合併分段，再做一般計數。跳過的區間必須切斷詞對。
    size_t used = 0;
    for (size_t i = 0; i < count; ++i) {
        segment g = path[i];
        if (g.source == ZC_SKIP || g.blocked) continue;
        if (used && path[used-1].end == g.start && g.end-path[used-1].start <= MAX_PHRASE) {
            segment *prev = path+used-1;
            size_t bytes = prev->e.bytes+g.e.bytes;
            if (bytes <= 4*MAX_PHRASE) {
                char joined[4*MAX_PHRASE+1];
                strcpy(joined,prev->word);
                strcat(joined,g.word);
                const blob *rk = get(p,PHRASES,joined);
                if (rk) {
                    strcat(prev->word,g.word);
                    prev->end = g.end;
                    prev->e = text(prev->word);
                    prev->e.length = (uint8_t)(prev->end-prev->start);
                    prev->e.index = SIZE_MAX;
                    if (prev->source == ZC_MANUAL || g.source == ZC_MANUAL) prev->source = ZC_MANUAL;
                    else if (g.source == ZC_COMPLETION) prev->source = ZC_COMPLETION;
                    continue;
                }
            }
        }
        path[used++] = g;
    }
    for (size_t i = 0; i < used; ++i) {
        segment g = path[i];
        char rk[UINT8_MAX*sizeof(zc_syllable)];
        key_for(rk,s,g.start,g.end);
        if (manual(g) && !manual_pick(p,g.word,rk,g.end-g.start)) return false;
        if (zc_personal_forgotten(p,g.word)) continue;
        const char *left = left_of(path,i);
        double weight = g.source == ZC_COMPLETION ? 0.5 : 0.25;
        if (!observe(p,left,g.word,weight,true) || !note_reading(p,left,g.word,g.e,rk,weight)) return false;
        if (i && manual(g) && !see(p,s,path,i,weight)) return false;
    }
    for (size_t i = 1; i < used; ++i)
        if (!manual(path[i]) && !see(p,s,path,i,0.25)) return false;
    return true;
}

bool zc_personal_commit(zc_personal *p, const zc_commit *ev, zc_undo **undo) {
    return zc_commit_resolved(p,ev,NULL,undo);
}

bool zc_commit_resolved(zc_personal *p, const zc_commit *ev, const zc_entry *manual, zc_undo **undo) {
    if (undo) *undo = NULL;
    if (!p || !ev || (!ev->path && ev->count) || (!ev->selected && ev->selected_count) ||
        (!ev->rejected && ev->rejected_count) || ev->count > SIZE_MAX/sizeof(segment) ||
        ev->selected_count > SIZE_MAX/sizeof(segment)-ev->count ||
        ev->rejected_count > SIZE_MAX/sizeof(zc_selection)) return false;
    size_t total = ev->count+ev->selected_count;
    if (!total) return !ev->rejected_count;
    segment *path = calloc(total,sizeof(*path));
    if (!path) return false;
    bool ok = false;
    size_t n = 0, bytes = 0;
    for (size_t i = 0; i < total; ++i) {
        segment *g = path+i;
        bool sub = i >= ev->count;
        size_t index = sub ? ev->selected[i-ev->count].index : ev->path[i].index;
        g->source = sub ? ZC_MANUAL : ev->path[i].source;
        if (g->source==ZC_SUGGESTED) {
            g->source=ZC_MANUAL;
            g->suggested=true;
        }
        if ((unsigned)g->source > ZC_SKIP) goto done;
        if (index==SIZE_MAX && !sub && g->source==ZC_MANUAL && manual) {
            g->e=manual[i];
            if (!g->e.surface || !g->e.length || g->e.index!=SIZE_MAX || !ev->context ||
                n>ev->context_len || g->e.length>ev->context_len-n ||
                chars(g->e.surface)!=g->e.length) goto done;
            for (size_t j=0; j<g->e.length; ++j)
                if (!zc_legal(ev->context+n+j)) goto done;
        } else if (!entry_at(p,index,&g->e)) {
            if (g->source != ZC_SKIP) goto done;
            g->e = (zc_entry){.surface="",.length=1,.index=SIZE_MAX};
        }
        if (bytes > SIZE_MAX-17-g->e.bytes || n > SIZE_MAX-g->e.length) goto done;
        if (memchr(g->e.surface,'\t',g->e.bytes) || memchr(g->e.surface,0,g->e.bytes)) goto done;
        bytes += g->e.bytes+17;
        g->start = sub ? ev->selected[i-ev->count].start : n;
        if (sub && (g->start > n || g->e.length > n-g->start)) goto done;
        g->end = g->start+g->e.length;
        if (!sub) n = g->end;
    }
    if (n > SIZE_MAX/sizeof(zc_syllable) || (ev->context && ev->context_len!=n)) goto done;
    char *buf = malloc(bytes);
    zc_syllable *s = calloc(n,sizeof(*s));
    if (buf && s) {
        char *w = buf;
        for (size_t i = 0; i < total; ++i) {
            segment *g = path+i;
            g->word = w;
            memcpy(w,g->e.surface,g->e.bytes);
            w[g->e.bytes] = 0;
            w += g->e.bytes+17;
            // 外層詞無法還原讀音時，只補回明確手選涵蓋的部分。
            if (g->e.index!=SIZE_MAX)
                for (size_t j=0; j<g->e.length; ++j)
                    if (!*s[g->start+j].text) zc_personal_reading(p,g->e.index,j,s+g->start+j);
        }
        if (ev->context) {
            for (size_t i=0; i<n; ++i)
                if (zc_legal(ev->context+i)) s[i]=ev->context[i];
        }
        uint64_t serial = p->serial;
        p->writing = true;
        if (!submit(p,s,n,path,ev)) p->failed = true;
        ok = finish(p,serial,undo);
    }
    free(s);
    free(buf);
done:
    free(path);
    return ok;
}

bool zc_personal_learn(zc_personal *p, const zc_observation *path, size_t n) {
    return zc_personal_commit(p,&(zc_commit){.path=path,.count=n},NULL);
}

bool zc_personal_forgotten(const zc_personal *p, const char *w) {
    return w && integer(get(p,TOMBS,w)) != 0;
}

bool zc_personal_relearn(zc_personal *p, const char *w, zc_undo **undo) {
    if (undo) *undo = NULL;
    if (!p || !w || !*w) return false;
    bool found = get(p,TOMBS,w) != NULL;
    p->writing = true;
    drop(p,TOMBS,w);
    char key[49], other[49];
    if (english(w,key)) {
        for (node *x = p->fields[TOMBS].head; x; x = x->next)
            if (english(x->key,other) && !strcmp(key,other)) {
                found = true;
                drop(p,TOMBS,x->key);
            }
    }
    return finish(p,p->serial,undo) && found;
}

bool zc_personal_remove(zc_personal *p, const char *w, bool forget, zc_undo **undo) {
    if (undo) *undo = NULL;
    if (!p || !w || !*w || strchr(w,'\t')) return false;
    p->writing = true;
    if (!zc_unlearn(p,w,forget)) p->failed = true;
    return finish(p,p->serial,undo);
}

// 新增自訂詞時，先看這組讀音是否已經手選過其他詞。
static bool chose_other(const zc_personal *p, zc_entry word, const char *key) {
    for (node *x=p->fields[READINGS].head; x; x=x->next) {
        const char *tab=strchr(x->key,'\t');
        if (!x->v || !tab || strcmp(tab+1,key)) continue;
        if (!zc_same(word,(zc_entry){.surface=x->key,.bytes=(size_t)(tab-x->key)})) return true;
    }
    return false;
}

// 用系統詞庫找曾整段提交過的其他寫法。每段都要有詞頻，且與前段有詞對紀錄。
// 只保留各位置可到達的末詞及「仍與新詞相符／已不同」，不列舉全部切法。
static bool committed_other(zc_personal *p, zc_entry word, const zc_syllable *s, size_t n) {
    if (!p->fields[UNI].used) return false;
    enum { SAME=1, DIFFERENT=2 };
    typedef struct { zc_entry entry; unsigned paths; } ending;
    typedef struct { size_t count,cap; ending *items; } row_ends;
    row_ends ends[ZC_CUSTOM_LENGTH+1]={0};
    bool found=false;
    for (size_t i=0; i<n; ++i) {
        if (i && !ends[i].count) continue;
        for (size_t j=i+1; j<=n && j-i<=zc_lex_longest(p->lex); ++j) {
            zc_range r=zc_lex_find(p->lex,s+i,j-i,false);
            for (size_t k=r.begin; k<r.end; ++k) {
                zc_entry e;
                if (!zc_lex_entry(p->lex,k,&e) || number(wordval(p,UNI,e))<=0) continue;
                unsigned paths=i ? 0 : SAME;
                for (size_t a=0; a<ends[i].count; ++a) {
                    ending prev=ends[i].items[a];
                    if (number(lookup(p,BI,prev.entry,e))>0) paths|=prev.paths;
                }
                if (!paths) continue;
                if (!zc_same(e,zc_slice(word,i,j))) paths=DIFFERENT;
                if (j==n) {
                    if (paths&DIFFERENT) { found=true; goto done; }
                    continue;
                }
                row_ends *row=ends+j;
                ending *more=zc_grow(row->items,&row->cap,row->count+1,sizeof(*more));
                if (!more) { p->failed=true; goto done; }
                row->items=more;
                more[row->count++]=(ending){e,paths};
            }
        }
    }
done:
    for (size_t i=1; i<n; ++i) free(ends[i].items);
    return found;
}

bool zc_learn_custom(zc_personal *p, const char *word, const char *key, zc_syllable *s, size_t n) {
    if (!n || n>ZC_CUSTOM_LENGTH) return false;
    char buf[4*ZC_CUSTOM_LENGTH+1];
    if (strlen(word)>=sizeof(buf)) return false;
    strcpy(buf,word);
    zc_entry e={.surface=buf,.bytes=strlen(buf),.length=(uint8_t)n,.index=SIZE_MAX,.prw=1};
    segment g={.word=buf,.e=e,.end=n,.source=ZC_MANUAL};
    if (!contest(p,s,n,g,true) && !chose_other(p,e,key) && !committed_other(p,e,s,n)) return !p->failed;
    return submit(p,s,n,&g,&(zc_commit){.count=1});
}
