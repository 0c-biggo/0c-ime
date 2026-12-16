// 管理指令和按鍵操作都經過同一個引擎。回覆中的文字借用請求或修改後的詞庫。
#include "vocab.h"
#include "custom_internal.h"
#include "scalar.h"
#include <inttypes.h>
#include <stdlib.h>
#include <string.h>

static field *get(field *obj, const char *key) {
    field *v=yyjson_obj_get(obj,key);
    return yyjson_is_null(v) ? NULL : v;
}

static const char *str(field *obj, const char *key) {
    const char *s=yyjson_get_str(get(obj,key));
    return s ? s : "";
}

static field *history(const zc_custom *v) {
    return v ? get(yyjson_doc_get_root(v->doc),"batches") : NULL;
}

static field *find_batch(const zc_custom *v, uint64_t id) {
    size_t i,n;
    field *b;
    yyjson_arr_foreach(history(v),i,n,b)
        if (yyjson_get_uint(get(b,"id"))==id) return b;
    return NULL;
}

static bool preview(doc *d, value *arr, field *change) {
    field *word=get(change,"after");
    if (!word) word=get(change,"before");
    if (word) return yyjson_mut_arr_add_str(d,arr,str(word,"word"));
    field *phrase=get(change,"phrase_after");
    if (!phrase) phrase=get(change,"phrase_before");
    if (!phrase) return true;
    const char *s=str(phrase,"text"), *p=s, *end=s+strlen(s);
    for (size_t i=0; i<20 && p<end; ++i) {
        uint32_t r;
        if (!zc_next_scalar(&p,end,&r)) return false;
    }
    if (p==end) return yyjson_mut_arr_add_str(d,arr,s);
    const char *shortened=zc_vocab_format(d,"%.*s…",(int)(p-s),s);
    return shortened && yyjson_mut_arr_add_str(d,arr,shortened);
}

static bool batch(doc *d, value *o, field *b, bool summary) {
    field *changes=get(b,"changes");
    uint64_t undo=yyjson_get_uint(get(b,"undo_of"));
    if (!o || !b || !yyjson_mut_obj_add_uint(d,o,"id",yyjson_get_uint(get(b,"id"))) ||
        !yyjson_mut_obj_add_sint(d,o,"time",yyjson_get_sint(get(b,"time"))) ||
        !yyjson_mut_obj_add_str(d,o,"op",str(b,"op")) || !yyjson_mut_obj_add_str(d,o,"source",str(b,"source")) ||
        (undo && !yyjson_mut_obj_add_uint(d,o,"undo_of",undo)) ||
        (yyjson_get_bool(get(b,"undone")) && !yyjson_mut_obj_add_true(d,o,"undone"))) return false;
    size_t i,n;
    field *change;
    if (summary) {
        value *words=yyjson_mut_obj_add_arr(d,o,"preview");
        if (!words || !yyjson_mut_obj_add_uint(d,o,"count",yyjson_arr_size(changes))) return false;
        yyjson_arr_foreach(changes,i,n,change) {
            if (yyjson_mut_arr_size(words)==5) break;
            if (!preview(d,words,change)) return false;
        }
        return true;
    }
    if (!changes) return yyjson_mut_obj_add_null(d,o,"changes");
    value *details=yyjson_mut_obj_add_arr(d,o,"changes");
    if (!details) return false;
    yyjson_arr_foreach(changes,i,n,change) {
        value *item=yyjson_mut_arr_add_obj(d,details);
        static const char *const keys[]={"before","after","phrase_before","phrase_after"};
        if (!item) return false;
        for (size_t k=0; k<4; ++k) {
            field *v=get(change,keys[k]);
            if (v && !zc_vocab_entry(d,yyjson_mut_obj_add_obj(d,item,keys[k]),v,k>=2)) return false;
        }
    }
    return true;
}

bool zc_vocab_error(doc *d, value *o, zc_custom_result r, const char *text, const char *msg) {
    value *e=yyjson_mut_obj_add_obj(d,o,"error");
    return e && msg && yyjson_mut_obj_add_str(d,e,"code",r.error) &&
        yyjson_mut_obj_add_sint(d,e,"item",r.item) && yyjson_mut_obj_add_str(d,e,"message",msg) &&
        (!text || !*text || yyjson_mut_obj_add_str(d,e,"text",text)) &&
        (!r.limit || yyjson_mut_obj_add_sint(d,e,"limit",r.limit)) &&
        (!r.left || yyjson_mut_obj_add_sint(d,e,"left",r.left));
}

