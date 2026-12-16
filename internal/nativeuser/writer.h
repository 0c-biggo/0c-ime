#ifndef ZC_WRITER_H
#define ZC_WRITER_H

#include <stdbool.h>
#include <stdint.h>

// 每個個人資料目錄一把 engine.lock。先取得寫入權，再載入字典和個人檔。
typedef struct zc_writer zc_writer;
typedef enum {
    ZC_WRITER_HELD,        // 已持有鎖
    ZC_WRITER_BUSY,        // 等待逾時，只讀
    ZC_WRITER_UNAVAILABLE, // 檔案系統無法上鎖，依現行服務規則照常存檔
    ZC_WRITER_YIELD,       // 另一個引擎已開始服務，結束啟動
    ZC_WRITER_ERROR        // 參數錯誤或無法配置
} zc_writer_state;

// path 是 user.json 的 UTF-8 路徑。鎖被占用時呼叫 serving 檢查新舊 IPC 端點。
// YIELD 和 ERROR 不會回傳 writer。宿主負責序列化操作，所有檔案關閉後才 release。
zc_writer_state zc_writer_claim(const char *path, uint64_t wait_ms, bool (*serving)(void *), void *host, zc_writer **out);
const char *zc_writer_path(const zc_writer *writer);
const char *zc_writer_vocab_path(const zc_writer *writer);
bool zc_writer_writable(const zc_writer *writer);
void zc_writer_release(zc_writer **writer);

#endif
