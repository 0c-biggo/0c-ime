#ifndef ZC_SUPERVISOR_H
#define ZC_SUPERVISOR_H

#include "worker.h"

typedef struct zc_supervisor zc_supervisor;
typedef enum { ZC_LOADING, ZC_READY, ZC_FALLBACK, ZC_RUNTIME_MISSING } zc_worker_state;

// 宿主序列化所有公開操作，背景執行緒只暖機，不持有組字或候選。clock_ms 可為 NULL。
// 自訂時鐘須可跨執行緒讀取，回傳單調遞增毫秒。只用於重啟排程，不改變推論時限。
zc_supervisor *zc_supervisor_new(const zc_worker_config *cfg, int64_t (*clock_ms)(void));
zc_worker_state zc_supervisor_state(zc_supervisor *s);
const char *zc_supervisor_reason(zc_supervisor *s); // 上次啟動失敗的代碼，成功後清除
// 在每次評分前取用，借用至下一次操作。未就緒或剛安排重啟時回傳 NULL。
zc_worker *zc_supervisor_begin(zc_supervisor *s, unsigned timeout_ms);
// 離線評測在第一鍵前等候暖機，並保留短於一毫秒的測試時限。
bool zc_supervisor_wait(zc_supervisor *s);
zc_worker *zc_supervisor_begin_ns(zc_supervisor *s, int64_t timeout_ns);
void zc_supervisor_free(zc_supervisor *s);
#endif
