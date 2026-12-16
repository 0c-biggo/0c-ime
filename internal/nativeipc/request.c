#include "codec.h"
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static field *get(field *obj, const char *key) {
    field *v=yyjson_obj_get(obj,key);
    return yyjson_is_null(v) ? NULL : v;
}

const char *zc_ipc_string(field *obj, const char *key) {
    field *v=get(obj,key);
    if (!v) return "";
    const char *s=yyjson_get_str(v);
    return s && strlen(s)==yyjson_get_len(v) ? s : NULL;
}

static bool boolean(field *obj, const char *key, bool *out) {
    field *v=get(obj,key);
    *out=yyjson_get_bool(v);
    return !v || yyjson_is_bool(v);
}

bool zc_ipc_number(field *obj, const char *key, int64_t *out) {
    field *v=get(obj,key);
    if (v && (!yyjson_is_int(v) || (yyjson_is_uint(v) && yyjson_get_uint(v)>INT64_MAX))) return false;
    *out=yyjson_get_sint(v);
    return true;
}

// index、to、length、columns 以 int64_t 讀入，再轉成 size_t。32 位元平台的 size_t 只有 32 位元，
// 超出的正值轉型後會變成另一個有效的索引或長度（例如 2^32+1 變成 1，選到別的候選），所以先擋下。
// 負值的意思由各動作決定（0 或 SIZE_MAX），照舊處理。
static bool fits_size(int64_t v) {
#if SIZE_MAX < INT64_MAX
    return v<=(int64_t)SIZE_MAX;
#else
    (void)v;
    return true;
#endif
}

static zc_action action(const char *type) {
    static const struct { const char *name; zc_action code; } names[]={
        {"key",ZC_KEY},{"context",ZC_CONTEXT},{"symbol",ZC_SYMBOL},{"backspace",ZC_BACKSPACE},
        {"cursor",ZC_MOVE},{"candidates",ZC_CANDIDATES},{"page",ZC_PAGE},{"select",ZC_SELECT},
        {"literal",ZC_LITERAL},{"complete",ZC_ACCEPT_COMPLETION},
        {"close",ZC_CLOSE},{"accept",ZC_ACCEPT},{"commit",ZC_COMMIT},{"cancel",ZC_CANCEL},
        {"forget",ZC_FORGET},{"unlearn",ZC_UNLEARN},{"fix",ZC_FIX},{"predict",ZC_PREDICT},
        {"undo_learn",ZC_UNDO_LEARN},{"pause",ZC_PAUSE},{"mode",ZC_MODE},{"toggle",ZC_TOGGLE},
        {"display",ZC_DISPLAY},{"caps_lock",ZC_CAPS_LOCK},{"nine_reading",ZC_NINE_READING}
    };
    for (size_t i=0; i<sizeof(names)/sizeof(*names); ++i)
        if (!strcmp(names[i].name,type)) return names[i].code;
    return ZC_UNHANDLED;
}

bool zc_ipc_request(field *obj, zc_request *out, bool *simplified) {
    if (!yyjson_is_obj(obj)) return false;
    const char *type=zc_ipc_string(obj,"type"), *key=zc_ipc_string(obj,"key");
    const char *word=zc_ipc_string(obj,"word"), *symbol=zc_ipc_string(obj,"symbol");
    field *context=get(obj,"context_id"), *nearby=get(obj,"near");
    int64_t index,to,length,columns;
    zc_request r={.group=zc_ipc_string(obj,"group")};
    if (!type || !key || !word || !symbol || !r.group ||
        !boolean(obj,"on",&r.on) || !boolean(obj,"private",&r.private_input) ||
        !boolean(obj,"digit_before",&r.digit_before) || !boolean(obj,"restore",&r.restore) ||
        !boolean(obj,"context_enabled",&r.context_enabled) || (context && !yyjson_is_uint(context)) ||
        !zc_ipc_number(obj,"index",&index) || !zc_ipc_number(obj,"to",&to) || !zc_ipc_number(obj,"length",&length) ||
        !zc_ipc_number(obj,"columns",&columns) || (nearby && !yyjson_is_arr(nearby)) ||
        !fits_size(index) || !fits_size(to) || !fits_size(length) || !fits_size(columns)) return false;
    r.digit_known=get(obj,"digit_before")!=NULL;
    r.context_id=yyjson_get_uint(context);
    *simplified=!strcmp(type,"output_simplified");
    r.action=action(type);
    r.key=key;
    r.length=length<0 ? 0 : (size_t)length;
    switch (r.action) {
    case ZC_KEY: if (!*key) r.action=ZC_UNHANDLED; break;
    case ZC_SYMBOL: r.key=symbol; break;
    case ZC_FIX: case ZC_NINE_READING:
        r.key=word;
        r.index=to<0 ? SIZE_MAX : (size_t)to;
        break;
    case ZC_FORGET: case ZC_UNLEARN: r.key=word; break;
    case ZC_MOVE: r.index=to<0 ? 0 : (size_t)to; break;
    case ZC_CANDIDATES: r.index=r.length; break;
    case ZC_DISPLAY: r.index=columns<0 ? 0 : (size_t)columns; break;
    case ZC_PAGE: case ZC_SELECT: r.index=index<0 ? SIZE_MAX : (size_t)index; break;
    case ZC_LITERAL:
        if (length<0) r.length=SIZE_MAX;
        r.key=word;
        break;
    case ZC_ACCEPT_COMPLETION: case ZC_COMMIT: r.key=word; break;
    default: break;
    }
    r.near_count=yyjson_arr_size(nearby);
    if (r.near_count) {
        zc_near_key *keys=calloc(r.near_count,sizeof(*keys));
        if (!keys) return false;
        size_t i,max;
        field *item;
        yyjson_arr_foreach(nearby,i,max,item) {
            field *cost=get(item,"cost");
            keys[i].symbol=zc_ipc_string(item,"symbol");
            if ((!yyjson_is_obj(item) && !yyjson_is_null(item)) || !keys[i].symbol ||
                (cost && !yyjson_is_num(cost))) { free(keys); return false; }
            keys[i].cost=yyjson_get_num(cost);
        }
        r.neighbors=keys;
    }
    *out=r;
    return true;
}
