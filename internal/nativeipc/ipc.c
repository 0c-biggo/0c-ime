#include "ipc.h"
#include "codec.h"
#include "api.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

struct zc_ipc_server {
    zc_engine *engine;
    zc_ipc_options opt;
    size_t connections, replies;
    uint64_t last_key, drain_started;
    bool draining, settings;
};

struct zc_ipc_client {
    zc_ipc_server *server;
    zc_api_status *api;
    uint64_t *ids;
    size_t count, capacity;
    uint8_t header[4], *body;
    size_t used, length;
    bool writing;
};

zc_ipc_server *zc_ipc_new(zc_engine *engine, zc_ipc_options opt) {
    if (!engine || !opt.now) return NULL;
    zc_ipc_server *s=calloc(1,sizeof(*s));
    if (!s) return NULL;
    if (!opt.drain_timeout_ns) opt.drain_timeout_ns=UINT64_C(30000000000);
    s->engine=engine;
    s->opt=opt;
    s->last_key=opt.now(opt.host);
    return s;
}

void zc_ipc_free(zc_ipc_server *s) { free(s); }
size_t zc_ipc_connections(const zc_ipc_server *s) { return s->connections; }
uint64_t zc_ipc_last_key(const zc_ipc_server *s) { return s->last_key; }
bool zc_ipc_draining(const zc_ipc_server *s) { return s->draining; }

void zc_ipc_drain(zc_ipc_server *s, bool settings) {
    if (!s->draining) s->drain_started=s->opt.now(s->opt.host);
    s->settings|=settings;
    s->draining=true;
}

void zc_ipc_resume(zc_ipc_server *s) { s->draining=s->settings=false; }

bool zc_ipc_ready(zc_ipc_server *s) {
    if (!s->draining) return false;
    if (!s->settings && s->opt.now(s->opt.host)-s->drain_started>=s->opt.drain_timeout_ns) {
        zc_ipc_resume(s);
        return false;
    }
    return zc_ipc_quiet(s);
}

bool zc_ipc_quiet(const zc_ipc_server *s) {
    if (s->replies) return false;
    size_t composing;
    zc_engine_sessions(s->engine,&composing);
    return !composing;
}

zc_ipc_client *zc_ipc_connect(zc_ipc_server *s) {
    zc_ipc_client *c=calloc(1,sizeof(*c));
    if (!c) return NULL;
    c->server=s;
    ++s->connections;
    return c;
}

bool zc_ipc_api_enabled(const zc_ipc_server *s) {
    return s && !s->opt.vocab_disabled && s->opt.on_vocab;
}

zc_ipc_client *zc_ipc_connect_api(zc_ipc_server *s, zc_api_status *status) {
    if (!status || !zc_ipc_api_enabled(s)) return NULL;
    zc_ipc_client *c=calloc(1,sizeof(*c));
    if (c) {
        c->server=s;
        c->api=status;
    }
    return c;
}

void zc_ipc_disconnect(zc_ipc_client *c) {
    if (!c) return;
    zc_ipc_server *s=c->server;
    for (size_t i=0; i<c->count; ++i) zc_engine_close(s->engine,c->ids[i]);
    if (c->writing) --s->replies;
    if (!c->api) --s->connections;
    else if (!c->api->state || !strcmp(c->api->state,"listening"))
        *c->api=(zc_api_status){.state="listen_error"};
    free(c->ids);
    free(c->body);
    free(c);
}

struct zc_ipc_info { doc *d; value *obj; zc_input_kind kind; };

zc_input_kind zc_ipc_info_kind(const zc_ipc_info *info) { return info->kind; }

bool zc_ipc_info_set(zc_ipc_info *info, const char *key, const char *text) {
    value *k=yyjson_mut_strcpy(info->d,key), *v=yyjson_mut_strcpy(info->d,text);
    return k && v && yyjson_mut_obj_put(info->obj,k,v);
}

static bool decimal(zc_ipc_info *info, const char *key, uint64_t n) {
    char text[32];
    snprintf(text,sizeof(text),"%" PRIu64,n);
    return zc_ipc_info_set(info,key,text);
}

static bool metadata(zc_ipc_server *s, doc *d, value *reply, const char *name, zc_input_kind kind, bool health) {
    zc_ipc_info info={d,yyjson_mut_obj(d),kind};
    if (!info.obj || (s->opt.info && !s->opt.info(s->opt.host,&info)) ||
        (name && !zc_ipc_info_set(&info,"input_kind",name))) return false;
    if (health) {
        size_t composing, total=zc_engine_sessions(s->engine,&composing);
        uint64_t idle=(s->opt.now(s->opt.host)-s->last_key)/1000000000;
        if (!zc_ipc_info_set(&info,"draining",s->draining ? "true" : "false") ||
            !zc_ipc_info_set(&info,"settings_deferred_apply","true") ||
            (s->opt.reset_personal && !zc_ipc_info_set(&info,"personal_reset","true")) ||
            !decimal(&info,"connections",s->connections) || !decimal(&info,"idle_seconds",idle) ||
            !decimal(&info,"sessions",total) || !decimal(&info,"composing",composing) ||
            !decimal(&info,"pid",s->opt.pid)) return false;
    }
    return !yyjson_mut_obj_size(info.obj) || yyjson_mut_obj_add_val(d,reply,"info",info.obj);
}

