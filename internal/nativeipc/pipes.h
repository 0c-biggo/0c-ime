#ifndef ZC_PIPES_H
#define ZC_PIPES_H
#include "service.h"

// 新舊具名管道共用同一個完成埠。只有呼叫 step 的執行緒會操作引擎。
typedef struct zc_pipes zc_pipes;
typedef enum { ZC_PIPES_RUNNING, ZC_PIPES_DRAINED, ZC_PIPES_ERROR } zc_pipes_state;
// 預設名稱由呼叫端 free，SID 使用小寫以符合 TSF 與 Go 服務。
char *zc_pipe_name(bool legacy);
bool zc_pipes_serving(const char *path);
zc_pipes *zc_pipes_open(zc_service *s, const char *path, const char *legacy);
// 接管繼承給 API 子程序的私有管道，失敗時也會回收兩個 handle。
bool zc_pipes_attach_api(zc_pipes *p, void *reader, void *writer, zc_api_status *status);
zc_pipes_state zc_pipes_step(zc_pipes *p, unsigned timeout_ms, int64_t unix_seconds, zc_store_status *saved);
void zc_pipes_close(zc_pipes *p);
#endif
