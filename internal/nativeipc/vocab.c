#include "ipc.h"
// 管理頁讀取原始欄位，只有已索引的詞會出現在分頁內。
#include "vocab.h"
#include "custom_internal.h"
#include "scalar.h"
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static const char *text(field *v) {
    return yyjson_is_str(v) ? yyjson_get_str(v) : "";
}

const char *zc_vocab_format(doc *d, const char *format, ...) {
    va_list args;
    va_start(args,format);
    int n=vsnprintf(NULL,0,format,args);
    va_end(args);
    if (n<0 || n>ZC_IPC_MAX_FRAME) return NULL;
    char *buf=malloc((size_t)n+1);
    if (!buf) return NULL;
    va_start(args,format);
    vsnprintf(buf,(size_t)n+1,format,args);
    va_end(args);
    value *msg=yyjson_mut_strncpy(d,buf,(size_t)n);
    free(buf);
    return yyjson_mut_get_str(msg);
}

// 查詢詞面只去掉頭尾空白，讀音則把音節之間的空白合併成一個。
char *zc_vocab_trim(doc *d, const char *raw, bool join, size_t *count) {
    value *copy=yyjson_mut_strcpy(d,raw);
    if (!copy) return NULL;
    char *out=(char *)yyjson_mut_get_str(copy);
    const char *end=raw+strlen(raw), *first=NULL;
    size_t used=0, n=0;
    bool space=false;
    *count=0;
    while (raw<end) {
        const char *p=raw;
        uint32_t r;
        if (!zc_next_scalar(&raw,end,&r)) return NULL;
        if (zc_is_space(r)) { space=true; ++n; continue; }
        if (!first) { first=p; n=0; }
        if (join) {
            if (space && used) out[used++]=' ';
            memcpy(out+used,p,raw-p);
            used+=raw-p;
        } else used=(size_t)(raw-first);
        *count=++n;
        space=false;
    }
    if (!join && first) memcpy(out,first,used);
    out[used]=0;
    return out;
}

const char *zc_vocab_problem(doc *d, field *word, field *readings, size_t index, size_t merged) {
    const char *raw=text(word);
    size_t length;
    const char *w=zc_vocab_trim(d,raw,false,&length);
    if (!w) return NULL;
    if (strlen(raw)!=yyjson_get_len(word)) return zc_vocab_format(d,"第 %zu 筆含有空字元",index+1);
    if (!length) return zc_vocab_format(d,"第 %zu 筆是空的",index+1);
    bool english=true;
    for (const unsigned char *p=(const unsigned char *)w; *p; ++p)
        if (*p<=' ' || *p>'~') { english=false; break; }
    if (length>ZC_CUSTOM_LENGTH)
        return zc_vocab_format(d,english ?
            "「%s」有 %zu 個字元，英文詞最多 %d 個；更長的內容請放「我的片語」" :
            "「%s」有 %zu 個字，自訂詞最多 %d 字；更長的內容請放「我的片語」",
            w,length,ZC_CUSTOM_LENGTH);
    const char *end=w+strlen(w);
    for (const char *p=w; p<end;) {
        const char *start=p;
        uint32_t r;
        if (!zc_next_scalar(&p,end,&r)) return NULL;
        if (english ? !strchr("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.",(int)r) : !zc_is_han(r))
            return zc_vocab_format(d,english ?
                "「%s」含有「%.*s」；英文詞只收英文字母、數字與 - _ .，其他文字請放「我的片語」" :
                "「%s」含有「%.*s」；自訂詞只收漢字，或由英文字母、數字與 - _ . 組成的英文詞，其他文字請放「我的片語」",
                w,(int)(p-start),start);
    }
    if (english && !zc_custom_is_english(w))
        return zc_vocab_format(d,"「%s」沒有英文字母；英文詞至少要有一個字母",w);
    if (!english && !yyjson_arr_size(readings)) return zc_vocab_format(d,"「%s」沒有讀音",w);
    size_t i,n,distinct=0;
    field *v;
    value *seen=yyjson_mut_obj(d);
    if (!seen) return NULL;
    yyjson_arr_foreach(readings,i,n,v) {
        size_t runes;
        char *key=zc_vocab_trim(d,text(v),true,&runes);
        if (!key) return NULL;
        if (english) {
            if (*key) return zc_vocab_format(d,"「%s」是英文詞，不需要讀音",w);
            continue;
        }
        size_t count=*key ? 1 : 0;
        for (const char *p=key; *p; ++p) if (*p==' ') ++count;
        const char *reading=zc_vocab_trim(d,text(v),false,&runes);
        if (!reading) return NULL;
        if (count!=length)
            return zc_vocab_format(d,"「%s」有 %zu 個字，讀音「%s」卻有 %zu 個音節",w,length,reading,count);
        for (char *p=key; *p;) {
            char *stop=strchr(p,' ');
            if (stop) *stop=0;
            zc_syllable syl;
            if (!zc_custom_parse(p,&syl,1))
                return zc_vocab_format(d,"「%s」的讀音「%s」中「%s」不是注音音節",w,reading,p);
            if (!stop) break;
            *stop=' ';
            p=stop+1;
        }
        if (!yyjson_mut_obj_get(seen,key)) {
            if (!yyjson_mut_obj_add_true(d,seen,key)) return NULL;
            ++distinct;
        }
    }
    if (distinct>ZC_CUSTOM_READINGS)
        return zc_vocab_format(d,"「%s」有 %zu 個讀音，同一個詞最多 %d 個",w,distinct,ZC_CUSTOM_READINGS);
    if (merged>ZC_CUSTOM_READINGS)
        return zc_vocab_format(d,"「%s」加上原有讀音共 %zu 個，同一個詞最多 %d 個",w,merged,ZC_CUSTOM_READINGS);
    return "詞面前後有空白";
}

