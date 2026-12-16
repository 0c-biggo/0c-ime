#ifndef ZC_NEURAL_PROCESS_H
#define ZC_NEURAL_PROCESS_H

#include "worker.h"

typedef struct zc_process zc_process;
zc_process *zc_process_start(const zc_worker_config *cfg, bool *missing);
bool zc_executable_missing(const char *exe);
void zc_process_close(zc_process *p);
bool zc_process_dead(const zc_process *p);
int64_t zc_monotonic_ns(void);

// 非阻塞讀寫，無進展時至多等 ms。-1 失敗，0 逾時，1 可再試或已更新進度。
// 讀完 need 之前不可移動 in。written 以前的資料已送出或由平台端持有副本。
int zc_process_io(zc_process *p, uint8_t *in, size_t need, size_t *received,
                  const uint8_t *out, size_t size, size_t *written, int ms);
#endif
