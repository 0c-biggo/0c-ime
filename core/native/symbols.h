#ifndef ZC_SYMBOLS_H
#define ZC_SYMBOLS_H

#include <stdint.h>
#include <stddef.h>

// 同一個符號出現在多組時以最後一組為準。回傳以 NULL 結尾的清單或 NULL。
const char *const *zc_symbol_group(const char *symbol);
// 正值是開括號，負值是閉括號，絕對值相同者一起計算巢狀層數。
int zc_bracket(const char *symbol, const char **partner);

#endif
