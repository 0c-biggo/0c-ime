#ifndef ZC_IPC_H
#define ZC_IPC_H

#include "engine.h"

enum { ZC_IPC_MAX_FRAME=1<<20 };
typedef struct zc_ipc_server zc_ipc_server;
typedef struct zc_ipc_client zc_ipc_client;
typedef struct zc_ipc_info zc_ipc_info;
bool zc_ipc_info_set(zc_ipc_info *info, const char *key, const char *text);
zc_input_kind zc_ipc_info_kind(const zc_ipc_info *info); // 開啟的輸入框種類，health 為注音

typedef struct {
    void *host;
    uint64_t (*now)(void *host); // 單調時鐘，奈秒
    uint64_t pid, drain_timeout_ns; // 0 使用 30 秒
    bool (*info)(void *host, zc_ipc_info *info);
    void (*on_commit)(void *host);
    void (*on_forget)(void *host);
    bool (*on_vocab)(void *host); // API 需要在回覆前知道存檔是否成功
    const char *(*reset_personal)(void *host); // NULL 表示成功，錯誤字串由宿主持有
    bool (*save_simplified)(void *host, bool enabled);
    const char *vocab_disabled;
} zc_ipc_options;

// 所有端點共用同一個 server，宿主序列化呼叫。回收所有 client 後才釋放 server 和引擎。
zc_ipc_server *zc_ipc_new(zc_engine *engine, zc_ipc_options options);
void zc_ipc_free(zc_ipc_server *s);
zc_ipc_client *zc_ipc_connect(zc_ipc_server *s);
// 本機詞庫 API 使用父程序建立的私有連線。不接受一般 IPC 指令，不算桌面連線。
typedef struct {
    const char *state;
    char addr[32];
    uint64_t last_used;
} zc_api_status;
bool zc_ipc_api_enabled(const zc_ipc_server *s);
zc_ipc_client *zc_ipc_connect_api(zc_ipc_server *s, zc_api_status *status);
bool zc_ipc_api_info(const zc_api_status *status, zc_ipc_info *out);
void zc_ipc_disconnect(zc_ipc_client *c);
size_t zc_ipc_connections(const zc_ipc_server *s);
uint64_t zc_ipc_last_key(const zc_ipc_server *s);

// 一問一答。直接讀寫本次取得的區段，可分次完成。advance 回傳 false 或遇 EOF 時必須斷線。
typedef struct { uint8_t *data; size_t size; bool writing; } zc_ipc_io;
zc_ipc_io zc_ipc_buffer(zc_ipc_client *c);
bool zc_ipc_advance(zc_ipc_client *c, size_t bytes);

// ready 在回覆已寫完、無組字時成立。宿主先斷開所有連線，再存檔。失敗則保留端點並 resume。
void zc_ipc_drain(zc_ipc_server *s, bool settings);
// 沒有組字，也沒有待送出的回覆。
bool zc_ipc_quiet(const zc_ipc_server *s);
bool zc_ipc_ready(zc_ipc_server *s);
bool zc_ipc_draining(const zc_ipc_server *s);
void zc_ipc_resume(zc_ipc_server *s);

#endif
