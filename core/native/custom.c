// core/vocab 的檔案與查詢索引。原始文件保留所有詞、片語、批次及無法使用的紀錄。
#include "custom_internal.h"
#include "scalar.h"

#include <stdlib.h>
#include <string.h>

static unsigned char lower(unsigned char c) {
    return c>='A' && c<='Z' ? c+'a'-'A' : c;
}

static bool equal_ascii_fold(const char *a, const char *b, size_t n) {
    for (size_t i=0; i<n; ++i) if (lower(a[i])!=lower(b[i])) return false;
    return true;
}

static const char *string(json *s) {
    const char *p=yyjson_get_str(s);
    return p && strlen(p)==yyjson_get_len(s) ? p : NULL;
}

// encoding/json 也辨認大小寫不同的欄位名。先統一名稱，拒絕有歧義的重複欄位。
// 只檢查結構，手動編輯後不合法的詞由索引略過。
typedef enum { K_ROOT, K_WORD, K_PHRASE, K_BATCH, K_CHANGE, K_STRING, K_UINT64, K_INT64, K_BOOL } kind;
typedef struct { const char *name; kind type; bool list; } field_spec;
static const field_spec fields[][9]={
    [K_ROOT]={{"format",K_INT64,false},{"version",K_UINT64,false},{"words",K_WORD,true},
            {"phrases",K_PHRASE,true},{"batches",K_BATCH,true}},
    [K_WORD]={{"word",K_STRING,false},{"readings",K_STRING,true},{"source",K_STRING,false},
            {"added",K_INT64,false},{"batch",K_UINT64,false}},
    [K_PHRASE]={{"id",K_UINT64,false},{"text",K_STRING,false},{"added",K_INT64,false},{"batch",K_UINT64,false}},
    [K_BATCH]={{"id",K_UINT64,false},{"time",K_INT64,false},{"source",K_STRING,false},{"op",K_STRING,false},
             {"undo_of",K_UINT64,false},{"undone",K_BOOL,false},{"changes",K_CHANGE,true}},
    [K_CHANGE]={{"before",K_WORD,false},{"after",K_WORD,false},{"phrase_before",K_PHRASE,false},
              {"phrase_after",K_PHRASE,false}}
};

static bool validate(json *v, kind type) {
    if (yyjson_is_null(v)) return type!=K_ROOT;
    switch (type) {
        case K_STRING: return yyjson_is_str(v);
        case K_INT64: return yyjson_is_sint(v) || (yyjson_is_uint(v) && yyjson_get_uint(v)<=INT64_MAX);
        case K_UINT64: return yyjson_is_uint(v);
        case K_BOOL: return yyjson_is_bool(v);
        default: break;
    }
    if (!yyjson_is_obj(v)) return false;
    unsigned seen=0;
    size_t i,n;
    json *key,*item;
    yyjson_obj_foreach(v,i,n,key,item) {
        const char *s=string(key);
        if (!s) return false;
        for (unsigned k=0; fields[type][k].name; ++k) {
            field_spec f=fields[type][k];
            if (strlen(f.name)!=yyjson_get_len(key) || !equal_ascii_fold(s,f.name,strlen(f.name))) continue;
            if ((seen & (1u<<k)) || !yyjson_set_str(key,f.name)) return false;
            seen|=1u<<k;
            if (f.list && !yyjson_is_null(item)) {
                if (!yyjson_is_arr(item)) return false;
                size_t j,m;
                json *child;
                yyjson_arr_foreach(item,j,m,child) if (!validate(child,f.type)) return false;
            } else if (!validate(item,f.type)) return false;
            break;
        }
    }
    return true;
}

bool zc_custom_is_english(const char *s) {
    if (strlen(s)>ZC_CUSTOM_LENGTH) return false;
    bool letter=false;
    for (; *s; ++s) {
        unsigned char c=lower(*s);
        if (c>='a' && c<='z') letter=true;
        else if ((c<'0' || c>'9') && c!='-' && c!='_' && c!='.') return false;
    }
    return letter;
}

size_t zc_custom_han_length(const char *s) {
    const char *end=s+strlen(s);
    size_t n=0;
    uint32_t c;
    while (s<end) {
        if (!zc_next_scalar(&s,end,&c) || !zc_is_han(c) || ++n>ZC_CUSTOM_LENGTH) return 0;
    }
    return n;
}

