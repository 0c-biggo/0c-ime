#include "learned.h"
#include "store.h"
#include "repeat.h"

// 手選讀音的鍵是「詞面\t讀音」，可直接依整個鍵排序。
static int compare_reading(const void *a, const void *b) {
    return strcmp(((const zc_learned *)a)->word.surface,((const zc_learned *)b)->word.surface);
}

bool zc_learned_list(const zc_personal *p, zc_learned **out, size_t *count) {
    const blob *order=get(p,ORDER,"");
    size_t capacity=p->fields[READINGS].used;
    for (size_t i=0; order && i<order->n; i+=strlen(order->data+i)+1) ++capacity;
    zc_learned *rows=calloc(capacity+1,sizeof(*rows));
    if (!rows) return false;
    size_t n=0;
    for (size_t i=0; order && i<order->n; i+=strlen(order->data+i)+1) {
        const char *w=order->data+i;
        const blob *reading=get(p,PHRASES,w);
        if (!reading) continue;
        rows[n++]=(zc_learned){.word=text(w),.reading=str(reading),.phrase=true,.uses=integer(get(p,SEEN,w))};
    }
    size_t phrases=n;
    for (node *x=p->fields[READINGS].head; x; x=x->next) {
        const char *tab=strchr(x->key,'\t');
        if (!tab) continue;
        const char *second=x->key+1;
        while (second<tab && (*second&0xc0)==0x80) ++second;
        if (second>=tab) continue;
        zc_entry w={.surface=x->key,.bytes=(size_t)(tab-x->key)};
        if (integer(wordval(p,TOMBS,w))) continue;
        const blob *reading=wordval(p,PHRASES,w);
        if (reading && !strcmp(str(reading),tab+1)) {
            size_t k=0;
            while (k<phrases && !zc_same(rows[k].word,w)) ++k;
            if (k<phrases) continue;
        }
        rows[n++]=(zc_learned){.word=w,.reading=tab+1};
    }
    qsort(rows+phrases,n-phrases,sizeof(*rows),compare_reading);
    for (size_t i=0; i<n; ++i) rows[i].custom=zc_custom_has(p->custom,rows[i].word);
    *out=rows;
    *count=n;
    return true;
}

static int compare_string(const void *a, const void *b) {
    return strcmp(*(const char *const *)a,*(const char *const *)b);
}

bool zc_forgotten_list(const zc_personal *p, const char ***out, size_t *count) {
    size_t n=0;
    const char **words=calloc(p->fields[TOMBS].used+1,sizeof(*words));
    if (!words) return false;
    for (node *x=p->fields[TOMBS].head; x; x=x->next)
        if (integer(x->v)) words[n++]=x->key;
    qsort(words,n,sizeof(*words),compare_string);
    // 英文同時有原寫法和小寫鍵時，不重複顯示小寫鍵。
    bool *hidden=calloc(n+1,sizeof(*hidden));
    if (!hidden) { free(words); return false; }
    for (node *x=p->fields[TOMBS].head; x; x=x->next) {
        char key[49];
        if (!english(x->key,key) || !strcmp(key,x->key)) continue;
        const char *lower=key;
        const char **hit=bsearch(&lower,words,n,sizeof(*words),compare_string);
        if (hit) hidden[hit-words]=true;
    }
    size_t used=0;
    for (size_t i=0; i<n; ++i) if (!hidden[i]) words[used++]=words[i];
    free(hidden);
    *out=words;
    *count=used;
    return true;
}

// 勾選多個詞時以共用的前綴樹比對，每張學習表只走一遍。
// 每條邊以（父節點、位元組）查找，槽位編號就是子節點。單詞不配置索引。
typedef struct { size_t parent; unsigned char byte; bool end; } edge;
typedef struct { edge *edges; size_t capacity; const char *single; } word_set;

static size_t slot(const word_set *set, size_t parent, unsigned char byte) {
    size_t i=(parent*16777619u+byte)%set->capacity;
    while (set->edges[i].byte && (set->edges[i].parent!=parent || set->edges[i].byte!=byte))
        i=(i+1)%set->capacity;
    return i;
}

