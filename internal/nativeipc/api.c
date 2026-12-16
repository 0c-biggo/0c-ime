#include "api.h"
#include <inttypes.h>
#include <stdio.h>
#include <string.h>

bool zc_ipc_api_info(const zc_api_status *api, zc_ipc_info *out) {
    if (!zc_ipc_info_set(out,"api_state",api->state ? api->state : "off")) return false;
    if (*api->addr && !zc_ipc_info_set(out,"api_addr",api->addr)) return false;
    if (!api->last_used) return true;
    char text[32];
    snprintf(text,sizeof(text),"%" PRIu64,api->last_used);
    return zc_ipc_info_set(out,"api_last_used",text);
}

static bool hello(zc_api_status *api, field *request) {
    static const char *const states[]={"off","config_error","token_error","listen_error","port_in_use","listening"};
    field *state=yyjson_obj_get(request,"api_state");
    for (size_t i=0; i<sizeof(states)/sizeof(*states); ++i) {
        if (!yyjson_equals_str(state,states[i])) continue;
        if (!strcmp(states[i],"listening")) {
            const char *addr=zc_ipc_string(request,"api_addr");
            if (!addr || strncmp(addr,"127.0.0.1:",10) || strlen(addr)>=sizeof(api->addr)) return false;
            strcpy(api->addr,addr);
        }
        api->state=states[i];
        return true;
    }
    return false;
}

// HTTP 和 MCP 共用 internal/vocabapi.Ops。這條連線沒有組字、學習管理或設定指令。
static bool allowed(field *request) {
    static const char *const read[]={"list","annotate","phrases","batches","status"};
    static const char *const write[]={"add","remove","undo","phrase-add","phrase-remove"};
    field *op=yyjson_obj_get(request,"op");
    for (size_t i=0; i<sizeof(read)/sizeof(*read); ++i)
        if (yyjson_equals_str(op,read[i])) return true;
    if (!yyjson_equals_str(yyjson_obj_get(request,"source"),"assistant")) return false;
    for (size_t i=0; i<sizeof(write)/sizeof(*write); ++i)
        if (yyjson_equals_str(op,write[i])) return true;
    return false;
}

bool zc_api_dispatch(zc_api_status *api, zc_engine *engine, const zc_ipc_options *options,
                     bool draining, doc *d, value *reply, field *request) {
    if (!yyjson_mut_obj_add_true(d,reply,"ok")) return false;
    if (!api->state) return hello(api,request);
    if (strcmp(api->state,"listening")) return false;
    field *used=yyjson_obj_get(request,"api_last_used");
    if (used && yyjson_is_uint(used)) api->last_used=yyjson_get_uint(used);
    if (draining) return yyjson_mut_obj_add_true(d,reply,"draining");
    if (used) return true;
    field *vocab=yyjson_obj_get(request,"vocab");
    zc_ipc_edit changed=ZC_NO_EDIT;
    bool ok=allowed(vocab) && zc_ipc_vocab(d,reply,engine,vocab,&changed);
    if (changed==ZC_VOCAB_EDIT && !options->on_vocab(options->host))
        return yyjson_mut_obj_add_true(d,reply,"not_saved");
    if (!ok) {
        yyjson_mut_obj_remove_key(reply,"vocab");
        return yyjson_mut_obj_add_true(d,reply,"invalid");
    }
    return true;
}
