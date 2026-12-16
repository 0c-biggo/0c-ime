// core/vocab 的批次修改。先在副本建立變更明細，整批檢查通過才寫入並重建索引。
#include "custom_internal.h"
#include "store.h"
#include "scalar.h"
#include <stdlib.h>
#include <string.h>

typedef yyjson_mut_val val;
typedef struct {
    const zc_custom *original;
    const zc_custom_request *req;
    yyjson_mut_doc *doc;
    val *root, *words, *phrases, *history, *changes;
    size_t added;
    zc_custom_result result;
} edit;

static const char *const operations[]={
    "add","remove","readings","undo","phrase-add","phrase-remove","phrase-move"
};

static bool fail(edit *b, const char *code, int item, int limit) {
    b->result.error=code;
    b->result.item=item;
    b->result.limit=limit;
    return false;
}

static bool put(edit *b, val *obj, const char *key, val *v) {
    return v && yyjson_mut_obj_put(obj,yyjson_mut_str(b->doc,key),v);
}

static val *prop(val *obj, const char *name) {
    val *v=yyjson_mut_obj_get(obj,name);
    return yyjson_mut_is_null(v) ? NULL : v;
}

static uint64_t id_of(val *v) { return yyjson_mut_get_uint(prop(v,"id")); }

static val *copy_word(edit *b, const char *word) {
    json *old=zc_custom_lookup(b->original,word);
    if (!old) return NULL;
    val *v=yyjson_val_mut_copy(b->doc,old);
    if (v && !prop(v,"readings") && !put(b,v,"readings",yyjson_mut_arr(b->doc))) return NULL;
    return v;
}

static bool has_reading(val *arr, const char *key) {
    size_t i,n;
    val *v;
    yyjson_mut_arr_foreach(arr,i,n,v) if (yyjson_mut_equals_str(v,key)) return true;
    return false;
}

static bool add_change(edit *b, bool phrase, val *before, val *after) {
    val *change=yyjson_mut_obj(b->doc);
    if (!change || (!before && !after)) return false;
    if (before && !put(b,change,phrase ? "phrase_before" : "before",before)) return false;
    if (after && !put(b,change,phrase ? "phrase_after" : "after",after)) return false;
    if (!phrase && !before) ++b->added;
    return yyjson_mut_arr_append(b->changes,change);
}

// 保留片語的原文，詞面只去除兩端 Unicode 空白。
static bool span(const char *s, const char **first, const char **last, size_t *runes) {
    if (!s) return false;
    const char *end=s+strlen(s);
    size_t count=0;
    *first=*last=end;
    *runes=0;
    while (s<end) {
        const char *start=s;
        uint32_t c;
        if (!zc_next_scalar(&s,end,&c)) return false;
        if (!zc_is_space(c)) {
            if (*first==end) { *first=start; count=0; }
            *last=s;
            *runes=count+1;
        }
        ++count;
    }
    return true;
}

static bool merge_readings(edit *b, val *after, const char *word, int i) {
    const zc_custom_item *item=b->req->items+i;
    size_t len=zc_custom_han_length(word);
    if (!len && !zc_custom_is_english(word)) return fail(b,"invalid_word",i,0);
    if ((len && !item->count) || (item->count && !item->readings))
        return fail(b,"invalid_reading",i,0);
    val *arr=prop(after,"readings");
    if (!arr || b->req->op==ZC_CUSTOM_SET_READINGS) {
        arr=yyjson_mut_arr(b->doc);
        if (!put(b,after,"readings",arr)) return false;
    }
    for (size_t j=0; j<item->count; ++j) {
        zc_syllable syllables[ZC_CUSTOM_LENGTH];
        const char *raw=item->readings[j];
        if (!raw || !zc_custom_parse(raw,syllables,len)) return fail(b,"invalid_reading",i,0);
        if (!len) continue;
        char key[sizeof(syllables)]={0};
        for (size_t k=0; k<len; ++k) {
            if (k) strcat(key," ");
            strcat(key,syllables[k].text);
        }
        if (has_reading(arr,key)) continue;
        if (!yyjson_mut_arr_append(arr,yyjson_mut_strcpy(b->doc,key))) return false;
    }
    if (yyjson_mut_arr_size(arr)<=ZC_CUSTOM_READINGS) return true;
    b->result.attempted=yyjson_mut_arr_size(arr);
    return fail(b,"limit_readings",i,ZC_CUSTOM_READINGS);
}