static bool matches(field *item, const char *query, const char *key, size_t len) {
    if (!*query || strstr(text(yyjson_obj_get(item,"word")),query)) return true;
    size_t i,n;
    field *r;
    yyjson_arr_foreach(yyjson_obj_get(item,"readings"),i,n,r) {
        const char *s=text(r);
        if (!strncmp(s,key,len) && (!s[len] || s[len]==' ')) return true;
    }
    return false;
}

bool zc_vocab_entry(doc *d, value *o, field *item, bool phrase) {
    if (!o) return false;
    int64_t added=yyjson_get_sint(yyjson_obj_get(item,"added"));
    uint64_t batch=yyjson_get_uint(yyjson_obj_get(item,"batch"));
    if ((added && !yyjson_mut_obj_add_sint(d,o,"added",added)) ||
        (batch && !yyjson_mut_obj_add_uint(d,o,"batch",batch))) return false;
    if (phrase) {
        field *s=yyjson_obj_get(item,"text");
        return yyjson_mut_obj_add_uint(d,o,"id",yyjson_get_uint(yyjson_obj_get(item,"id"))) &&
            yyjson_mut_obj_add_strn(d,o,"text",text(s),yyjson_get_len(s));
    }
    field *source=yyjson_obj_get(item,"source");
    if (yyjson_get_len(source) && !yyjson_mut_obj_add_strn(d,o,"source",text(source),yyjson_get_len(source))) return false;
    if (!yyjson_mut_obj_add_str(d,o,"word",text(yyjson_obj_get(item,"word")))) return false;
    value *readings=yyjson_mut_obj_add_arr(d,o,"readings");
    if (!readings) return false;
    size_t i,n;
    field *r;
    yyjson_arr_foreach(yyjson_obj_get(item,"readings"),i,n,r)
        if (!yyjson_mut_arr_add_str(d,readings,text(r))) return false;
    return true;
}