static bool batches(doc *d, value *o, const zc_custom *v, uint64_t id) {
    if (id) {
        field *b=find_batch(v,id);
        if (!b) return zc_vocab_error(d,o,(zc_custom_result){.error="not_found",.item=-1},NULL,"找不到這個批次");
        return batch(d,yyjson_mut_obj_add_obj(d,o,"batch"),b,false);
    }
    field *list=history(v);
    if (!yyjson_arr_size(list)) return true;
    value *arr=yyjson_mut_obj_add_arr(d,o,"batches");
    if (!arr) return false;
    size_t i,n;
    field *b;
    yyjson_arr_foreach(list,i,n,b) {
        value *entry=yyjson_mut_obj(d);
        if (!batch(d,entry,b,true) || !yyjson_mut_arr_prepend(arr,entry)) return false;
    }
    return true;
}

static bool undo_error(doc *d, value *o, const zc_custom *v, uint64_t id, zc_custom_result r) {
    field *b=find_batch(v,id);
    const char *msg=NULL,*word=NULL;
    if (!b) msg=zc_vocab_format(d,"找不到批次 %" PRIu64 "（只保留最近 %d 批）",id,ZC_CUSTOM_HISTORY);
    else if (yyjson_get_bool(get(b,"undone"))) msg=zc_vocab_format(d,"批次 %" PRIu64 " 已經復原過",id);
    else if (r.item<0) msg="片語排序不能整批復原";
    else {
        field *change=yyjson_arr_get(get(b,"changes"),(size_t)r.item);
        field *w=get(change,"before");
        if (!w) w=get(change,"after");
        if (w) {
            word=str(w,"word");
            msg=zc_vocab_format(d,"「%s」在這批之後又改過，不能整批復原",word);
        } else {
            field *p=get(change,"phrase_before");
            if (!p) p=get(change,"phrase_after");
            msg=zc_vocab_format(d,"片語 %" PRIu64 " 在這批之後又改過，不能整批復原",yyjson_get_uint(get(p,"id")));
        }
    }
    return zc_vocab_error(d,o,r,word,msg);
}

static bool edit_error(doc *d, value *o, const zc_custom *v, field *req,
                       const zc_custom_request *q, zc_custom_result r) {
    const char *msg=NULL,*word=NULL;
    const char *code=r.error;
    if (!strcmp(code,"limit_batch"))
        msg=zc_vocab_format(d,"一次最多修改 %d 筆，這次有 %zu 筆；請分批進行",r.limit,q->count);
    else if (!strcmp(code,"over_limit"))
        msg=zc_vocab_format(d,"自訂詞彙檔有 %zu 個詞，超過上限 %d，在刪到上限以內之前不能新增",zc_custom_stored(v),r.limit);
    else if (!strcmp(code,"limit_words"))
        msg=zc_vocab_format(d,"自訂詞最多 %d 個，目前 %zu 個，這次要新增 %zu 個，只剩 %d 個空位",r.limit,zc_custom_stored(v),r.attempted,r.left);
    else if (!strcmp(code,"limit_phrases")) {
        size_t count=v ? yyjson_arr_size(get(yyjson_doc_get_root(v->doc),"phrases")) : 0;
        msg=zc_vocab_format(d,"「我的片語」最多 %d 則，目前 %zu 則，這次要加 %zu 則",r.limit,count,q->count);
    } else if (!strcmp(code,"empty") && r.item<0) msg="沒有要修改的項目";
    else if (!strcmp(code,"no_memory") || !strcmp(code,"invalid")) return false;
    else if (q->op==ZC_CUSTOM_UNDO) return undo_error(d,o,v,q->id,r);
    else if (q->op==ZC_CUSTOM_PHRASE_MOVE || q->op==ZC_CUSTOM_PHRASE_REMOVE) {
        uint64_t id=q->op==ZC_CUSTOM_PHRASE_MOVE ? q->id : q->items[r.item].id;
        msg=zc_vocab_format(d,"沒有編號 %" PRIu64 " 的片語",id);
    } else if (q->op==ZC_CUSTOM_PHRASE_ADD) {
        const char *s=q->items[r.item].word;
        if (!strcmp(code,"empty")) {
            word=s;
            msg=zc_vocab_format(d,"第 %d 則片語是空的",r.item+1);
        } else {
            size_t count=0;
            for (; *s; ++s) count+=(*s&0xc0)!=0x80;
            msg=zc_vocab_format(d,"第 %d 則片語有 %zu 個字，最多 %d 字",r.item+1,count,r.limit);
        }
    } else {
        const char *raw=q->items[r.item].word;
        size_t runes;
        word=zc_vocab_trim(d,raw,false,&runes);
        if (!word) return false;
        if (!strcmp(code,"not_found")) {
            if (q->op==ZC_CUSTOM_SET_READINGS) word=raw;
            msg=zc_vocab_format(d,"「%s」不在自訂詞彙裡",word);
        } else if (!strcmp(code,"conflict")) {
            msg=zc_vocab_format(d,"「%s」剛被修改過（可能是 AI 助手或另一個視窗），已換成最新的內容，請再改一次",word);
        } else {
            field *item=q->op==ZC_CUSTOM_ADD ? yyjson_arr_get(get(req,"words"),(size_t)r.item) : req;
            field *name=get(item,q->op==ZC_CUSTOM_ADD ? "word" : "text");
            msg=zc_vocab_problem(d,name,get(item,"readings"),(size_t)r.item,r.attempted);
        }
    }
    return zc_vocab_error(d,o,r,word,msg);
}