static bool plan_word(edit *b, int i) {
    const char *first,*last;
    size_t runes=0;
    bool adding=b->req->op==ZC_CUSTOM_ADD, removing=b->req->op==ZC_CUSTOM_REMOVE;
    if (!span(b->req->items[i].word,&first,&last,&runes) || !runes || runes>ZC_CUSTOM_LENGTH)
        return fail(b,adding ? "invalid_word" : "not_found",i,adding && runes>ZC_CUSTOM_LENGTH ? ZC_CUSTOM_LENGTH : 0);
    char word[4*ZC_CUSTOM_LENGTH+1];
    memcpy(word,first,last-first);
    word[last-first]=0;
    // 同批重複出現的詞在第一次的位置合併，刪除只記一次。
    size_t j,n;
    val *change;
    yyjson_mut_arr_foreach(b->changes,j,n,change) {
        val *pending=prop(change,removing ? "before" : "after");
        if (yyjson_mut_equals_str(prop(pending,"word"),word))
            return removing || merge_readings(b,pending,word,i);
    }
    val *old=copy_word(b,word);
    if (!old && zc_custom_lookup(b->original,word)) return false;
    if (!old && !adding) return fail(b,"not_found",i,0);
    if (removing) return add_change(b,false,old,NULL);
    if (!adding && b->req->expect) {
        val *arr=prop(old,"readings"), *r;
        if (yyjson_mut_arr_size(arr)!=b->req->expected) return fail(b,"conflict",i,0);
        yyjson_mut_arr_foreach(arr,j,n,r) {
            const char *expected=b->req->expect[j];
            if (!expected || !yyjson_mut_equals_str(r,expected)) return fail(b,"conflict",i,0);
        }
    }
    val *after=old ? yyjson_mut_val_mut_copy(b->doc,old) : yyjson_mut_obj(b->doc);
    if (!after) return false;
    if (!old) {
        if (!yyjson_mut_obj_add_strcpy(b->doc,after,"word",word)) return false;
        if (*b->req->source && !yyjson_mut_obj_add_str(b->doc,after,"source",b->req->source)) return false;
        if (b->req->time && !yyjson_mut_obj_add_sint(b->doc,after,"added",b->req->time)) return false;
    }
    return merge_readings(b,after,word,i) && add_change(b,false,old,after);
}

static val *by_id(val *list, uint64_t id, size_t *at) {
    size_t i,n;
    val *v;
    yyjson_mut_arr_foreach(list,i,n,v) if (id_of(v)==id) {
        if (at) *at=i;
        return v;
    }
    return NULL;
}

static uint64_t next_phrase(edit *b) {
    uint64_t next=1;
    size_t i,n,j,m;
    val *v,*change;
    yyjson_mut_arr_foreach(b->phrases,i,n,v)
        if (id_of(v)+1>next) next=id_of(v)+1;
    yyjson_mut_arr_foreach(b->history,i,n,v) {
        val *changes=prop(v,"changes");
        yyjson_mut_arr_foreach(changes,j,m,change) {
            uint64_t id=id_of(prop(change,"phrase_before"));
            if (id+1>next) next=id+1;
        }
    }
    return next;
}

