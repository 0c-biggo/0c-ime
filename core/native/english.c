#include "english.h"
#include "binfmt.h"
#include "store.h"
#include <math.h>

enum { SILENT=1, DISPLAY=4, CORPUS=8, WIDTH=49, LIMIT=32 };

// 詞條已按字母排列。先序排列的子樹佔連續位置，end 直接跳到下一個兄弟。
// word、best 用 1 起算的詞序號，0 表示沒有詞。
typedef struct {
    uint32_t end, word, best;
    char letter;
} branch;

struct zc_english {
    bool ranked;
    size_t count;
    const uint8_t **words;
    branch *nodes;
};

static char lower(char c) { return c >= 'A' && c <= 'Z' ? c+32 : c; }
static char upper(char c) { return c >= 'a' && c <= 'z' ? c-32 : c; }
static bool letter(char c) { return c >= 'a' && c <= 'z'; }

static double weight(const uint8_t *w) {
    _Static_assert(sizeof(double)==8,"0cEN requires binary64");
    const uint8_t *p = w+1+*w;
    uint64_t bits = u32(p) | ((uint64_t)u32(p+4)<<32);
    double value;
    memcpy(&value,&bits,sizeof value);
    return value;
}

static unsigned flags(const uint8_t *w) { return w[9+*w]; }

size_t zc_english_count(const zc_english *d) { return d ? d->count : 0; }

void zc_english_free(zc_english *d) {
    if (!d) return;
    free(d->nodes);
    free(d->words);
    free(d);
}

zc_english *zc_english_open(const void *bytes, size_t size) {
    const uint8_t *p = bytes;
    if (!p || size < 10 || size > (16u<<20) || memcmp(p,"0cEN\0",5) || (p[5]!=1 && p[5]!=2)) return NULL;
    const uint8_t *end = p+size;
    size_t count = u32(p+6);
    if (count > 200000 || count*11 > size-10 || (!count && p[5]==2)) return NULL;
    zc_english *d = calloc(1,sizeof(*d));
    if (!d) return NULL;
    d->ranked = p[5]==2;
    d->count = count;
    p += 10;
    d->words = calloc(count+1,sizeof(*d->words));
    if (!d->words) goto fail;
    size_t nodes = 1;
    for (size_t i = 1; i <= count; ++i) {
        if (p == end || !*p || *p >= WIDTH || end-p < 10+*p) goto fail;
        size_t n = *p;
        unsigned f = flags(p);
        if (f > (d->ranked ? 15u : 1u) || !(weight(p)>0) || !isfinite(weight(p))) goto fail;
        for (size_t j = 1; j <= n; ++j)
            if (!letter(p[j]) && !(d->ranked && p[j]=='\'' && j>1 && j<n && p[j-1]!='\'')) goto fail;
        size_t same = 0;
        if (i>1) {
            const uint8_t *prev = d->words[i-1];
            while (same < n && same < *prev && p[1+same]==prev[1+same]) ++same;
            if (same==n || (same < *prev && p[1+same]<prev[1+same])) goto fail;
        }
        nodes += n-same;
        d->words[i] = p;
        p += n+10;
        if (f & DISPLAY) {
            const uint8_t *key = d->words[i]+1;
            if ((size_t)(end-p)<n || !memcmp(p,key,n)) goto fail;
            for (size_t j=0; j<n; ++j) if (lower(p[j])!=key[j]) goto fail;
            p += n;
        }
    }
    if (p!=end) goto fail;
    d->nodes = calloc(nodes,sizeof(branch));
    if (!d->nodes) goto fail;
    uint32_t stack[WIDTH] = {0}, used = 1;
    size_t depth = 0;
    for (uint32_t i=1; i<=count; ++i) {
        const uint8_t *w = d->words[i];
        size_t shared = 0;
        while (shared<depth && shared<*w && d->nodes[stack[shared+1]].letter==w[shared+1]) ++shared;
        while (depth>shared) d->nodes[stack[depth--]].end = used;
        for (size_t j=1; j<=*w; ++j) {
            if (j>shared) {
                stack[++depth] = used;
                d->nodes[used++].letter = w[j];
            }
            branch *b = d->nodes+stack[j];
            if (!(flags(w)&SILENT) && (!b->best || weight(w)>weight(d->words[b->best]))) b->best=i;
        }
        d->nodes[stack[depth]].word = i;
    }
    while (depth) d->nodes[stack[depth--]].end = used;
    d->nodes[0].end = used;
    return d;
fail:
    zc_english_free(d);
    return NULL;
}