bool zc_custom_parse(const char *s, zc_syllable *out, size_t n) {
    const char *end=s+strlen(s);
    size_t count=0;
    while (s<end) {
        const char *begin=s;
        uint32_t c;
        if (!zc_next_scalar(&s,end,&c)) return false;
        if (zc_is_space(c)) continue;
        if (count==n) return false;
        const char *stop=s;
        while (s<end) {
            if (!zc_next_scalar(&s,end,&c)) return false;
            if (zc_is_space(c)) break;
            stop=s;
        }
        if ((size_t)(stop-begin)>=sizeof(out[count].text)) return false;
        out[count]=(zc_syllable){0};
        memcpy(out[count].text,begin,(size_t)(stop-begin));
        if (!zc_legal(&out[count++])) return false;
    }
    return count==n;
}

typedef zc_syllable reading[ZC_CUSTOM_LENGTH];

static bool normalize(json *readings, size_t len, reading *out, size_t *count, const char **keys) {
    size_t i,n;
    json *raw;
    *count=0;
    yyjson_arr_foreach(readings,i,n,raw) {
        const char *s=yyjson_is_null(raw) ? "" : string(raw);
        reading r;
        if (!s || !zc_custom_parse(s,r,len)) return false;
        if (!len) continue;
        size_t bytes=len*sizeof(*r), k=0;
        while (k<*count && memcmp(r,out[k],bytes)) ++k;
        if (k<*count) continue;
        if (k==ZC_CUSTOM_READINGS) return false;
        if (keys) keys[*count]=s;
        memcpy(out[(*count)++],r,bytes);
    }
    return !len || *count;
}

static json **slot(const zc_custom *v, zc_entry w) {
    uint32_t hash=2166136261u;
    for (size_t i=0; i<w.bytes; ++i) hash=(hash^(unsigned char)w.surface[i])*16777619u;
    size_t i=hash%v->capacity;
    while (v->slots[i]) {
        json *word=yyjson_obj_get(v->slots[i],"word");
        if (yyjson_get_len(word)==w.bytes && !memcmp(yyjson_get_str(word),w.surface,w.bytes)) break;
        i=(i+1)%v->capacity;
    }
    return &v->slots[i];
}

static int compare(const void *a, const void *b) {
    const match *x=a,*y=b;
    if (x->length!=y->length) return x->length<y->length ? -1 : 1;
    if (x->s) {
        int cmp=memcmp(x->s,y->s,x->length*sizeof(*x->s));
        if (cmp) return cmp;
    }
    return (x->pos>y->pos)-(x->pos<y->pos);
}

static bool build(zc_custom *v, json *words) {
    size_t cap=yyjson_arr_size(words);
    if (!cap) return true;
    v->issues=calloc(cap,1);
    if (!v->issues) return false;
    if (cap>ZC_CUSTOM_WORDS) cap=ZC_CUSTOM_WORDS;
    v->capacity=cap*2+1;
    v->slots=calloc(v->capacity,sizeof(*v->slots));
    v->english=malloc(cap*sizeof(match));
    v->chinese=malloc(cap*ZC_CUSTOM_READINGS*sizeof(match));
    if (!v->slots || !v->english || !v->chinese) return false;
    size_t i,n;
    json *item;
    yyjson_arr_foreach(words,i,n,item) {
        const char *w=string(yyjson_obj_get(item,"word"));
        json **where=w && *w ? slot(v,(zc_entry){.surface=w,.bytes=strlen(w)}) : NULL;
        if (where && *where) { v->issues[i]=ZC_DUPLICATE_WORD; continue; }
        if (v->count==cap) { v->issues[i]=ZC_OVER_LIMIT; break; }
        v->issues[i]=ZC_INVALID_WORD;
        if (!where) continue;
        size_t len=zc_custom_han_length(w),count;
        reading normalized[ZC_CUSTOM_READINGS];
        if ((!len && !zc_custom_is_english(w)) ||
            !normalize(yyjson_obj_get(item,"readings"),len,normalized,&count,NULL)) continue;
        v->issues[i]=ZC_INDEXED;
        *where=item;
        ++v->count;
        if (!len) v->english[v->ne++]=(match){w,i,NULL,strlen(w)};
        for (size_t k=0; k<count; ++k) {
            size_t bytes=len*sizeof(zc_syllable);
            zc_syllable *s=malloc(bytes);
            if (!s) return false;
            memcpy(s,normalized[k],bytes);
            v->chinese[v->nc++]=(match){w,i,s,len};
        }
    }
    qsort(v->english,v->ne,sizeof(match),compare);
    qsort(v->chinese,v->nc,sizeof(match),compare);
    for (size_t i=0; i<v->nc; ++i) {
        v->longest=v->chinese[i].length;
        zc_range *r=&v->lengths[v->longest];
        if (!r->end) r->begin=i;
        r->end=i+1;
    }
    return true;
}

