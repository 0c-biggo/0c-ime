#include "vocab.h"
#include "custom_internal.h"
#include <stdlib.h>
#include <string.h>

static bool annotation(doc *d, value *o, const zc_annotation *a, const char *word) {
    if (!o || !yyjson_mut_obj_add_str(d,o,"word",word) ||
        (a->exists && !yyjson_mut_obj_add_true(d,o,"exists")) ||
        (a->english && !yyjson_mut_obj_add_true(d,o,"english")) ||
        (a->unknown && !yyjson_mut_obj_add_true(d,o,"unknown"))) return false;
    if (!a->count) return yyjson_mut_obj_add_null(d,o,"chars") && yyjson_mut_obj_add_str(d,o,"reading","");
    value *chars=yyjson_mut_obj_add_arr(d,o,"chars");
    if (!chars) return false;
    for (size_t i=0; i<a->count; ++i) {
        const zc_annotated_char *c=a->chars+i;
        value *item=yyjson_mut_arr_add_obj(d,chars);
        if (!item || !yyjson_mut_obj_add_strn(d,item,"char",c->ch.surface,c->ch.bytes) ||
            (*c->reading.text && !yyjson_mut_obj_add_strcpy(d,item,"reading",c->reading.text)) ||
            (c->ambiguous && !yyjson_mut_obj_add_true(d,item,"ambiguous"))) return false;
        if (c->count) {
            value *options=yyjson_mut_obj_add_arr(d,item,"options");
            if (!options) return false;
            for (size_t k=0; k<c->count; ++k)
                if (!yyjson_mut_arr_add_strcpy(d,options,c->options[k].text)) return false;
        }
    }
    if (a->unknown) return yyjson_mut_obj_add_str(d,o,"reading","");
    char *key=calloc(a->count,sizeof(zc_syllable));
    if (!key) return false;
    char *p=key;
    for (size_t i=0; i<a->count; ++i) {
        if (i) *p++=' ';
        const char *s=a->chars[i].reading.text;
        size_t len=strlen(s);
        memcpy(p,s,len);
        p+=len;
    }
    bool ok=yyjson_mut_obj_add_strncpy(d,o,"reading",key,(size_t)(p-key));
    free(key);
    return ok;
}

static bool ranks(doc *d, value *o, zc_engine *e, field *item, size_t *left) {
    field *r;
    size_t i,n;
    const char *word=zc_ipc_string(item,"word");
    if (!word) return false;
    yyjson_arr_foreach(yyjson_obj_get(item,"readings"),i,n,r) {
        if (!*left) break;
        --*left;
        value *list=yyjson_mut_obj_get(o,"ranks");
        if (!list) list=yyjson_mut_obj_add_arr(d,o,"ranks");
        if (!list) return false;
        value *v=yyjson_mut_arr_add_obj(d,list);
        const char *key=yyjson_is_str(r) ? yyjson_get_str(r) : "";
        zc_rank rank;
        if (!v || !zc_engine_rank(e,word,key,&rank)) return false;
        bool ok=yyjson_mut_obj_add_str(d,v,"word",word) && yyjson_mut_obj_add_str(d,v,"reading",key) &&
            yyjson_mut_obj_add_bool(d,v,"first",rank.first) && yyjson_mut_obj_add_bool(d,v,"learned",rank.learned) &&
            yyjson_mut_obj_add_uint(d,v,"index",rank.index) && yyjson_mut_obj_add_uint(d,v,"page",rank.page) &&
            (!rank.ahead.bytes || yyjson_mut_obj_add_strncpy(d,v,"ahead",rank.ahead.surface,rank.ahead.bytes)) &&
            (!rank.output || !*rank.output || yyjson_mut_obj_add_strcpy(d,v,"output",rank.output));
        free(rank.output);
        if (!ok) return false;
    }
    return true;
}

bool zc_vocab_query(doc *d, value *o, zc_engine *e, bool rank, field *req) {
    const zc_custom *v=zc_engine_custom(e);
    field *texts=yyjson_obj_get(req,"texts"), *x;
    size_t i,n;
    int64_t limit;
    if (!zc_ipc_number(req,"limit",&limit)) return false;
    size_t left=limit<=0 || limit>500 ? 500 : (size_t)limit;
    if (!yyjson_arr_size(texts)) {
        if (!rank || !v) return true;
        yyjson_arr_foreach(yyjson_obj_get(yyjson_doc_get_root(v->doc),"words"),i,n,x) {
            if (v->issues[i]==ZC_OVER_LIMIT || !left) break;
            if (v->issues[i]==ZC_INDEXED && !ranks(d,o,e,x,&left)) return false;
        }
        return true;
    }
    value *arr=rank ? NULL : yyjson_mut_obj_add_arr(d,o,"annotations");
    if (!rank && !arr) return false;
    yyjson_arr_foreach(texts,i,n,x) {
        size_t len;
        const char *word=zc_vocab_trim(d,yyjson_is_str(x) ? yyjson_get_str(x) : "",false,&len);
        if (!word) return false;
        if (rank) {
            field *item=zc_custom_lookup(v,word);
            if (item && !ranks(d,o,e,item,&left)) return false;
            if (!left) break;
        } else {
            zc_annotation a;
            if (!zc_engine_annotate(e,word,&a)) return false;
            bool ok=annotation(d,yyjson_mut_arr_add_obj(d,arr),&a,word);
            zc_annotation_free(&a);
            if (!ok) return false;
        }
    }
    return true;
}
