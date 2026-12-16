#include "store.h"
#include "search.h"
#include <math.h>
#include <stdatomic.h>

struct change {
    change *next;
    node *item;
    field f;
    bool keep;
    blob *before, *after;
    char key[];
};

struct zc_undo {
    uint64_t generation;
    change *changes;
    bool used;
};

static atomic_uint_fast64_t epoch;

static uint32_t hash_bytes(uint32_t h, zc_entry e) {
    for (size_t i = 0; i < e.bytes; ++i) h = (h ^ (unsigned char)e.surface[i])*16777619u;
    return h;
}

static node *find(const table *t, zc_entry a, zc_entry b, uint32_t h) {
    if (!t->capacity) return NULL;
    for (node *x = t->buckets[h % t->capacity]; x; x = x->chain) {
        if (x->hash != h || strlen(x->key) != a.bytes+(b.surface ? 1+b.bytes : 0)) continue;
        if (a.bytes && memcmp(a.surface, x->key, a.bytes)) continue;
        if (!b.surface || (x->key[a.bytes] == '\t' &&
                           !memcmp(b.surface, x->key+a.bytes+1, b.bytes))) return x;
    }
    return NULL;
}

// 熱路徑直接查兩段不含結尾 NUL 的詞面，不配置「左詞\t詞」字串。
const blob *lookup(const zc_personal *p, field f, zc_entry a, zc_entry b) {
    if (!p || !p->fields[f].used) return NULL;
    uint32_t h = hash_bytes(2166136261u, a);
    if (b.surface) h = hash_bytes((h ^ '\t')*16777619u,b);
    node *x = find(&p->fields[f],a,b,h);
    return x ? x->v : NULL;
}

static void link_bucket(node **buckets, size_t capacity, node *x) {
    size_t i = x->hash % capacity;
    x->chain = buckets[i];
    buckets[i] = x;
}

static node *create(table *t, zc_entry key, uint32_t h) {
    if (t->used == t->capacity) {
        if (t->capacity > SIZE_MAX/2/sizeof(node *)) return NULL;
        size_t cap = t->capacity ? 2*t->capacity : 16;
        node **slots = calloc(cap, sizeof(*slots));
        if (!slots) return NULL;
        for (node *x = t->head; x; x = x->next) link_bucket(slots,cap,x);
        free(t->buckets);
        t->buckets = slots;
        t->capacity = cap;
    }
    node *x = calloc(1,sizeof(*x)+key.bytes+1);
    if (!x) return NULL;
    memcpy(x->key,key.surface,key.bytes);
    x->hash = h;
    link_bucket(t->buckets,t->capacity,x);
    if (t->head) t->head->prev = x;
    x->next = t->head;
    t->head = x;
    t->used++;
    return x;
}

static void discard(table *t, node *x) {
    node **slot = &t->buckets[x->hash % t->capacity];
    while (*slot != x) slot = &(*slot)->chain;
    *slot = x->chain;
    if (x->next) x->next->prev = x->prev;
    if (x->prev) x->prev->next = x->next;
    else t->head = x->next;
    t->used--;
    free(x->v);
    free(x);
}

static blob *copy(const void *data, size_t n) {
    if (!data || n > SIZE_MAX-sizeof(blob)) return NULL;
    blob *v = malloc(sizeof(*v)+n);
    if (v) {
        v->n = n;
        memcpy(v->data,data,n);
    }
    return v;
}

static uint64_t units(double count) {
    return (uint64_t)round(fmin(0.25, fmax(0,count))*1e9);
}

// 整點衰減不產生撤銷紀錄。已交給宿主的撤銷資料各自持有副本，
// 可就地更新計數，避免為整張詞對表配置暫存資料。
void scale_counts(zc_personal *p, double factor) {
    const field counts[] = {UNI,BI,CTX,TOTAL};
    for (size_t i = 0; i < sizeof(counts)/sizeof(*counts); ++i) {
        for (node *x = p->fields[counts[i]].head; x; x = x->next) {
            double old = number(x->v), scaled = old*factor;
            memcpy(x->v->data,&scaled,sizeof scaled);
            if (counts[i] != BI || units(old) == units(scaled)) continue;
            // factor 介於 0 和 1，權重只會減少。原權重非零就一定有左詞索引。
            zc_entry left = {.surface=x->key,.bytes=strcspn(x->key,"\t")};
            table *t = p->fields+DIVERSITY;
            node *d = find(t,left,(zc_entry){0},hash_bytes(2166136261u,left));
            uint64_t value = integer(d->v) - (units(old)-units(scaled));
            if (value) memcpy(d->v->data,&value,sizeof value);
            else discard(t,d);
        }
    }
}