bool zc_personal_replay_custom(zc_personal *p, const zc_custom *source) {
    if (!p || !source || zc_personal_custom(p)) return false;
    zc_custom_item items[ZC_CUSTOM_BATCH];
    const char *keys[ZC_CUSTOM_BATCH][ZC_CUSTOM_READINGS];
    zc_custom_request req={.op=ZC_CUSTOM_ADD,.items=items,.source="manual"};
    json *words=yyjson_obj_get(yyjson_doc_get_root(source->doc),"words"), *item;
    size_t i,n,remaining=source->count;
    yyjson_arr_foreach(words,i,n,item) {
        if (!remaining) break;
        if (source->issues[i]!=ZC_INDEXED) continue;
        const char *word=string(yyjson_obj_get(item,"word"));
        reading normalized[ZC_CUSTOM_READINGS];
        size_t count;
        if (!normalize(yyjson_obj_get(item,"readings"),zc_custom_han_length(word),
                       normalized,&count,keys[req.count])) return false;
        items[req.count]=(zc_custom_item){.word=word,.readings=keys[req.count],.count=count};
        --remaining;
        if (++req.count==ZC_CUSTOM_BATCH || !remaining) {
            if (zc_personal_edit_custom(p,&req).error) return false;
            req.count=0;
        }
    }
    return !remaining;
}

void zc_custom_free(zc_custom *v) {
    if (!v) return;
    for (size_t i=0; i<v->nc; ++i) free(v->chinese[i].s);
    free(v->chinese);
    free(v->english);
    free(v->issues);
    free(v->slots);
    yyjson_doc_free(v->doc);
    free(v);
}

zc_store_status zc_custom_load(const char *data, size_t size, zc_custom **out) {
    if (!out) return ZC_STORE_INVALID;
    *out=NULL;
    if (!data || !size) return ZC_STORE_INVALID;
    yyjson_doc *d=yyjson_read(data,size,0);
    if (!d) return ZC_STORE_INVALID;
    return zc_custom_from_doc(d,out);
}

zc_store_status zc_custom_from_doc(yyjson_doc *d, zc_custom **out) {
    json *root=yyjson_doc_get_root(d);
    if (!validate(root,K_ROOT)) {
        yyjson_doc_free(d);
        return ZC_STORE_INVALID;
    }
    if (yyjson_get_sint(yyjson_obj_get(root,"format"))>ZC_CUSTOM_FORMAT) {
        yyjson_doc_free(d);
        return ZC_STORE_NEWER;
    }
    zc_custom *v=calloc(1,sizeof(*v));
    if (!v) { yyjson_doc_free(d); return ZC_STORE_NOMEM; }
    v->doc=d;
    json *phrases=yyjson_obj_get(root,"phrases"), *row;
    size_t i,n;
    yyjson_arr_foreach(phrases,i,n,row) {
        if (i>=ZC_CUSTOM_PHRASES) break;
        const char *word=string(yyjson_obj_get(row,"text"));
        if (word && zc_custom_han_length(word)>=2) v->root_phrases[v->root_count++]=word;
    }
    if (!build(v,yyjson_obj_get(root,"words"))) {
        zc_custom_free(v);
        return ZC_STORE_NOMEM;
    }
    *out=v;
    return ZC_STORE_OK;
}

static bool ensure_list(yyjson_mut_doc *d, yyjson_mut_val *obj, const char *key) {
    if (yyjson_mut_is_arr(yyjson_mut_obj_get(obj,key))) return true;
    yyjson_mut_val *list=yyjson_mut_arr(d);
    return list && yyjson_mut_obj_put(obj,yyjson_mut_str(d,key),list);
}

// core/vocab.Set.Clone 只複製目前的詞條，不改動舊批次內的快照。
static bool snapshot_lists(yyjson_mut_doc *d) {
    yyjson_mut_val *root=yyjson_mut_doc_get_root(d);
    if (!ensure_list(d,root,"words") || !ensure_list(d,root,"batches")) return false;
    // Go 對未建立的片語清單寫 null，刪空後則保留 []。
    if (!yyjson_mut_obj_get(root,"phrases") && !yyjson_mut_obj_add_null(d,root,"phrases")) return false;
    yyjson_mut_val *words=yyjson_mut_obj_get(root,"words"), *word;
    size_t i,n;
    yyjson_mut_arr_foreach(words,i,n,word) {
        if (yyjson_mut_is_obj(word) && !ensure_list(d,word,"readings")) return false;
    }
    return true;
}

