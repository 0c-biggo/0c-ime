#ifndef ZC_REMIND_H
#define ZC_REMIND_H
#include <stdbool.h>
#include <stdint.h>
#include <time.h>

#ifdef __linux__
// 只有事件迴圈會修改排程，背景檢查不持有引擎或排程的指標。
typedef struct {
    uint64_t last;
    bool committed;
} zc_reminder;

bool zc_remind_due(zc_reminder *r, uint64_t now, bool quiet);
bool zc_remind_check(const char *root, const char *dictionary, time_t now);
void zc_remind_launch(const char *home, const char *dictionary, bool committed);
#endif
#endif