static bool plan_phrases(edit *b) {
    const zc_custom_request *q=b->req;
    size_t count=yyjson_mut_arr_size(b->phrases);
    if (q->op==ZC_CUSTOM_PHRASE_MOVE) {
        size_t at;
        if (!by_id(b->phrases,q->id,&at)) return fail(b,"not_found",0,0);
        size_t to=q->to<0 ? 0 : (uint64_t)q->to>=count ? count-1 : (size_t)q->to;
        if (at==to) return true;
        b->changes=yyjson_mut_null(b->doc);
        val *v=yyjson_mut_arr_remove(b->phrases,at);
        return b->changes && v && yyjson_mut_arr_insert(b->phrases,v,to);
    }
    if (q->op==ZC_CUSTOM_PHRASE_ADD && count+q->count>ZC_CUSTOM_PHRASES) {
        if (count<ZC_CUSTOM_PHRASES) b->result.left=(int)(ZC_CUSTOM_PHRASES-count);
        return fail(b,"limit_phrases",-1,ZC_CUSTOM_PHRASES);
    }
    uint64_t next=next_phrase(b);
    for (int i=0; i<(int)q->count; ++i) {
        if (q->op==ZC_CUSTOM_PHRASE_REMOVE) {
            val *v=by_id(b->phrases,q->items[i].id,NULL);
            if (!v) return fail(b,"not_found",i,0);
            if (!add_change(b,true,yyjson_mut_val_mut_copy(b->doc,v),NULL)) return false;
            continue;
        }
        const char *s=q->items[i].word,*first,*last;
        size_t runes=0;
        if (!span(s,&first,&last,&runes)) return fail(b,"invalid_word",i,ZC_CUSTOM_PHRASE_LENGTH);
        if (!runes) return fail(b,"empty",i,0);
        runes=0;
        for (const char *p=s; *p; ++p) runes+=(*p&0xc0)!=0x80;
        if (runes>ZC_CUSTOM_PHRASE_LENGTH) return fail(b,"invalid_word",i,ZC_CUSTOM_PHRASE_LENGTH);
        val *v=yyjson_mut_obj(b->doc);
        if (!yyjson_mut_obj_add_uint(b->doc,v,"id",next++) ||
            !yyjson_mut_obj_add_str(b->doc,v,"text",s) ||
            (q->time && !yyjson_mut_obj_add_sint(b->doc,v,"added",q->time)) ||
            !add_change(b,true,NULL,v)) return false;
    }
    return true;
}

static bool same_readings(val *a, val *b) {
    val *x=prop(a,"readings"), *y=prop(b,"readings");
    return (!yyjson_mut_arr_size(x) && !yyjson_mut_arr_size(y)) || yyjson_mut_equals(x,y);
}

// 用目前的讀音核對原批次的結果，再反向列出要做的事。拒絕整批時不標記 undone。
static bool plan_undo(edit *b) {
    val *batch=by_id(b->history,b->req->id,NULL);
    if (!batch) return fail(b,"not_found",-1,0);
    if (yyjson_mut_get_bool(prop(batch,"undone")) || yyjson_mut_equals_str(prop(batch,"op"),"phrase-move"))
        return fail(b,"conflict",-1,0);
    val *changes=prop(batch,"changes");
    for (size_t i=yyjson_mut_arr_size(changes); i--;) {
        val *change=yyjson_mut_arr_get(changes,i);
        val *before=prop(change,"before"), *after=prop(change,"after"), *cur;
        bool phrase=!before && !after;
        if (phrase) {
            before=prop(change,"phrase_before");
            after=prop(change,"phrase_after");
            if (!before && !after) return fail(b,"conflict",(int)i,0);
            val *v=by_id(b->phrases,id_of(before ? before : after),NULL);
            cur=v ? yyjson_mut_val_mut_copy(b->doc,v) : NULL;
            if (v && !cur) return false;
        } else {
            val *name=prop(before ? before : after,"word");
            const char *word=yyjson_mut_get_str(name);
            if (!word || !*word || strlen(word)!=yyjson_mut_get_len(name))
                return fail(b,"conflict",(int)i,0);
            cur=copy_word(b,word);
            if (!cur && zc_custom_lookup(b->original,word)) return false;
        }
        if (!!cur!=!!after || (cur && !phrase && !same_readings(cur,after)))
            return fail(b,"conflict",(int)i,0);
        val *restore=before ? yyjson_mut_val_mut_copy(b->doc,before) : NULL;
        if ((before && !restore) || !add_change(b,phrase,cur,restore)) return false;
    }
    return put(b,batch,"undone",yyjson_mut_true(b->doc));
}

