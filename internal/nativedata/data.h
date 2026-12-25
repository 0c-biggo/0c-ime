#ifndef ZC_DATA_H
#define ZC_DATA_H

#include "english.h"
#include "lm.h"

// 桌面編譯資料包。所有索引及版本字串都由 data 持有，最後一個輸入框與模型結束後才釋放。
// 失敗時可由 failed 取得出錯的檔名（靜態字串）。不在磁碟上寫入解封後的內容。
typedef struct zc_data zc_data;
zc_data *zc_data_open(const char *dir, const char **failed);
void zc_data_close(zc_data *data);
#ifdef _WIN32
// 閒置時把字典映射頁移出工作集；下次查詢時再以輕量頁錯誤取回。ZC_DATA_TRIM=0 時不動作。
void zc_data_trim(zc_data *data);
bool zc_data_trim_enabled(void); // 環境變數 ZC_DATA_TRIM=0 時為 false
#endif

const zc_lexicon *zc_data_lexicon(const zc_data *data);
// 字根詞庫，在有自己清單的 zigen/ 子目錄。第一次呼叫才讀檔並驗證，沒有或損壞時回傳 NULL，不影響注音。
const zc_lexicon *zc_data_quick(zc_data *data);
const zc_lexicon *zc_data_cangjie(zc_data *data);
// 供 -check-data：沒有 zigen/ 時算通過，有就要兩份詞庫都能載入。
bool zc_data_roots_ok(zc_data *data);
const zc_lm *zc_data_lm(const zc_data *data);
const zc_english *zc_data_english(const zc_data *data);
const char *zc_data_english_version(const zc_data *data); // 無英文套件時使用內建詞表，回傳空字串
bool zc_data_has_document_weight(const zc_data *data); // 格式 1 的預設值不算已配對的權重
double zc_data_document_weight(const zc_data *data);
const uint8_t *zc_data_digest(const zc_data *data); // 載入時的 manifest.json SHA-256，32 位元組
#endif
