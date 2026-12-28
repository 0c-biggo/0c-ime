#include "codec.h"
#include <string.h>

static bool optional(doc *d, value *obj, const char *key, const char *s) {
    return !s || !*s || yyjson_mut_obj_add_str(d,obj,key,s);
}

static bool hint(doc *d, value *obj, const char *key, zc_hint h) {
    if (!h.text) return true;
    value *o=yyjson_mut_obj_add_obj(d,obj,key);
    return o && yyjson_mut_obj_add_uint(d,o,"start",h.start) &&
        yyjson_mut_obj_add_uint(d,o,"length",h.length) && yyjson_mut_obj_add_str(d,o,"text",h.text);
}

static bool candidates(doc *d, value *snap, const zc_snapshot *v) {
    if (!v->count) return true;
    value *o=yyjson_mut_obj_add_obj(d,snap,"candidates");
    if (!o || !yyjson_mut_obj_add_uint(d,o,"page",v->page) ||
        !yyjson_mut_obj_add_uint(d,o,"pages",v->pages) ||
        !yyjson_mut_obj_add_uint(d,o,"start",v->start) ||
        !yyjson_mut_obj_add_uint(d,o,"length",v->length) ||
        !yyjson_mut_obj_add_int(d,o,"highlight",v->highlight) ||
        (v->columns && !yyjson_mut_obj_add_uint(d,o,"columns",v->columns)) ||
        (v->step_keys && !yyjson_mut_obj_add_true(d,o,"step_keys")) ||
        (v->preview && !yyjson_mut_obj_add_true(d,o,"preview")) ||
        (v->auto_listed && !yyjson_mut_obj_add_true(d,o,"auto_listed")) ||
        !optional(d,o,"kind",v->kind) || !optional(d,o,"title",v->title)) return false;
    value *items=yyjson_mut_obj_add_arr(d,o,"items");
    if (!items) return false;
    for (size_t i=0; i<v->count; ++i) {
        value *item=yyjson_mut_arr_add_obj(d,items);
        if (!item || !yyjson_mut_obj_add_uint(d,item,"id",v->ids[i]) ||
            !yyjson_mut_obj_add_str(d,item,"text",v->items[i]) ||
            !optional(d,item,"label",v->labels[i]) || !optional(d,item,"note",v->notes[i]) ||
            (v->keys[i] && !(v->keys[i]==1 ? yyjson_mut_obj_add_str(d,item,"key","") :
                             v->keys[i]==' ' ? yyjson_mut_obj_add_str(d,item,"key","␣") :
                             yyjson_mut_obj_add_strncpy(d,item,"key",&v->keys[i],1)))) return false;
    }
    return true;
}

static bool nine(doc *d, value *snap, const zc_snapshot *v) {
    const zc_nine_readings *r=&v->nine;
    if (r->count) {
        value *o=yyjson_mut_obj_add_obj(d,snap,"nine_readings");
        if (!o || !yyjson_mut_obj_add_uint(d,o,"at",r->at) ||
            !yyjson_mut_obj_add_uint(d,o,"current",r->current) ||
            (r->pending && !yyjson_mut_obj_add_true(d,o,"pending")) ||
            (r->key && !yyjson_mut_obj_add_uint(d,o,"key",r->key))) return false;
        value *list=yyjson_mut_obj_add_arr(d,o,"readings");
        if (!list) return false;
        for (size_t i=0; i<r->count; ++i)
            if (!yyjson_mut_arr_add_strcpy(d,list,r->readings[i].text)) return false;
        if (r->keys[0]) {
            value *keys=yyjson_mut_obj_add_arr(d,o,"keys");
            if (!keys) return false;
            for (size_t i=0; i<r->count; ++i)
                if (!yyjson_mut_arr_add_uint(d,keys,r->keys[i])) return false;
        }
    }
    if (!v->nine_count) return true;
    value *list=yyjson_mut_obj_add_arr(d,snap,"nine_segments");
    if (!list) return false;
    for (size_t i=0; i<v->nine_count; ++i) {
        const zc_nine_segment *g=&v->nine_segments[i];
        value *o=yyjson_mut_arr_add_obj(d,list);
        if (!o || !yyjson_mut_obj_add_uint(d,o,"at",g->at) ||
            !yyjson_mut_obj_add_uint(d,o,"key",g->key) ||
            !yyjson_mut_obj_add_uint(d,o,"keys",g->keys) ||
            !yyjson_mut_obj_add_str(d,o,"reading",g->reading.text) ||
            !yyjson_mut_obj_add_bool(d,o,"anchor",g->anchor) ||
            !yyjson_mut_obj_add_bool(d,o,"fixed",g->fixed) ||
            (g->partial && !yyjson_mut_obj_add_true(d,o,"partial"))) return false;
    }
    return true;
}