static bool plan(edit *b) {
    const zc_custom_request *q=b->req;
    if (q->op==ZC_CUSTOM_UNDO) {
        if (!plan_undo(b)) return false;
    } else if (q->op>=ZC_CUSTOM_PHRASE_ADD) {
        return plan_phrases(b);
    } else {
        for (int i=0; i<(int)q->count; ++i)
            if (!plan_word(b,i)) return false;
        yyjson_mut_arr_iter it=yyjson_mut_arr_iter_with(b->changes);
        val *c;
        while ((c=yyjson_mut_arr_iter_next(&it))) {
            val *old=prop(c,"before"), *after=prop(c,"after");
            if (old && after && same_readings(old,after)) yyjson_mut_arr_iter_remove(&it);
        }
    }
    size_t n=yyjson_mut_arr_size(b->words);
    if (b->added && n>ZC_CUSTOM_WORDS) return fail(b,"over_limit",-1,ZC_CUSTOM_WORDS);
    if (b->added && b->added>ZC_CUSTOM_WORDS-n) {
        b->result.attempted=b->added;
        b->result.left=(int)(ZC_CUSTOM_WORDS-n);
        return fail(b,"limit_words",-1,ZC_CUSTOM_WORDS);
    }
    return true;
}

static bool apply_change(edit *b, val *c, uint64_t batch) {
    val *after=prop(c,"after"), *before=prop(c,"before");
    bool phrase=!before && !after;
    if (phrase) {
        before=prop(c,"phrase_before");
        after=prop(c,"phrase_after");
    }
    val **list=phrase ? &b->phrases : &b->words;
    if (!*list) {
        *list=yyjson_mut_arr(b->doc);
        if (!put(b,b->root,phrase ? "phrases" : "words",*list)) return false;
    }
    if (after) {
        if (!put(b,after,"batch",yyjson_mut_uint(b->doc,batch))) return false;
        val *item=yyjson_mut_val_mut_copy(b->doc,after);
        if (!item) return false;
        if (!phrase) {
            val *word=prop(after,"word"), *v;
            size_t i,n;
            yyjson_mut_arr_foreach(*list,i,n,v) {
                if (yyjson_mut_equals(prop(v,"word"),word))
                    return yyjson_mut_arr_replace(*list,i,item)!=NULL;
            }
        }
        return yyjson_mut_arr_append(*list,item);
    }
    yyjson_mut_arr_iter it=yyjson_mut_arr_iter_with(*list);
    val *v;
    while ((v=yyjson_mut_arr_iter_next(&it))) {
        if (phrase ? id_of(v)==id_of(before) : yyjson_mut_equals(prop(v,"word"),prop(before,"word")))
            yyjson_mut_arr_iter_remove(&it);
    }
    return true;
}

static bool commit(edit *b, zc_custom **next) {
    const zc_custom_request *q=b->req;
    if (!yyjson_mut_arr_size(b->changes) && !yyjson_mut_is_null(b->changes) && q->op!=ZC_CUSTOM_UNDO)
        return true;
    if (!b->history) {
        b->history=yyjson_mut_arr(b->doc);
        if (!put(b,b->root,"batches",b->history)) return false;
    }
    uint64_t id=id_of(yyjson_mut_arr_get_last(b->history))+1;
    val *batch=yyjson_mut_obj(b->doc);
    if (!yyjson_mut_obj_add_uint(b->doc,batch,"id",id) ||
        !yyjson_mut_obj_add_sint(b->doc,batch,"time",q->time) ||
        !yyjson_mut_obj_add_str(b->doc,batch,"op",operations[q->op]) ||
        !yyjson_mut_obj_add_str(b->doc,batch,"source",q->source) ||
        (q->op==ZC_CUSTOM_UNDO && q->id && !yyjson_mut_obj_add_uint(b->doc,batch,"undo_of",q->id)) ||
        !put(b,batch,"changes",b->changes)) return false;
    size_t i,n;
    val *c;
    yyjson_mut_arr_foreach(b->changes,i,n,c) if (!apply_change(b,c,id)) return false;
    if (!yyjson_mut_arr_append(b->history,batch)) return false;
    size_t count=yyjson_mut_arr_size(b->history);
    if (count>ZC_CUSTOM_HISTORY && !yyjson_mut_arr_remove_range(b->history,0,count-ZC_CUSTOM_HISTORY)) return false;
    if (!put(b,b->root,"version",yyjson_mut_uint(b->doc,zc_custom_version(b->original)+1))) return false;
    yyjson_doc *d=yyjson_mut_doc_imut_copy(b->doc,NULL);
    if (!d || zc_custom_from_doc(d,next)!=ZC_STORE_OK) return false;
    b->result.changed=true;
    b->result.batch=id;
    return true;
}