// 先檢查欄位型別再交給核心，損毀的請求不能先套用其中幾筆。
static bool valid_array(field *arr, bool ids) {
    if (!arr) return true;
    if (!yyjson_is_arr(arr)) return false;
    field *v;
    size_t i,n;
    yyjson_arr_foreach(arr,i,n,v) {
        if (yyjson_is_null(v)) continue;
        if (ids ? !yyjson_is_uint(v) : !yyjson_is_str(v) || strlen(yyjson_get_str(v))!=yyjson_get_len(v))
            return false;
    }
    return true;
}

static bool valid_request(field *req) {
    field *id=get(req,"id"), *batch_id=get(req,"batch"), *undo=get(req,"undo");
    if ((id && !yyjson_is_uint(id)) || (batch_id && !yyjson_is_uint(batch_id)) || (undo && !yyjson_is_uint(undo)) ||
        !zc_ipc_string(req,"source") || !zc_ipc_string(req,"text") ||
        !valid_array(get(req,"texts"),false) || !valid_array(get(req,"ids"),true) ||
        !valid_array(get(req,"readings"),false) || !valid_array(get(req,"expect"),false)) return false;
    field *words=get(req,"words"), *item;
    if (words && !yyjson_is_arr(words)) return false;
    size_t i,n;
    yyjson_arr_foreach(words,i,n,item) {
        if ((!yyjson_is_obj(item) && !yyjson_is_null(item)) || !zc_ipc_string(item,"word") ||
            !valid_array(get(item,"readings"),false)) return false;
    }
    return true;
}

static const char **strings(field *arr) {
    // expect=[] 表示目前不得有任何讀音，與欄位省略不同。
    const char **out=calloc(yyjson_arr_size(arr)+1,sizeof(*out));
    if (!out) return NULL;
    size_t i,n;
    field *s;
    yyjson_arr_foreach(arr,i,n,s) out[i]=yyjson_is_null(s) ? "" : yyjson_get_str(s);
    return out;
}

static bool read_word(field *word, const char *name, zc_custom_item *item) {
    item->word=str(word,name);
    field *arr=get(word,"readings");
    item->count=yyjson_arr_size(arr);
    if (item->count) item->readings=strings(arr);
    return !item->count || item->readings;
}

