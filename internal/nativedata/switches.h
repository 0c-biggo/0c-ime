#ifndef ZC_SWITCHES_H
#define ZC_SWITCHES_H
// 功能開關。環境變數：=0 關、=1 開，沒設（或其他值）用預設常數。
//
//  開關               預設常數             關閉的效果
//  ZC_DATA_LMID=0     ZC_LMID_DEFAULT_ON   忽略詞庫裡的預建詞 ID，照舊用字串查詞
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>

#ifndef ZC_LMID_DEFAULT_ON
#define ZC_LMID_DEFAULT_ON 1
#endif

static inline bool zc_switch(const char *name, bool dflt) {
    const char *v=getenv(name);
    if (v && !strcmp(v,"0")) return false;
    if (v && !strcmp(v,"1")) return true;
    return dflt;
}
#endif
