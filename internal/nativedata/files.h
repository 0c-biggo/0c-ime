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
bool zc_pack_matches(yyjson_val *field, const uint8_t digest[32]);

typedef enum { ZC_DIR_ERROR, ZC_DIR_ABSENT, ZC_DIR_PRESENT } zc_dir_status;
// 回復舊版時移除選用檔案，可能留下空目錄。只有不存在或空目錄可略過。
zc_dir_status zc_pack_optional_dir(const char *path);
#endif