bool putval(zc_personal *p, field f, const char *k, const void *data, size_t n) {
    if (p->failed) return false;
    table *t = p->fields+f;
    zc_entry key = text(k);
    uint32_t h = hash_bytes(2166136261u,key);
    node *x = find(t,key,(zc_entry){0},h);
    blob *old = x ? x->v : NULL;
    if (!data && !old) return true;
    if (old && data && old->n == n && !memcmp(old->data,data,n)) return true;
    blob *v = copy(data,n);
    if (data && !v) goto fail;
    if (f == BI) {
        const char *tab = strchr(k,'\t');
        if (!tab) goto fail;
        char *left = malloc((size_t)(tab-k)+1);
        if (!left) goto fail;
        memcpy(left,k,(size_t)(tab-k));
        left[tab-k] = 0;
        uint64_t d = integer(get(p,DIVERSITY,left)) + units(number(v)) - units(number(old));
        bool ok = d ? setint(p,DIVERSITY,left,d) : drop(p,DIVERSITY,left);
        free(left);
        if (!ok) goto fail;
    }
    if (!x && !(x = create(t,key,h))) goto fail;
    if (p->writing && !x->dirty) {
        change *c = calloc(1,sizeof(*c)+key.bytes+1);
        if (!c) {
            if (!old) discard(t,x);
            goto fail;
        }
        c->item = x;
        c->f = f;
        c->before = old;
        memcpy(c->key,k,key.bytes+1);
        c->next = p->journal;
        p->journal = c;
        x->dirty = true;
    } else free(old);
    x->v = v;
    if (!v && !p->writing) discard(t,x);
    return true;
fail:
    free(v);
    p->failed = true;
    return false;
}

static bool equal(const blob *a, const blob *b) {
    return a == b || (a && b && a->n == b->n && !memcmp(a->data,b->data,a->n));
}

static void release_change(change *c) {
    free(c->before);
    free(c->after);
    free(c);
}

void zc_undo_free(zc_undo *u) {
    if (!u) return;
    while (u->changes) {
        change *c = u->changes;
        u->changes = c->next;
        release_change(c);
    }
    free(u);
}

// 配置失敗時直接把原值放回，回滾本身不需要配置。未要求撤銷就不保留副本。
bool finish(zc_personal *p, uint64_t serial, zc_undo **out) {
    bool phrases = false, changed = false;
    zc_undo *u = NULL;
    for (change *c = p->journal; c && !p->failed; c = c->next) {
        if (c->f == ORDER || c->f == PHRASES) phrases = true;
        if (!out || c->f == DIVERSITY || equal(c->before,c->item->v)) continue;
        changed = c->keep = true;
        const blob *v = c->item->v;
        if (v && !(c->after = copy(v->data,v->n))) p->failed = true;
    }
    if (!p->failed && changed && !(u = calloc(1,sizeof(*u)))) p->failed = true;
    if (!p->failed && phrases && !rebuild_phrases(p)) p->failed = true;
    if (p->failed) {
        p->serial = serial;
        free(u);
        u = NULL;
    }
    if (!p->failed && p->journal) ++p->revision;
    while (p->journal) {
        change *c = p->journal;
        p->journal = c->next;
        node *x = c->item;
        if (p->failed) {
            free(x->v);
            x->v = c->before;
            c->before = NULL;
        }
        x->dirty = false;
        if (!x->v) discard(p->fields+c->f,x);
        if (!u || !c->keep) release_change(c);
        else {
            c->item = NULL;
            c->next = u->changes;
            u->changes = c;
        }
    }
    if (u) u->generation = p->generation;
    if (out) *out = u;
    bool ok = !p->failed;
    p->failed = p->writing = false;
    return ok;
}

bool append_unique(zc_personal *p, field f, const char *key, const char *word) {
    const blob *v = get(p,f,key);
    size_t n = v ? v->n : 0;
    for (size_t i = 0; i < n; i += strlen(v->data+i)+1)
        if (!strcmp(v->data+i,word)) return true;
    size_t len = strlen(word)+1;
    char *buf = malloc(n+len);
    if (!buf) return false;
    if (n) memcpy(buf,v->data,n);
    memcpy(buf+n,word,len);
    bool ok = putval(p,f,key,buf,n+len);
    free(buf);
    return ok;
}

bool erase_item(zc_personal *p, field f, const char *key, const char *word) {
    const blob *v = get(p,f,key);
    if (!v) return true;
    for (size_t i = 0; i < v->n; i += strlen(v->data+i)+1) {
        if (strcmp(v->data+i,word)) continue;
        size_t len = strlen(word)+1;
        if (v->n == len) return putval(p,f,key,"",0);
        char *buf = malloc(v->n-len);
        if (!buf) return false;
        memcpy(buf,v->data,i);
        memcpy(buf+i,v->data+i+len,v->n-i-len);
        bool ok = putval(p,f,key,buf,v->n-len);
        free(buf);
        return ok;
    }
    return true;
}

