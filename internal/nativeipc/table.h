#ifndef ZC_TABLE_H
#define ZC_TABLE_H

#include "roots.h"

// 使用者匯入的碼表（docs/zigen-tables.md），由 internal/tables 寫在 user_file 同目錄的 tables/<kind>.bin。
// 讀進記憶體後就關檔，匯入新的才換得掉。沒有碼表或內容不對時回傳 NULL。
typedef struct zc_table_file zc_table_file;
// 另行下載的大易以 data_dir 的清單驗證，沿用內附大易的打法。
zc_table_file *zc_table_open(const char *user_file, const char *kind, const char *data_dir);
// 資料包裡的碼表（zigen/array.bin、dayi.bin），由 internal/zigen 產生。
zc_table_file *zc_table_builtin(const char *data_dir, const char *kind);
const zc_table *zc_table_get(const zc_table_file *t);
void zc_table_free(zc_table_file *t);
#endif
