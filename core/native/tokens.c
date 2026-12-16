#include "tokens.h"
#include "third_party/yyjson/yyjson.h"
#include <stdlib.h>
#include <string.h>

typedef struct { uint32_t scalar, id; } token;
struct zc_vocab {
    token *chars;
    size_t count;
    zc_syllable *bases;
    size_t base_count;
};

static int order(const void *a, const void *b) {
    const token *x=a, *y=b;
    if (x->scalar != y->scalar) return x->scalar < y->scalar ? -1 : 1;
    return (x->id > y->id) - (x->id < y->id);
}

void zc_vocab_free(zc_vocab *v) {
    if (!v) return;
    free(v->chars);
    free(v->bases);
    free(v);
}

zc_vocab *zc_vocab_new(const void *json, size_t bytes) {
    yyjson_doc *doc = yyjson_read(json,bytes,0);
    if (!doc) return NULL;
    yyjson_val *root = yyjson_doc_get_root(doc);
    yyjson_val *chars = yyjson_obj_get(root,"characters"), *bases = yyjson_obj_get(root,"bases");
    size_t nc = yyjson_arr_size(chars), nb = yyjson_arr_size(bases);
    zc_vocab *v = calloc(1,sizeof(*v));
    if (!v || !nc || nc > UINT32_MAX-CHAR_OFFSET || nb > UINT32_MAX-BASE_OFFSET ||
        (bases && !yyjson_is_arr(bases) && !yyjson_is_null(bases))) goto fail;
    v->chars = calloc(nc,sizeof(*v->chars));
    if (nb) v->bases = calloc(nb,sizeof(*v->bases));
    if (!v->chars || (nb && !v->bases)) goto fail;
    size_t i,max;
    yyjson_val *item;
    yyjson_arr_foreach(chars,i,max,item) {
        const char *s = yyjson_get_str(item);
        if (!s) goto fail;
        const char *end = s + yyjson_get_len(item);
        uint32_t scalar;
        if (zc_next_scalar(&s,end,&scalar) && s==end)
            v->chars[v->count++] = (token){scalar,(uint32_t)i+CHAR_OFFSET};
    }
    qsort(v->chars,v->count,sizeof(token),order);
    v->base_count = nb;
    yyjson_arr_foreach(bases,i,max,item) {
        const char *s = yyjson_get_str(item);
        if (!s) goto fail;
        if (yyjson_get_len(item) < sizeof(v->bases[i].text) && strlen(s)==yyjson_get_len(item))
            strcpy(v->bases[i].text,s);
    }
    yyjson_doc_free(doc);
    return v;
fail:
    yyjson_doc_free(doc);
    zc_vocab_free(v);
    return NULL;
}

// 重複字取第一個 id，重複音節基底取最後一個，與 parseVocab 相同。
int64_t zc_char_id(const zc_vocab *v, uint32_t scalar) {
    size_t lo=0, hi=v->count;
    while (lo<hi) {
        size_t m=lo+(hi-lo)/2;
        if (v->chars[m].scalar < scalar) lo=m+1;
        else hi=m;
    }
    return lo<v->count && v->chars[lo].scalar==scalar ? v->chars[lo].id : UNK;
}

int64_t zc_base_id(const zc_vocab *v, const char *base) {
    if (*base)
        for (size_t i=v->base_count; i; --i)
            if (!strcmp(v->bases[i-1].text,base)) return (int64_t)i-1+BASE_OFFSET;
    return 0;
}
