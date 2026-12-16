#ifndef ZC_PINYIN_H
#define ZC_PINYIN_H

#include "search.h"

const char *zc_py_display(zc_syllable y, bool untoned, char out[12]);
char zc_sp_initial(zc_syllable y);
bool zc_sp_pair(char a, char b);
bool zc_sp_preview(const char *keys, size_t n, char **buf, size_t *cap);

// 呼叫端提供 n 個音節的輸出空間。切不成完整音節時回傳 ZC_NO_PATH。
// 全拼歧義用游標左側的連續中文音節和鎖定字一起解碼。
zc_decode_status zc_py_split(zc_decoder *d, const zc_reading_row *left, const zc_entry *locks,
        size_t off, bool double_keys, const char *keys, size_t n, int tone,
        zc_syllable *out, size_t *count);

#endif