static bool fill_items(field *req, field *arr, zc_custom_request *q, zc_custom_item *items) {
    if (q->op==ZC_CUSTOM_SET_READINGS) {
        field *expect=get(req,"expect");
        q->expected=yyjson_arr_size(expect);
        if (expect && !(q->expect=strings(expect))) return false;
        return read_word(req,"text",items);
    }
    size_t i,n;
    field *v;
    yyjson_arr_foreach(arr,i,n,v) {
        if (q->op==ZC_CUSTOM_ADD) {
            if (!read_word(v,"word",items+i)) return false;
        } else if (q->op==ZC_CUSTOM_PHRASE_REMOVE) items[i].id=yyjson_get_uint(v);
        else items[i].word=yyjson_is_null(v) ? "" : yyjson_get_str(v);
    }
    return true;
}

bool zc_vocab_command(doc *d, value *o, zc_engine *engine, const char *op, field *req, zc_ipc_edit *changed) {
    zc_custom_request q={.source=zc_ipc_string(req,"source")};
    if (!valid_request(req) || !zc_ipc_number(req,"to",&q.to)) return false;
    if (!strcmp(op,"status") || !strcmp(op,"list") || !strcmp(op,"phrases")) return true;
    if (!strcmp(op,"rank") || !strcmp(op,"annotate"))
        return zc_vocab_query(d,o,engine,!strcmp(op,"rank"),req);
    q.id=yyjson_get_uint(get(req,"batch"));
    if (!strcmp(op,"batches")) return batches(d,o,zc_engine_custom(engine),q.id);
    if (!strcmp(op,"learned") || !strcmp(op,"forgotten") || !strcmp(op,"keep") ||
        !strcmp(op,"forget") || !strcmp(op,"unlearn") || !strcmp(op,"relearn") || !strcmp(op,"learned-undo"))
        return zc_vocab_learning(d,o,engine,op,req,changed);
    field *arr=NULL;
    if (!strcmp(op,"add")) { q.op=ZC_CUSTOM_ADD; arr=get(req,"words"); }
    else if (!strcmp(op,"remove")) { q.op=ZC_CUSTOM_REMOVE; arr=get(req,"texts"); }
    else if (!strcmp(op,"readings")) q.op=ZC_CUSTOM_SET_READINGS;
    else if (!strcmp(op,"undo")) q.op=ZC_CUSTOM_UNDO;
    else if (!strcmp(op,"phrase-add")) { q.op=ZC_CUSTOM_PHRASE_ADD; arr=get(req,"texts"); }
    else if (!strcmp(op,"phrase-remove")) { q.op=ZC_CUSTOM_PHRASE_REMOVE; arr=get(req,"ids"); }
    else if (!strcmp(op,"phrase-move")) { q.op=ZC_CUSTOM_PHRASE_MOVE; q.id=yyjson_get_uint(get(req,"id")); }
    else return zc_vocab_error(d,o,(zc_custom_result){.error="unknown_op",.item=-1},NULL,
                            zc_vocab_format(d,"未知的詞彙指令：%s",op));

    q.count=q.op==ZC_CUSTOM_SET_READINGS ? 1 : yyjson_arr_size(arr);
    // 超過單批上限時只把筆數交給核心回報錯誤，不配置整份項目。
    size_t count=q.count>ZC_CUSTOM_BATCH ? 0 : q.count;
    zc_custom_item *items=count ? calloc(count,sizeof(*items)) : NULL;
    q.items=items;
    bool ok=!count || (items && fill_items(req,arr,&q,items));
    if (ok) ok=zc_vocab_apply(d,o,engine,req,q,changed);
    if (items) for (size_t i=0; i<count; ++i) free((void *)items[i].readings);
    free(items);
    free((void *)q.expect);
    return ok;
}

bool zc_vocab_apply(doc *d, value *o, zc_engine *engine, field *req, zc_custom_request q, zc_ipc_edit *changed) {
    zc_custom_result r=zc_engine_edit_custom(engine,q);
    const zc_custom *v=zc_engine_custom(engine);
    if (r.error) return edit_error(d,o,v,req,&q,r);
    if (!r.changed) return true;
    *changed=ZC_VOCAB_EDIT;
    return yyjson_mut_obj_add_true(d,o,"changed") &&
        batch(d,yyjson_mut_obj_add_obj(d,o,"batch"),yyjson_arr_get_last(history(v)),false);
}
