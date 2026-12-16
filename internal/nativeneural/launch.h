#ifndef ZC_LAUNCH_H
#define ZC_LAUNCH_H

#include "worker.h"
#include <stdatomic.h>

// 記下程序死亡時的冷卻終點，不等到下次輸入才開始計時。
void zc_watch_worker(zc_worker *w, int64_t (*clock_ms)(void), int64_t *retry_at);
zc_worker *zc_launch(const zc_worker_config *cfg, const atomic_bool *cancel, const char **reason);
#endif