static bool index_words(word_set *set, const char *const *words, size_t count, bool fold) {
    if (!fold && count==1) { set->single=words[0]; return true; }
    size_t bytes=0;
    for (size_t i=0; i<count; ++i) {
        size_t len=strlen(words[i]);
        if (len>(SIZE_MAX-1)/2-bytes) return false;
        bytes+=len;
    }
    set->capacity=bytes*2+1;
    set->edges=calloc(set->capacity,sizeof(edge));
    if (!set->edges) return false;
    for (size_t i=0; i<count; ++i) {
        char key[49];
        const char *s=words[i];
        if (fold && english(s,key)) s=key;
        size_t parent=0;
        for (; *s; ++s) {
            size_t k=slot(set,parent,(unsigned char)*s);
            edge *e=set->edges+k;
            e->parent=parent;
            e->byte=(unsigned char)*s;
            if (!s[1]) e->end=true;
            parent=k+1;
        }
    }
    return true;
}

// 複合鍵只查第一欄或左右詞各自查，不能把分隔符當成詞的一部分。
typedef enum { CONTAINS, EXACT, LEFT, PAIR } match_mode;

static bool set_matches(const word_set *set, const char *s, match_mode mode) {
    if (set->single && mode==EXACT) return !strcmp(s,set->single);
    if (set->single && mode==CONTAINS) return strstr(s,set->single)!=NULL;
    for (; *s; ++s) {
        if (mode==LEFT && *s=='\t') break;
        if (set->single) {
            if (*s!=*set->single) continue;
            const char *p=s, *w=set->single;
            while (*w && *p!='\t' && *p==*w) { ++p; ++w; }
            if (!*w) return true;
            continue;
        }
        size_t parent=0;
        for (const char *p=s; *p; ++p) {
            if ((mode==LEFT || mode==PAIR) && *p=='\t') break;
            size_t k=slot(set,parent,(unsigned char)*p);
            const edge *e=set->edges+k;
            if (!e->byte) break;
            if (e->end && (mode!=EXACT || !p[1])) return true;
            parent=k+1;
        }
        if (mode==EXACT) break;
    }
    return false;
}

static void drop_uni(zc_personal *p, const char *w) {
    double count = number(get(p,UNI,w));
    if (count) addnum(p,TOTAL,"",-count);
    drop(p,UNI,w);
    drop(p,UNI_RD,w);
    drop(p,USES,w);
}

static bool remove_word(zc_personal *p, const char *w, bool forget) {
    char key[49];
    if (english(w,key)) {
        drop(p,ENGLISH,key);
        if (forget) setint(p,TOMBS,key,1);
    }
    const char *variants[] = {"她","妳"}, *neutral[] = {"他","你"};
    for (size_t i = 0; i < 2; ++i) {
        for (const char *at = strstr(w,variants[i]); at; at = strstr(at+3,variants[i])) {
            char *other = join(w,"","");
            if (!other) return false;
            memcpy(other+(at-w),neutral[i],3);
            if (strlen(w) == 3 || zc_lex_has(p->lex,text(other))) drop(p,PRONOUNS,neutral[i]);
            free(other);
        }
    }
    if (forget) setint(p,TOMBS,w,1);
    return !p->failed;
}

static bool filter_list(zc_personal *p, field f, const char *key, const word_set *set) {
    const blob *b=get(p,f,key);
    if (!b || !b->n) return true;
    size_t n=0;
    char *buf=NULL;
    for (size_t i=0; i<b->n;) {
        const char *s=b->data+i;
        size_t bytes=strlen(s)+1;
        if (f==ORDER ? !get(p,PHRASES,s) : set_matches(set,s,EXACT)) {
            if (!buf) {
                buf=malloc(b->n);
                if (!buf) return false;
                memcpy(buf,b->data,i);
                n=i;
            }
        } else if (buf) {
            memcpy(buf+n,s,bytes);
            n+=bytes;
        }
        i+=bytes;
    }
    bool ok=!buf || putval(p,f,key,buf,n);
    free(buf);
    return ok;
}