static bool failure(doc *d, value *reply, const char *error) {
    return yyjson_mut_obj_add_false(d,reply,"ok") && yyjson_mut_obj_add_strcpy(d,reply,"error",error);
}

static bool dispatch(zc_ipc_client *c, doc *d, value *reply, const char *op, uint64_t id,
                     int64_t version, zc_request *r, bool simplified, field *vocab, field *kind) {
    zc_ipc_server *s=c->server;
    zc_ipc_options *o=&s->opt;
    if (!strcmp(op,"open")) {
        if (version) return failure(d,reply,"協定版本不符");
        // 外殼指定種類時，要看到回覆的 input_kind 相同才能收字。舊引擎不認得 kind，會當成注音且不回報。
        const char *name=yyjson_get_str(kind);
        static const char *const kinds[]={"zhuyin","quick","cangjie","lingmi","table","array","dayi"};
        size_t opened=0;
        if (kind) while (opened<sizeof(kinds)/sizeof(*kinds) && (!name || strcmp(name,kinds[opened]))) ++opened;
        if (opened==sizeof(kinds)/sizeof(*kinds)) return failure(d,reply,"不支援的輸入法種類");
        if (c->count==c->capacity) {
            if (c->capacity>SIZE_MAX/2/sizeof(*c->ids)) return false;
            size_t n=c->capacity ? 2*c->capacity : 4;
            uint64_t *ids=realloc(c->ids,n*sizeof(*ids));
            if (!ids) return false;
            c->ids=ids;
            c->capacity=n;
        }
        id=zc_engine_open(s->engine,(zc_input_kind)opened);
        if (!id) return opened && failure(d,reply,opened==ZC_KIND_LINGMI || opened==ZC_KIND_TABLE ? "沒有可用的碼表" : "無法使用字根資料");
        c->ids[c->count++]=id;
        if (!yyjson_mut_obj_add_uint(d,reply,"session",id) || !metadata(s,d,reply,name,(zc_input_kind)opened,false)) return false;
    } else if (!strcmp(op,"handle") || !strcmp(op,"close")) {
        size_t i=0;
        while (i<c->count && c->ids[i]!=id) ++i;
        if (!strcmp(op,"close")) {
            if (i<c->count) {
                zc_engine_close(s->engine,id);
                c->ids[i]=c->ids[--c->count];
            }
        } else {
            if (i==c->count) return failure(d,reply,"session 不存在或不屬於這個連線");
            if (!r) return failure(d,reply,"缺少請求");
            s->last_key=o->now(o->host);
            zc_snapshot v;
            if (simplified) {
                bool live=o->save_simplified!=NULL;
                if (live) zc_engine_set_output_simplified(s->engine,r->on);
                if (!zc_engine_handle(s->engine,id,(zc_request){.action=ZC_VIEW},&v)) return false;
                v.handled=live;
                if (live) {
                    bool saved=o->save_simplified(o->host,r->on);
                    const char *msg=r->on ? "已切換為輸出簡體字" : "已切換為輸出繁體字";
                    if (!saved) msg=r->on ?
                        "已切換為輸出簡體字（設定沒有存起來，輸入法重新啟動後會回到原本的設定）" :
                        "已切換為輸出繁體字（設定沒有存起來，輸入法重新啟動後會回到原本的設定）";
                    if (v.notice_count>=sizeof(v.notices)/sizeof(v.notices[0])) return false;
                    v.notices[v.notice_count++]=msg;
                }
            } else if (!zc_engine_handle(s->engine,id,*r,&v)) return false;
            uint64_t us=(o->now(o->host)-s->last_key)/1000;
            if ((us && !yyjson_mut_obj_add_uint(d,reply,"engine_us",us)) || !zc_ipc_snapshot(d,reply,&v)) return false;
            // 原提交可能已經存檔。成功復原後重新排程，明確刪除則立即存檔。
            bool removed=r->action==ZC_FORGET || (r->action==ZC_UNLEARN && *r->key && !strchr(r->key,'\t'));
            bool restored=r->action==ZC_UNDO_LEARN && v.handled;
            bool learns=zc_engine_kind(s->engine,id)==ZC_KIND_ZHUYIN;
            if ((v.personal_changed || (learns && (*v.commit || removed || restored))) && o->on_commit) o->on_commit(o->host);
            if (learns && (v.forgot || removed) && o->on_forget) o->on_forget(o->host);
            if (v.vocab_changed && o->on_vocab) o->on_vocab(o->host);
        }
    } else if (!strcmp(op,"health") || !strcmp(op,"drain") || !strcmp(op,"apply_settings")) {
        if (strcmp(op,"health")) zc_ipc_drain(s,!strcmp(op,"apply_settings"));
        if (!metadata(s,d,reply,NULL,ZC_KIND_ZHUYIN,true)) return false;
    } else if (!strcmp(op,"reset_personal") && o->reset_personal) {
        const char *error=o->reset_personal(o->host);
        if (error) return failure(d,reply,error);
    } else if (!strcmp(op,"vocab")) {
        if (o->vocab_disabled && *o->vocab_disabled) return failure(d,reply,o->vocab_disabled);
        if (!vocab) return failure(d,reply,"缺少詞彙指令");
        zc_ipc_edit changed=ZC_NO_EDIT;
        bool ok=zc_ipc_vocab(d,reply,s->engine,vocab,&changed);
        if (changed==ZC_LEARNING_EDIT) {
            if (o->on_commit) o->on_commit(o->host);
            if (o->on_forget) o->on_forget(o->host);
        } else if (changed==ZC_VOCAB_EDIT && o->on_vocab) o->on_vocab(o->host);
        if (!ok) return false;
    } else if (strcmp(op,"ping")) {
        const char prefix[]="不認得的操作 ";
        char *message=malloc(sizeof(prefix)+strlen(op));
        if (!message) return false;
        strcpy(message,prefix);
        strcat(message,op);
        bool ok=failure(d,reply,message);
        free(message);
        return ok;
    }
    return yyjson_mut_obj_add_true(d,reply,"ok");
}

