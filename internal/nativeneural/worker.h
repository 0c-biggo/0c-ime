#ifndef ZC_WORKER_H
#define ZC_WORKER_H

#include "neural.h"

typedef struct zc_worker zc_worker;
typedef struct {
    const char *exe, *model;
    unsigned threads;
    bool punctuation;
    uint8_t data_sha[32], source_sha[32];
    bool verify_model; // 延後驗證時只有來源雜湊，啟動前再驗證 qsel 資料段
} zc_worker_config;

// 啟動與暖機會等待握手，交由宿主在輸入執行緒以外呼叫。每個 handle 同時只服務一個請求。
zc_worker *zc_worker_open(const zc_worker_config *config);
void zc_worker_close(zc_worker *worker);
// 開始一次請求。整段補標點的所有窗口共用同一時限。
void zc_worker_begin(zc_worker *worker, unsigned timeout_ms);
void zc_worker_begin_ns(zc_worker *worker, int64_t timeout_ns);
bool zc_worker_timed_out(const zc_worker *worker);
bool zc_worker_dead(const zc_worker *worker);
// 分別供 zc_sequence.score 和 zc_punctuator.score 使用。逾時或模型不可用即回退。
size_t zc_worker_score(void *host, const void *packed, size_t bytes, float *scores, size_t rows);
bool zc_worker_punct(void *host, const int64_t *ids, size_t n, float *probs);
#endif
