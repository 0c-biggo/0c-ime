#ifndef ZC_IPC_CODEC_H
#define ZC_IPC_CODEC_H

#include "engine.h"
#include "third_party/yyjson/yyjson.h"

typedef yyjson_mut_doc doc;
typedef yyjson_mut_val value;
typedef yyjson_val field;

const char *zc_ipc_string(field *obj, const char *key);
bool zc_ipc_number(field *obj, const char *key, int64_t *out);
bool zc_ipc_snapshot(doc *d, value *reply, const zc_snapshot *v);
typedef enum { ZC_NO_EDIT, ZC_VOCAB_EDIT, ZC_LEARNING_EDIT } zc_ipc_edit;
bool zc_ipc_vocab(doc *d, value *reply, zc_engine *engine, field *req, zc_ipc_edit *changed);
bool zc_ipc_request(field *obj, zc_request *out, bool *simplified);
#endif