static field *member(field *obj, const char *key) {
    field *v=yyjson_obj_get(obj,key);
    return yyjson_is_null(v) ? NULL : v;
}

// HTTP 請求上限仍為 1 MiB。補上批次明細、原值與整份片語後，私有回覆可能更大。
static size_t frame_limit(const zc_ipc_client *c) {
    return c->api ? 16u<<20 : ZC_IPC_MAX_FRAME;
}

static bool respond(zc_ipc_client *c) {
    yyjson_doc *input=yyjson_read((const char *)c->body,c->length,0);
    if (!input) return false;
    field *obj=yyjson_doc_get_root(input);
    field *op=member(obj,"op"), *id=member(obj,"session"), *version=member(obj,"version");
    field *req=member(obj,"req"), *vocab=member(obj,"vocab"), *kind=member(obj,"kind");
    zc_request r={0};
    bool simplified=false;
    bool valid=(yyjson_is_obj(obj) || yyjson_is_null(obj)) && (!id || yyjson_is_uint(id)) &&
        (!op || (yyjson_is_str(op) && strlen(yyjson_get_str(op))==yyjson_get_len(op))) &&
        (!version || (yyjson_is_int(version) && (!yyjson_is_uint(version) || yyjson_get_uint(version)<=INT64_MAX))) &&
        (!vocab || yyjson_is_obj(vocab)) && (!req || zc_ipc_request(req,&r,&simplified));
    r.at_ms=c->server->opt.now(c->server->opt.host)/1000000;
    doc *d=valid ? yyjson_mut_doc_new(NULL) : NULL;
    value *reply=d ? yyjson_mut_obj(d) : NULL;
    char *json=NULL;
    size_t n=0;
    if (reply && (c->api ? zc_api_dispatch(c->api,c->server->engine,&c->server->opt,
                                          c->server->draining,d,reply,obj) :
                   dispatch(c,d,reply,op ? yyjson_get_str(op) : "",yyjson_get_uint(id),
                            yyjson_get_sint(version),req ? &r : NULL,simplified,vocab,kind))) {
        yyjson_mut_doc_set_root(d,reply);
        json=yyjson_mut_write(d,0,&n);
    }
    free((void *)r.neighbors);
    yyjson_mut_doc_free(d);
    yyjson_doc_free(input);
    if (!json || n>frame_limit(c)) { free(json); return false; }
    free(c->body);
    c->body=(uint8_t *)json;
    c->length=n;
    for (size_t i=0; i<4; ++i) c->header[i]=(uint8_t)(n>>(8*i));
    c->used=0;
    c->writing=true;
    ++c->server->replies;
    return true;
}

zc_ipc_io zc_ipc_buffer(zc_ipc_client *c) {
    if (c->used<4) return (zc_ipc_io){c->header+c->used,4-c->used,c->writing};
    return (zc_ipc_io){c->body+(c->used-4),c->length-(c->used-4),c->writing};
}

bool zc_ipc_advance(zc_ipc_client *c, size_t bytes) {
    if (!bytes || bytes>zc_ipc_buffer(c).size) return false;
    c->used+=bytes;
    if (!c->writing && c->used==4) {
        uint32_t n=0;
        for (size_t i=0; i<4; ++i) n|=(uint32_t)c->header[i]<<(8*i);
        if (!n || n>frame_limit(c)) return false;
        c->body=malloc(n);
        c->length=n;
        return c->body!=NULL;
    }
    if (c->used!=4+c->length) return true;
    if (!c->writing) return respond(c);
    free(c->body);
    c->body=NULL;
    c->used=c->length=0;
    c->writing=false;
    --c->server->replies;
    return true;
}