static bool remove_all(zc_personal *p, const word_set *set, const char *const *words, size_t count, bool forget) {
    for (size_t i=0; i<count; ++i) if (!remove_word(p,words[i],forget)) return false;
    for (node *x = p->fields[CORRECTIONS].head; x; x = x->next) {
        if (!x->v) continue;
        const correction *c = (const correction *)x->v->data;
        const char *left = x->v->data+sizeof(*c)+strlen(x->key)+1;
        const char *right = left+strlen(left)+1;
        if (set_matches(set,c->word,CONTAINS) || set_matches(set,left,CONTAINS) || set_matches(set,right,CONTAINS)) drop(p,CORRECTIONS,x->key);
    }
    for (node *x = p->fields[PAIR_EV].head; x; x = x->next) {
        if (!x->v || !set_matches(set,x->key,PAIR)) continue;
        drop(p,PAIR_EV,x->key);
        drop(p,WORD_EV,strchr(x->key,'\t')+1);
    }
    for (node *x = p->fields[BI].head; x; x = x->next) {
        if (!x->v || !set_matches(set,x->key,PAIR)) continue;
        const char *tab = strchr(x->key,'\t');
        size_t len = (size_t)(tab-x->key);
        char *left = malloc(len+1);
        if (!left) return false;
        memcpy(left,x->key,len);
        left[len] = 0;
        addnum(p,CTX,left,-number(x->v));
        free(left);
        drop(p,BI,x->key);
        drop(p,BI_RD,x->key);
    }
    for (size_t i=0; i<count; ++i) drop_uni(p,words[i]);
    for (node *x = p->fields[PICKED].head; x; x = x->next)
        if (!filter_list(p,PICKED,x->key,set)) return false;
    const field remove[] = {WORD_EV,READINGS,CONFIRMED,SEEN,PHRASES,ZHUYIN_KEYS};
    for (size_t i = 0; i < sizeof(remove)/sizeof(*remove); ++i) {
        field f = remove[i];
        for (node *x = p->fields[f].head; x; x = x->next) {
            if (!x->v) continue;
            if (f == ZHUYIN_KEYS) {
                char *joined = join(x->key,"","");
                if (!joined) return false;
                char *tab = strchr(joined,'\t');
                if (tab) memmove(tab,tab+1,strlen(tab+1)+1);
                if (set_matches(set,joined,CONTAINS)) drop(p,f,x->key);
                free(joined);
                continue;
            }
            if (!set_matches(set,x->key,f==READINGS || f==CONFIRMED ? LEFT : CONTAINS)) continue;
            if (f == PHRASES) drop_uni(p,x->key);
            drop(p,f,x->key);
        }
    }
    return !p->failed && filter_list(p,ORDER,"",set);
}

bool zc_unlearn(zc_personal *p, const char *w, bool forget) {
    return remove_all(p,&(word_set){.single=w},&w,1,forget);
}

bool zc_learning_edit(zc_personal *p, zc_learning_op op, const char *const *words, size_t count, zc_undo **undo) {
    if (!p || p->writing || !words || !count || (unsigned)op>ZC_ALLOW_LEARNED) return false;
    for (size_t i=0; i<count; ++i) if (!words[i] || !*words[i]) return false;
    word_set set={0};
    if (!index_words(&set,words,count,op==ZC_ALLOW_LEARNED)) return false;
    p->writing=true;
    if (op==ZC_ALLOW_LEARNED) {
        for (node *x=p->fields[TOMBS].head; x; x=x->next) {
            char key[49];
            if (set_matches(&set,english(x->key,key) ? key : x->key,EXACT)) drop(p,TOMBS,x->key);
        }
    } else if (!remove_all(p,&set,words,count,op==ZC_BLOCK_LEARNED)) p->failed=true;
    free(set.edges);
    return finish(p,p->serial,undo);
}
