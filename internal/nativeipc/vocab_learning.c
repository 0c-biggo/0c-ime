#include "vocab.h"
#include <stdlib.h>
#include <string.h>

static bool learned(doc *d, value *o, const zc_personal *model) {
    zc_learned *rows;
    size_t n;
    if (!zc_learned_list(model,&rows,&n)) return false;
    value *arr=n ? yyjson_mut_obj_add_arr(d,o,"learned") : NULL;
    bool ok=!n || arr;
    for (size_t i=0; ok && i<n; ++i) {
        const zc_learned *r=rows+i;
        value *v=yyjson_mut_arr_add_obj(d,arr);
        ok=v && yyjson_mut_obj_add_strn(d,v,"word",r->word.surface,r->word.bytes) &&
            yyjson_mut_obj_add_str(d,v,"reading",r->reading) &&
            yyjson_mut_obj_add_str(d,v,"kind",r->phrase ? "phrase" : "reading") &&
            yyjson_mut_obj_add_uint(d,v,"uses",r->uses) && yyjson_mut_obj_add_bool(d,v,"vocab",r->custom);
    }
    free(rows);
    return ok;
}

static bool forgotten(doc *d, value *o, const zc_personal *model, bool list) {
    const char **words;
    size_t n;
    if (!zc_forgotten_list(model,&words,&n)) return false;
    bool ok=!n || yyjson_mut_obj_add_uint(d,o,"forgotten_count",n);
    if (ok && n && list) {
        value *arr=yyjson_mut_obj_add_arr(d,o,"forgotten");
        ok=arr!=NULL;
        for (size_t i=0; ok && i<n; ++i) ok=yyjson_mut_arr_add_str(d,arr,words[i]);
    }
    free(words);
    return ok;
}

static const char *string(field *v) { return yyjson_is_str(v) ? yyjson_get_str(v) : ""; }

// 轉為自訂詞時保留晉升片語的讀音在前，只取前四個。找不到任何一筆就不改詞庫。
static bool keep(doc *d, value *o, zc_engine *engine, field *req, zc_ipc_edit *changed) {
    field *texts=yyjson_obj_get(req,"texts"), *v;
    size_t i,n=yyjson_arr_size(texts), count;
    zc_learned *rows;
    if (!zc_learned_list(zc_engine_personal(engine),&rows,&count)) return false;
    zc_custom_item *items=calloc(n+1,sizeof(*items));
    const char **keys=calloc(n+1,ZC_CUSTOM_READINGS*sizeof(*keys));
    bool ok=false;
    if (!items || !keys) goto done;
    yyjson_arr_foreach(texts,i,n,v) {
        const char *word=string(v);
        size_t len=strlen(word);
        const char **readings=keys+i*ZC_CUSTOM_READINGS;
        items[i]=(zc_custom_item){.word=word,.readings=readings};
        for (size_t j=0; j<count && items[i].count<ZC_CUSTOM_READINGS; ++j)
            if (rows[j].word.bytes==len && !memcmp(rows[j].word.surface,word,len))
                readings[items[i].count++]=rows[j].reading;
        if (!items[i].count) {
            ok=zc_vocab_error(d,o,(zc_custom_result){.error="not_found",.item=(int)i},word,
                              zc_vocab_format(d,"「%s」不是學到的詞",word));
            goto done;
        }
    }
    ok=zc_vocab_apply(d,o,engine,req,(zc_custom_request){
        .op=ZC_CUSTOM_ADD,.source="learned",.items=items,.count=n},changed);
done:
    free(rows);
    free(keys);
    free(items);
    return ok;
}

static bool modify(doc *d, value *o, zc_engine *engine, const char *op, field *req, zc_ipc_edit *changed) {
    if (!strcmp(op,"learned-undo")) {
        if (!zc_engine_learning_undo(engine,yyjson_get_uint(yyjson_obj_get(req,"undo"))))
            return zc_vocab_error(d,o,(zc_custom_result){.error="not_found",.item=-1},NULL,
                                  "已經無法復原（太久以前的操作，或輸入法引擎重新啟動過）");
    } else {
        field *texts=yyjson_obj_get(req,"texts"), *v;
        const char **words=calloc(yyjson_arr_size(texts)+1,sizeof(*words));
        if (!words) return false;
        size_t i,n,used=0;
        yyjson_arr_foreach(texts,i,n,v) {
            size_t length;
            const char *s=zc_vocab_trim(d,string(v),false,&length);
            if (!s) { free(words); return false; }
            if (length) words[used++]=s;
        }
        if (!used) {
            free(words);
            return zc_vocab_error(d,o,(zc_custom_result){.error="empty",.item=-1},NULL,"沒有選任何詞");
        }
        zc_learning_op action=!strcmp(op,"forget") ? ZC_BLOCK_LEARNED :
                              !strcmp(op,"relearn") ? ZC_ALLOW_LEARNED : ZC_REMOVE_LEARNED;
        uint64_t id=0;
        bool ok=zc_engine_learning(engine,action,words,used,&id);
        free(words);
        if (!ok || !id) return ok;
        *changed=ZC_LEARNING_EDIT;
        if (!yyjson_mut_obj_add_uint(d,o,"undo",id)) return false;
    }
    *changed=ZC_LEARNING_EDIT;
    return yyjson_mut_obj_add_true(d,o,"changed");
}

bool zc_vocab_learning(doc *d, value *o, zc_engine *engine, const char *op, field *req, zc_ipc_edit *changed) {
    if (!strcmp(op,"keep")) return keep(d,o,engine,req,changed);
    const zc_personal *model=zc_engine_personal(engine);
    bool list=!strcmp(op,"forgotten");
    if (!strcmp(op,"learned")) {
        if (!learned(d,o,model)) return false;
    } else if (!list && !modify(d,o,engine,op,req,changed)) return false;
    return forgotten(d,o,model,list);
}