static zc_store_status serialize(const zc_custom *v, char **data, size_t *size, bool snapshot) {
    if (!data || !size) return ZC_STORE_INVALID;
    *data=NULL;
    *size=0;
    if (!v) return ZC_STORE_INVALID;
    yyjson_mut_doc *d=yyjson_doc_mut_copy(v->doc,NULL);
    if (!d) return ZC_STORE_NOMEM;
    if ((!snapshot || snapshot_lists(d)) &&
        yyjson_mut_obj_put(yyjson_mut_doc_get_root(d),yyjson_mut_str(d,"format"),
                           yyjson_mut_uint(d,ZC_CUSTOM_FORMAT)))
        *data=yyjson_mut_write(d,0,size);
    yyjson_mut_doc_free(d);
    return *data ? ZC_STORE_OK : ZC_STORE_NOMEM;
}

zc_store_status zc_custom_save(const zc_custom *v, char **data, size_t *size) {
    return serialize(v,data,size,false);
}

zc_store_status zc_custom_save_snapshot(const zc_custom *v, char **data, size_t *size) {
    return serialize(v,data,size,true);
}

uint64_t zc_custom_version(const zc_custom *v) {
    return v ? yyjson_get_uint(yyjson_obj_get(yyjson_doc_get_root(v->doc),"version")) : 0;
}
size_t zc_custom_count(const zc_custom *v) { return v ? v->count : 0; }
size_t zc_custom_stored(const zc_custom *v) {
    return v ? yyjson_arr_size(yyjson_obj_get(yyjson_doc_get_root(v->doc),"words")) : 0;
}
size_t zc_custom_longest(const zc_custom *v) { return v ? v->longest : 0; }

json *zc_custom_lookup(const zc_custom *v, const char *word) {
    if (!v || !v->count) return NULL;
    return *slot(v,(zc_entry){.surface=word,.bytes=strlen(word)});
}

bool zc_custom_has(const zc_custom *v, zc_entry w) {
    return v && v->count && w.surface && *slot(v,w);
}

bool zc_custom_has_reading(const zc_custom *v, zc_entry w, const char *key) {
    if (!v || !v->count || !w.surface || !key) return false;
    json *arr=yyjson_obj_get(*slot(v,w),"readings"), *item;
    size_t i,n;
    yyjson_arr_foreach(arr,i,n,item) if (yyjson_equals_str(item,key)) return true;
    return false;
}

static size_t bound(const zc_custom *v, zc_range range, const zc_syllable *s, size_t n, bool upper) {
    while (range.begin<range.end) {
        size_t mid=(range.begin+range.end)/2;
        int cmp=0;
        for (size_t i=0; i<n && !cmp; ++i)
            cmp=strncmp(v->chinese[mid].s[i].text,s[i].text,sizeof(s[i].text));
        if (cmp<0 || (upper && !cmp)) range.begin=mid+1;
        else range.end=mid;
    }
    return range.begin;
}

zc_range zc_custom_find(const zc_custom *v, const zc_syllable *s, size_t n, size_t length) {
    if (!v || !s || !n || n>length || length>v->longest) return (zc_range){0};
    zc_range r=v->lengths[length];
    r.begin=bound(v,r,s,n,false);
    r.end=bound(v,r,s,n,true);
    return r;
}

bool zc_custom_entry(const zc_custom *v, size_t index, zc_entry *out, const zc_syllable **s) {
    if (!v || index>=v->nc || !out) return false;
    match m=v->chinese[index];
    *out=(zc_entry){.surface=m.word,.bytes=strlen(m.word),.length=(uint8_t)m.length,.index=index,.prw=1};
    if (s) *s=m.s;
    return true;
}

bool zc_custom_has_prefix(const zc_custom *v, const zc_syllable *s, size_t n) {
    if (!n) return v && v->nc;
    for (size_t len=n; len<=zc_custom_longest(v); ++len) {
        zc_range r=zc_custom_find(v,s,n,len);
        if (r.end>r.begin) return true;
    }
    return false;
}

bool zc_custom_english(const zc_custom *v, const char *raw, bool prefix) {
    if (!v || !v->ne || !raw || !*raw) return false;
    size_t n=strlen(raw);
    if (!prefix) return zc_custom_is_english(raw) && zc_custom_has(v,(zc_entry){.surface=raw,.bytes=n});
    for (size_t i=0; i<v->ne; ++i)
        if (v->english[i].length>=n && !memcmp(v->english[i].word,raw,n)) return true;
    return false;
}

size_t zc_custom_suggest(const zc_custom *v, const char *raw, const char **out, size_t capacity) {
    if (!v || !raw || !*raw || !out) return 0;
    size_t n=strlen(raw),count=0;
    for (size_t i=0; i<v->ne && count<capacity; ++i) {
        match m=v->english[i];
        if (m.length>=n && equal_ascii_fold(m.word,raw,n)) out[count++]=m.word;
    }
    return count;
}