static const branch *find(const zc_english *d, const char *s) {
    if (!d || !s || !*s) return NULL;
    uint32_t i=0;
    for (; *s; ++s) {
        uint32_t end=d->nodes[i].end;
        ++i;
        while (i<end && d->nodes[i].letter!=lower(*s)) i=d->nodes[i].end;
        if (i==end) return NULL;
    }
    return d->nodes+i;
}

static const uint8_t *visible(zc_english_view v, const branch *b) {
    if (!b || !b->word) return NULL;
    const uint8_t *w = v.dict->words[b->word];
    if (v.mixed && *w<=3 && (flags(w)&CORPUS) && !memchr(w+1,'\'',*w)) return NULL;
    return w;
}

static bool known(const zc_personal *p, const char *s) {
    zc_english_info e;
    return zc_english_lookup(p,s,&e) && e.known;
}

bool zc_english_has(zc_english_view v, const char *s) {
    return visible(v,find(v.dict,s)) || known(v.personal,s);
}

typedef struct {
    zc_english_view view;
    const char *typed;
    char key[WIDTH];
    size_t n, limit, count;
    bool caps, inner, correction, ranked, near;
    double score[LIMIT];
    zc_english_candidate *out;
    uint8_t rows[WIDTH][WIDTH];
} query;

bool zc_key_adjacent(char a, char b) {
    static const char *rows[]={"1234567890-","qwertyuiop","asdfghjkl;","zxcvbnm,./"};
    static const int offset[]={0,1,2,4};
    int x=0,y=0,r=-1,s=-1;
    for (int i=0; i<4; ++i) {
        const char *p=strchr(rows[i],a), *q=strchr(rows[i],b);
        if (p) { x=(int)(p-rows[i])*4+offset[i]; r=i; }
        if (q) { y=(int)(q-rows[i])*4+offset[i]; s=i; }
    }
    if (r<0 || s<0) return false;
    return r==s ? abs(x-y)==4 : abs(r-s)==1 && abs(x-y)<=3;
}

// 英文拼字的替換成本只對字母套用鄰鍵權重。
static bool adjacent(char a, char b) {
    return letter(a) && letter(b) && zc_key_adjacent(a,b);
}

static double omit(const char *s, size_t j) {
    return s[j]=='\'' ? 0.25 : j && s[j]==s[j-1] ? 0.5 : 1;
}

// 只對已通過編輯距離篩選的詞計算加權成本。
static double typo(const char *a, const char *text) {
    char b[WIDTH];
    size_t n=strlen(a), m=strlen(text);
    double rows[3][WIDTH]={{0}};
    for (size_t j=0; j<m; ++j) {
        b[j]=lower(text[j]);
        rows[0][j+1]=rows[0][j]+omit(b,j);
    }
    for (size_t i=1; i<=n; ++i) {
        double *row=rows[i%3], *prev=rows[(i+2)%3];
        double extra=i>1 && a[i-1]==a[i-2] ? 0.5 : 1;
        row[0]=prev[0]+extra;
        for (size_t j=1; j<=m; ++j) {
            double sub=a[i-1]==b[j-1] ? 0 : adjacent(a[i-1],b[j-1]) ? 1 : 1.5;
            row[j]=fmin(prev[j-1]+sub,fmin(prev[j]+extra,row[j-1]+omit(b,j-1)));
            if (i>1 && j>1 && a[i-1]==b[j-2] && a[i-2]==b[j-1] && a[i-1]!=a[i-2])
                row[j]=fmin(row[j],rows[(i+1)%3][j-2]+1);
        }
    }
    return rows[n%3][m];
}

static int compare(const char *a, const char *b, bool fold) {
    if (!fold) return strcmp(a,b);
    while (*a && lower(*a)==lower(*b)) { ++a; ++b; }
    return lower(*a)-lower(*b);
}

