#include "save_schedule.h"

void zc_save_changed(zc_save_schedule *s, uint64_t now, bool urgent) {
    if (!s->dirty) s->since=now;
    s->dirty=true;
    s->last_change=now;
    s->urgent|=urgent;
}

bool zc_save_due(const zc_save_schedule *s, uint64_t now, uint64_t last_key) {
    if (!s->dirty) return false;
    uint64_t active=last_key>s->last_change ? last_key : s->last_change;
    // 排程取樣後可能又收到按鍵，不能讓無號減法把新按鍵誤判為長時間閒置。
    const uint64_t second=1000000000;
    return s->urgent || (now>=active && now-active>=10*second) ||
           (now>=s->since && now-s->since>=60*second);
}

zc_save_schedule zc_save_take(zc_save_schedule *s) {
    zc_save_schedule before=*s;
    *s=(zc_save_schedule){0};
    return before;
}

void zc_save_restore(zc_save_schedule *s, zc_save_schedule before) {
    if (!before.dirty) return;
    if (!s->dirty) *s=before;
    else {
        if (before.since<s->since) s->since=before.since;
        s->urgent|=before.urgent;
    }
}
