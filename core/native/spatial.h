#ifndef ZC_SPATIAL_H
#define ZC_SPATIAL_H

#include "session.h"

// 去重後最多 37 個注音加五聲。一個音節一次只換一鍵，省調時每個拼法最多展開五聲。
enum { ZC_TOUCH_KEYS=42, ZC_MISSED=12, ZC_TOUCH_WINDOW=5,
       ZC_TOUCH_STRIDE=ZC_MAX_READINGS+37*5+ZC_MISSED };
typedef struct { uint16_t symbol; double cost; } zc_neighbor;
typedef struct {
    uint16_t symbol;
    size_t count;
    zc_neighbor near[ZC_TOUCH_KEYS];
} zc_touch_slot;

// 只有真的帶鄰鍵的音節分配空間。可由預覽、試算及合併前的音節共用。
typedef struct zc_touch_keys {
    struct zc_touch_keys *next;
    bool used;
    zc_touch_slot slots[ZC_TONE+1];
} zc_touch_keys;

typedef struct {
    zc_syllable reading;
    bool untoned, abbreviated;
    zc_touch_keys *touch;
} zc_typed;

typedef struct {
    zc_typed parts[3];
    size_t count;
    double cost;
} zc_merge;

bool zc_abbreviable(const zc_session *s, zc_syllable y);
bool zc_break_symbol(const zc_session *s, zc_base base, uint32_t sym);
bool zc_touch_prepare(zc_session *s, zc_touch_slot *key, const zc_near_key *near, size_t count);
bool zc_touch_note(zc_session *s, const zc_touch_slot *key);
void zc_collect_keys(zc_session *s);
void zc_touch_adopt(zc_session *s, zc_session *trial);
void zc_touch_expand(zc_session *s, size_t i, size_t end, bool context);
const zc_hypothesis *zc_touch_match(const zc_session *s, size_t at, zc_syllable y);
bool zc_merge_backspace(zc_session *s);
bool zc_remerge(zc_session *s);
bool zc_merging(const zc_session *s);
bool zc_run_initial(zc_syllable y, bool abbreviated);
int zc_tone(zc_syllable y);
zc_syllable zc_toned(zc_syllable y, int tone);

#endif
