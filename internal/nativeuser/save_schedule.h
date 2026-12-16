#ifndef ZC_SAVE_SCHEDULE_H
#define ZC_SAVE_SCHEDULE_H

#include <stdbool.h>
#include <stdint.h>

// 每個寫入者一份，零初始化。宿主序列化操作，所有時間使用同一個單調時鐘（奈秒）。
typedef struct {
    uint64_t since, last_change;
    bool dirty, urgent;
} zc_save_schedule;

void zc_save_changed(zc_save_schedule *s, uint64_t now, bool urgent);
bool zc_save_due(const zc_save_schedule *s, uint64_t now, uint64_t last_key);

// 開始存檔前取走舊標記。失敗時合併回來，保留寫入期間另外發生的學習。
zc_save_schedule zc_save_take(zc_save_schedule *s);
void zc_save_restore(zc_save_schedule *s, zc_save_schedule before);

#endif