bool zc_ipc_snapshot(doc *d, value *reply, const zc_snapshot *v) {
    value *o=yyjson_mut_obj_add_obj(d,reply,"snapshot");
    if (!o || !yyjson_mut_obj_add_uint(d,o,"revision",v->revision) ||
        !yyjson_mut_obj_add_bool(d,o,"handled",v->handled) ||
        !yyjson_mut_obj_add_str(d,o,"mode",v->english ? "english" : "zhuyin") ||
        !optional(d,o,"commit",v->commit) || !optional(d,o,"suggestion",v->suggestion) ||
        !hint(d,o,"reading_hint",v->reading_hint) || !hint(d,o,"suggestion_edit",v->suggestion_edit) ||
        (v->suggestion_right && !yyjson_mut_obj_add_str(d,o,"suggestion_key","Right")) ||
        (v->context_id && !yyjson_mut_obj_add_uint(d,o,"context_id",v->context_id))) return false;
    const struct { const char *name; bool enabled; } flags[]={
        {"english_autocomplete",v->english_autocomplete},{"english_pending",v->english_pending},
        {"english_can_start",v->english_can_start},{"personal_changed",v->personal_changed},
        {"vocab_changed",v->vocab_changed},{"forgot",v->forgot},{"caps_lock",v->caps_lock},
        {"full_width",v->full_width},{"caps_english",v->caps_english},{"output_simplified",v->output_simplified},{"bell",v->bell}
    };
    for (size_t i=0; i<sizeof(flags)/sizeof(*flags); ++i)
        if (flags[i].enabled && !yyjson_mut_obj_add_true(d,o,flags[i].name)) return false;
    value *cursor=yyjson_mut_obj_add_obj(d,o,"cursor");
    if (!cursor || !yyjson_mut_obj_add_uint(d,cursor,"rune",v->cursor) ||
        !yyjson_mut_obj_add_uint(d,cursor,"utf16",v->utf16)) return false;
    if (v->preedit_count) {
        value *list=yyjson_mut_obj_add_arr(d,o,"preedit");
        if (!list) return false;
        const char *p=v->preedit;
        size_t left=strlen(p);
        for (size_t i=0; i<v->preedit_count; ++i) {
            zc_preedit_segment g=v->preedit_segments[i];
            value *part=yyjson_mut_arr_add_obj(d,list);
            if (g.bytes>left || !part || !yyjson_mut_obj_add_strn(d,part,"text",p,g.bytes) ||
                !yyjson_mut_obj_add_str(d,part,"style",g.style) ||
                (g.unfinished && !yyjson_mut_obj_add_true(d,part,"unfinished"))) return false;
            p+=g.bytes;
            left-=g.bytes;
        }
        if (left) return false;
    }
    if (v->notice_count) {
        value *list=yyjson_mut_obj_add_arr(d,o,"notices");
        if (!list) return false;
        for (size_t i=0; i<v->notice_count; ++i)
            if (!yyjson_mut_arr_add_str(d,list,v->notices[i])) return false;
    }
    return candidates(d,o,v) && nine(d,o,v);
}