zc_custom_result zc_custom_edit(const zc_custom *v, const zc_custom_request *q, zc_custom **next) {
    edit b={.original=v,.req=q,.result.item=-1};
    if (next) *next=NULL;
    if (!q || !next || (unsigned)q->op>ZC_CUSTOM_PHRASE_MOVE || !q->source)
        return (zc_custom_result){.error="invalid",.item=-1};
    if (q->op!=ZC_CUSTOM_UNDO && q->op!=ZC_CUSTOM_PHRASE_MOVE) {
        if (!q->count) return (zc_custom_result){.error="empty",.item=-1};
        if (q->count>ZC_CUSTOM_BATCH) return (zc_custom_result){.error="limit_batch",.item=-1,.limit=ZC_CUSTOM_BATCH};
        if (!q->items || (q->op==ZC_CUSTOM_SET_READINGS && q->count!=1))
            return (zc_custom_result){.error="invalid",.item=-1};
    }
    b.doc=v ? yyjson_doc_mut_copy(v->doc,NULL) : yyjson_mut_doc_new(NULL);
    if (!b.doc) goto failed;
    if (v) b.root=yyjson_mut_doc_get_root(b.doc);
    else {
        b.root=yyjson_mut_obj(b.doc);
        yyjson_mut_doc_set_root(b.doc,b.root);
        if (!yyjson_mut_obj_add_uint(b.doc,b.root,"format",ZC_CUSTOM_FORMAT)) goto failed;
    }
    b.words=prop(b.root,"words");
    b.phrases=prop(b.root,"phrases");
    b.history=prop(b.root,"batches");
    b.changes=yyjson_mut_arr(b.doc);
    if (!b.changes || !plan(&b) || !commit(&b,next)) goto failed;
    yyjson_mut_doc_free(b.doc);
    return b.result;
failed:
    yyjson_mut_doc_free(b.doc);
    if (!b.result.error) b.result.error="no_memory";
    return b.result;
}

static bool sync_change(zc_personal *p, json *change) {
    json *before=yyjson_obj_get(change,"before"), *after=yyjson_obj_get(change,"after");
    if (!yyjson_is_obj(before) && !yyjson_is_obj(after)) return true;
    const char *word=yyjson_get_str(yyjson_obj_get(yyjson_is_obj(after) ? after : before,"word"));
    if (!word || !*word) return false;
    if (zc_custom_is_english(word)) return true;
    size_t len=zc_custom_han_length(word);
    if (!len) return false;
    if (!yyjson_is_obj(after)) return zc_unlearn(p,word,false);
    if (!drop(p,TOMBS,word)) return false;
    json *prior=yyjson_obj_get(before,"readings"), *added=yyjson_obj_get(after,"readings"), *item;
    size_t i,n;
    yyjson_arr_foreach(added,i,n,item) {
        const char *key=yyjson_get_str(item);
        if (!key || strlen(key)!=yyjson_get_len(item)) return false;
        size_t j,m;
        json *old;
        bool known=false;
        yyjson_arr_foreach(prior,j,m,old) if (yyjson_equals_str(old,key)) { known=true; break; }
        if (known) continue;
        zc_syllable s[ZC_CUSTOM_LENGTH];
        if (!zc_custom_parse(key,s,len) || !zc_learn_custom(p,word,key,s,len)) return false;
    }
    return true;
}

zc_custom_result zc_personal_edit_custom(zc_personal *p, const zc_custom_request *req) {
    if (!p || p->writing) return (zc_custom_result){.error="invalid",.item=-1};
    zc_custom *v=NULL;
    zc_custom_result result=zc_custom_edit(p->custom,req,&v);
    if (!v) return result;
    json *history=yyjson_obj_get(yyjson_doc_get_root(v->doc),"batches");
    json *changes=yyjson_obj_get(yyjson_arr_get_last(history),"changes"), *c;
    const zc_custom *old=p->custom;
    uint64_t serial=p->serial;
    p->writing=true;
    p->custom=v;
    size_t i,n;
    yyjson_arr_foreach(changes,i,n,c) {
        if (!sync_change(p,c)) { p->failed=true; break; }
    }
    if (!finish(p,serial,NULL)) {
        p->custom=old;
        zc_custom_free(v);
        return (zc_custom_result){.error="invalid",.item=-1};
    }
    zc_custom_free(p->owned_custom);
    p->owned_custom=v;
    ++p->revision;
    return result;
}