static void add(query *q, zc_english_candidate c, bool merging) {
    double score=q->ranked && q->correction ? typo(q->key,c.text)-c.weight/40 : c.distance;
    size_t at=0;
    while (at<q->count) {
        zc_english_candidate prev=q->out[at];
        if (score<q->score[at]) break;
        if (score==q->score[at]) {
            bool tie=q->ranked && q->correction;
            if (!tie && c.weight>prev.weight) break;
            if ((tie || c.weight==prev.weight) && compare(c.text,prev.text,!merging && !q->correction)<0) break;
        }
        ++at;
    }
    if (at==q->limit) return;
    size_t end=q->count;
    if (merging) {
        for (size_t i=0; i<q->count; ++i) {
            if (compare(q->out[i].text,c.text,true)) continue;
            if (i<at) return;
            end=i;
            break;
        }
    }
    if (end==q->count && end<q->limit) ++q->count;
    if (end==q->limit) --end;
    memmove(q->out+at+1,q->out+at,(end-at)*sizeof(c));
    memmove(q->score+at+1,q->score+at,(end-at)*sizeof(double));
    q->out[at]=c;
    q->score[at]=score;
}

static void submit(query *q, const branch *b, unsigned edits) {
    const uint8_t *w=visible(q->view,b);
    if (!w || (flags(w)&SILENT)) return;
    if (q->near && weight(w)<(q->ranked ? 39 : 50)) return;
    zc_english_candidate c={.weight=weight(w),.distance=edits};
    bool display=flags(w)&DISPLAY;
    memcpy(c.text,display ? w+10+*w : w+1,*w);
    if (q->caps) {
        for (size_t j=0; j<*w; ++j) c.text[j]=upper(c.text[j]);
    } else if (q->ranked ? q->inner && *w>=q->n && !memcmp(q->key,w+1,q->n) : !q->correction)
        memcpy(c.text,q->typed,q->n);
    else if (!display && *q->typed!=*q->key) c.text[0]=upper(c.text[0]);
    add(q,c,false);
}

static void prefixes(query *q, const branch *b) {
    const zc_english *d=q->view.dict;
    if (!b->best || (q->count==q->limit && weight(d->words[b->best])<q->out[q->count-1].weight)) return;
    if (b->word) submit(q,b,0);
    for (const branch *child=b+1; child<d->nodes+b->end; child=d->nodes+child->end)
        prefixes(q,child);
}

static unsigned smaller(unsigned a, unsigned b) { return a<b ? a : b; }

static unsigned advance(query *q, unsigned depth, char c, char last) {
    uint8_t *row=q->rows[depth], *prev=q->rows[depth-1];
    unsigned best=row[0]=(uint8_t)depth;
    for (size_t j=1; j<=q->n; ++j) {
        unsigned cost=smaller(prev[j-1]+(q->key[j-1]!=c),1+smaller(prev[j],row[j-1]));
        if (depth>1 && j>1 && q->key[j-2]==c && q->key[j-1]==last)
            cost=smaller(cost,1+q->rows[depth-2][j-2]);
        row[j]=(uint8_t)cost;
        best=smaller(best,cost);
    }
    return best;
}

// bare 追蹤省略撇號的縮寫，即使只有兩個字母（im → I'm）也要列出。
static void corrections(query *q, uint32_t parent, unsigned depth, int bare) {
    const branch *nodes=q->view.dict->nodes;
    unsigned max=q->n>=6 ? 2 : 1;
    for (uint32_t i=parent+1; i<nodes[parent].end; i=nodes[i].end) {
        if (!nodes[i].best) continue;
        char c=nodes[i].letter;
        int next=bare;
        if (next>=0 && c!='\'') next=q->key[next]==c ? next+1 : -1;
        unsigned best=advance(q,depth,c,nodes[parent].letter);
        if (next<0 && (q->n<3 || best>max)) continue;
        unsigned dist=q->rows[depth][q->n];
        if (next==(int)q->n && depth>q->n) submit(q,nodes+i,1);
        else if (q->n>=3 && dist<=max) submit(q,nodes+i,dist);
        if (q->near && q->count) return;
        corrections(q,i,depth+1,next);
    }
}

