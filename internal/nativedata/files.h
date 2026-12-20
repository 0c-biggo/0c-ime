#ifndef ZC_PACK_FILES_H
#define ZC_PACK_FILES_H

#include <stdio.h>
#include <stdint.h>
#include <stdbool.h>
#include "third_party/yyjson/yyjson.h"

// 資料包和模型共用 UTF-8 路徑。英文資料包不接受連結。
char *zc_pack_path(const char *dir, const char *name);
FILE *zc_pack_regular(const char *path, uint64_t *size, bool no_links);
void *zc_pack_read(const char *dir, const char *name, size_t limit, bool no_links, size_t *bytes);
// 兩種儲存方式只會有一種。映射保留完整檔長，舊包在 heap 副本上解封。
typedef struct {
    const uint8_t *mapping;
    uint8_t *heap;
    size_t bytes;
} zc_dictionary;
bool zc_dictionary_open(zc_dictionary *d, const char *dir, const char *name, size_t limit, bool no_links);
void zc_dictionary_ready(const zc_dictionary *d);
#ifdef _WIN32
// 把映射頁移出本程序工作集（Windows VirtualUnlock）。ZC_DATA_TRIM=0 時呼叫端不應使用。
void zc_dictionary_trim(const zc_dictionary *d);
bool zc_data_trim_enabled(void);
#endif
void zc_dictionary_close(zc_dictionary *d);
bool zc_pack_matches(yyjson_val *field, const uint8_t digest[32]);

typedef enum { ZC_DIR_ERROR, ZC_DIR_ABSENT, ZC_DIR_PRESENT } zc_dir_status;
// 回復舊版時移除選用檔案，可能留下空目錄。只有不存在或空目錄可略過。
zc_dir_status zc_pack_optional_dir(const char *path);
#endif