static bool restore_item(zc_personal *p, change *c) {
    const blob *b = c->before, *a = c->after, *v = get(p,c->f,c->key);
    field f = c->f;
    if (equal(v,a) && f < TOTAL && number(b) <= 1e-12) return drop(p,f,c->key);
    if (equal(v,a)) return b ? putval(p,f,c->key,b->data,b->n) : drop(p,f,c->key);
    if (f <= TOTAL) {
        double n = number(v)+number(b)-number(a);
        // 清理或其他輸入框可能已移除部分計數。先補回分母中不能重複扣除的量，
        // 等詞頻、詞對都處理完，再套用 TOTAL 與 CTX 原本的差額。
        if (n<0 && f==UNI && !addnum(p,TOTAL,"",-n)) return false;
        if (n<0 && f==BI) {
            char *tab=strchr(c->key,'\t');
            if (!tab) return false;
            *tab=0;
            bool ok=addnum(p,CTX,c->key,-n);
            *tab='\t';
            if (!ok) return false;
        }
        return f != TOTAL && n <= 1e-12 ? drop(p,f,c->key) : setnum(p,f,c->key,n);
    }
    if (f == ORDER || (f == PICKED && b)) {
        // 舊順序在前。之後新晉升的片語、手選的字也要保留。
        blob *cur = v ? copy(v->data,v->n) : NULL;
        if (v && !cur) return false;
        bool ok = drop(p,f,c->key);
        const blob *lists[] = {b,cur};
        for (int i = 0; i < 2 && ok; ++i) {
            const blob *l = lists[i];
            for (size_t j = 0; l && j < l->n && ok; j += strlen(l->data+j)+1) {
                const char *w = l->data+j;
                if (f != ORDER || get(p,PHRASES,w)) ok = append_unique(p,f,c->key,w);
            }
        }
        free(cur);
        return ok;
    }
    if (b && !v) return putval(p,f,c->key,b->data,b->n);
    if (b && f == SEEN) return setint(p,f,c->key,integer(v)+integer(b));
    return true;
}

bool zc_personal_restore(zc_personal *p, zc_undo *u) {
    if (!p || !u || u->used || p->generation != u->generation) return false;
    p->writing = true;
    change *order = NULL;
    for (change *c = u->changes; c; c = c->next) {
        if (c->f==TOTAL || c->f==CTX) continue;
        if (c->f == ORDER) order = c;
        else if (!restore_item(p,c)) p->failed = true;
    }
    if (order && !restore_item(p,order)) p->failed = true;
    for (change *c = u->changes; c; c = c->next) {
        if ((c->f==TOTAL || c->f==CTX) && !restore_item(p,c)) p->failed=true;
        if (c->f == UNI_RD && !get(p,UNI,c->key)) drop(p,UNI_RD,c->key);
        if (c->f == BI_RD && !get(p,BI,c->key)) drop(p,BI_RD,c->key);
    }
    u->used = finish(p,p->serial,NULL);
    return u->used;
}

void clear_personal(zc_personal *p) {
    for (size_t i = 0; i < TABLES; ++i) {
        table *t = p->fields+i;
        while (t->head) discard(t,t->head);
        free(t->buckets);
    }
    free(p->phrases);
    *p = (zc_personal){.lex=p->lex, .custom=p->custom, .owned_custom=p->owned_custom,.wall_time=p->wall_time,
                       .habit_lift=p->habit_lift,.type_prior=p->type_prior,.mu=p->mu,
                       .generation=atomic_fetch_add(&epoch,1)+1};
}

zc_personal *zc_personal_new(const zc_lexicon *lex) {
    if (!lex) return NULL;
    zc_personal *p = calloc(1,sizeof(*p));
    if (p) {
        p->lex = lex;
        p->habit_lift = 3.5;
        p->type_prior = 1;
        p->mu = ZC_MU;
        clear_personal(p);
    }
    return p;
}

void zc_personal_free(zc_personal *p) {
    if (p) {
        clear_personal(p);
        zc_custom_free(p->owned_custom);
    }
    free(p);
}

void zc_personal_reset(zc_personal *p) {
    if (!p) return;
    zc_store_status blocked = p->blocked;
    clear_personal(p);
    p->blocked = blocked;
}

const zc_custom *zc_personal_custom(const zc_personal *p) { return p ? p->custom : NULL; }

void zc_personal_set_custom(zc_personal *p, const zc_custom *v) {
    if (p && p->custom!=v) {
        zc_custom_free(p->owned_custom);
        p->owned_custom=NULL;
        p->custom=v;
        ++p->revision;
    }
}

bool zc_decoder_set_personal(zc_decoder *d, const zc_personal *p) {
    if (!d || (p && p->lex != d->lex)) return false;
    d->personal = p;
    return true;
}