static void merge_personal(query *q) {
    zc_english_candidate base[LIMIT], learned[LIMIT];
    size_t count=q->count;
    memcpy(base,q->out,count*sizeof(*base));
    q->count=0;
    for (size_t i=0; i<count; ++i) add(q,base[i],true);
    if (!letter(q->key[0]) || strchr(q->key,'\'')) return;
    query local={.out=learned,.limit=q->limit,.correction=true};
    for (node *x=q->view.personal->fields[ENGLISH].head; x; x=x->next) {
        if (!x->v || (!q->correction && strncmp(q->key,x->key,q->n))) continue;
        size_t n=strlen(x->key);
        unsigned max=q->n>=6 ? 2 : 1;
        if (q->correction && (q->n<3 || n>q->n+max || q->n>n+max)) continue;
        zc_english_info e;
        if (!zc_english_lookup(q->view.personal,x->key,&e) || !e.known) continue;
        const uint8_t *w=visible(q->view,find(q->view.dict,x->key));
        if (w && (flags(w)&SILENT)) continue;
        zc_english_candidate c={.weight=320+e.usage};
        if (!q->correction) {
            memcpy(c.text,q->typed,q->n);
            for (size_t i=q->n; i<n; ++i) c.text[i]=q->caps ? upper(e.text[i]) : e.text[i];
            add(q,c,true);
            continue;
        }
        size_t j=0;
        for (; j<n && letter(x->key[j]); ++j)
            if (advance(q,(unsigned)j+1,x->key[j],j ? x->key[j-1] : 0)>max) break;
        if (j<n || q->rows[n][q->n]>max) continue;
        c.distance=q->rows[n][q->n];
        strcpy(c.text,x->key);
        add(&local,c,false);
    }
    // 個人詞先按未加權的編輯距離取前 limit 筆，再用實際拼法和系統詞合排。
    for (size_t i=0; i<local.count; ++i) {
        zc_english_candidate c=learned[i];
        zc_english_info e;
        if (!zc_english_lookup(q->view.personal,c.text,&e)) continue;
        strcpy(c.text,e.text);
        if (q->caps) {
            for (char *p=c.text; *p; ++p) *p=upper(*p);
        } else if (*q->typed!=*q->key) c.text[0]=upper(c.text[0]);
        add(q,c,true);
    }
}

static size_t english_query(zc_english_view v, const char *s, size_t limit, zc_english_candidate *out,
                     bool correction, bool near) {
    if (!out || !s || !*s || !limit || strlen(s)>=WIDTH || *s=='\'') return 0;
    if (correction && zc_english_has(v,s)) return 0;
    query q={.view=v,.typed=s,.n=strlen(s),.limit=limit>LIMIT ? LIMIT : limit,.out=out,
             .correction=correction,.ranked=v.dict && v.dict->ranked,.near=near};
    unsigned letters=0, capitals=0;
    bool apostrophe=false;
    for (size_t i=0; i<q.n; ++i) {
        char c=q.key[i]=lower(s[i]);
        if (letter(c)) {
            ++letters;
            if (c!=s[i]) { ++capitals; q.inner |= i>0; }
        } else if (c=='\'' && q.ranked) apostrophe=true;
        else if (i && !correction && (c=='_' || (c>='0' && c<='9'))) continue;
        else return 0;
    }
    q.caps=letters==capitals && (!q.ranked || letters>=2);
    if (correction) {
        for (size_t i=0; i<=q.n; ++i) q.rows[0][i]=(uint8_t)i;
        if (v.dict) corrections(&q,0,1,q.ranked && !apostrophe ? 0 : -1);
    } else {
        const branch *b=find(v.dict,s);
        if (b) prefixes(&q,b);
    }
    if (v.personal && (!apostrophe || correction)) {
        q.caps=letters==capitals;
        merge_personal(&q);
    }
    return q.count;
}

size_t zc_english_prefix(zc_english_view v, const char *s, size_t limit, zc_english_candidate *out) {
    return english_query(v,s,limit,out,false,false);
}

size_t zc_english_correct(zc_english_view v, const char *s, size_t limit, zc_english_candidate *out) {
    return english_query(v,s,limit,out,true,false);
}

bool zc_english_suspicious(const zc_english *d, const char *s) {
    zc_english_candidate c;
    return d && english_query((zc_english_view){.dict=d},s,1,&c,true,true);
}
