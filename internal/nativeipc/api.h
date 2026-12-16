#ifndef ZC_IPC_API_H
#define ZC_IPC_API_H
#include "codec.h"
#include "ipc.h"

bool zc_api_dispatch(zc_api_status *api, zc_engine *engine, const zc_ipc_options *options,
                     bool draining, doc *d, value *reply, field *request);
#endif