bool zc_ipc_vocab(doc *d, value *reply, zc_engine *engine, field *req, zc_ipc_edit *changed) {
    const char *op=zc_ipc_string(req,"op"), *raw=zc_ipc_string(req,"query");
    int64_t offset,limit;
    if (!op || !raw || !zc_ipc_number(req,"offset",&offset) || !zc_ipc_number(req,"limit",&limit)) return false;
    if (offset<0) offset=0;
    if (limit<=0 || limit>1000) limit=1000;
    bool list=!strcmp(op,"list"), phrases=!strcmp(op,"phrases") || !strncmp(op,"phrase-",7);
    value *o=yyjson_mut_obj_add_obj(d,reply,"vocab");
    if (!o || !zc_vocab_command(d,o,engine,op,req,changed)) return false;
    // 寫入成功後舊詞庫已經失效，狀態和片語要從新版本讀取。
    const zc_custom *v=zc_engine_custom(engine);
    size_t stored=zc_custom_stored(v);
#ifdef ZC_PRODUCT_ZIGEN
    // 字根的詞彙頁管理沒有讀音的片語，狀態列、watch 和離線命令共用這個數量。
    size_t count=v ? v->root_count : 0, capacity=ZC_CUSTOM_PHRASES;
#else
    size_t count=zc_custom_count(v), capacity=ZC_CUSTOM_WORDS;
#endif
    if (!yyjson_mut_obj_add_bool(d,o,"ok",!yyjson_mut_obj_get(o,"error")) ||
        !yyjson_mut_obj_add_uint(d,o,"version",zc_custom_version(v)) ||
        !yyjson_mut_obj_add_uint(d,o,"count",count) ||
        !yyjson_mut_obj_add_uint(d,o,"limit",capacity) ||
        (stored && !yyjson_mut_obj_add_uint(d,o,"stored",stored))) return false;
    if (!v) return true;
    field *root=yyjson_doc_get_root(v->doc), *item;
    size_t i,n;
    if (phrases && yyjson_arr_size(yyjson_obj_get(root,"phrases"))) {
        value *arr=yyjson_mut_obj_add_arr(d,o,"phrases");
        if (!arr) return false;
        yyjson_arr_foreach(yyjson_obj_get(root,"phrases"),i,n,item)
            if (!zc_vocab_entry(d,yyjson_mut_arr_add_obj(d,arr),item,true)) return false;
    }
    if (!list && stored==zc_custom_count(v)) return true;
    size_t runes;
    const char *query=zc_vocab_trim(d,raw,false,&runes), *key=zc_vocab_trim(d,raw,true,&runes);
    if (!query || !key) return false;
    size_t len=strlen(key);
    int64_t total=0;
    value *words=NULL, *notes=NULL;
    yyjson_arr_foreach(yyjson_obj_get(root,"words"),i,n,item) {
        if (v->issues[i]!=ZC_INDEXED) {
            if (!notes && !(notes=yyjson_mut_obj_add_arr(d,o,"notes"))) return false;
            const char *message;
            if (v->issues[i]==ZC_OVER_LIMIT) {
                message=zc_vocab_format(d,"自訂詞超過上限 %d，第 %zu 筆以後沒有使用",ZC_CUSTOM_WORDS,i+1);
            } else if (v->issues[i]==ZC_DUPLICATE_WORD) {
                message=zc_vocab_format(d,"「%s」重複出現，只使用第一筆",text(yyjson_obj_get(item,"word")));
            } else {
                const char *problem=zc_vocab_problem(d,yyjson_obj_get(item,"word"),yyjson_obj_get(item,"readings"),i,0);
                if (!problem) return false;
                message=zc_vocab_format(d,"沒有使用：%s",problem);
            }
            if (!message || !yyjson_mut_arr_add_str(d,notes,message)) return false;
            if (v->issues[i]==ZC_OVER_LIMIT) break;
            continue;
        }
        if (!list || !matches(item,query,key,len)) continue;
        ++total;
        if (total<=offset || total-offset>limit) continue;
        if (!words && !(words=yyjson_mut_obj_add_arr(d,o,"words"))) return false;
        if (!zc_vocab_entry(d,yyjson_mut_arr_add_obj(d,words),item,false)) return false;
    }
    return !total || yyjson_mut_obj_add_sint(d,o,"total",total);
}
