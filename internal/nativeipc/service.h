#ifndef ZC_SERVICE_H
#define ZC_SERVICE_H

#include "ipc.h"
#include "settings.h"
#include "writer.h"

typedef struct zc_service zc_service;
typedef struct {
    const char *data_dir, *user_file;
    uint64_t wait_ms;
    bool (*serving)(void *host); // 試連新舊端點，不刪除檔案
    void (*migrate_settings)(const char *user_file); // 僅持有個人資料寫入權時，讀取設定前
    void (*warning)(const char *message);
    bool root_words; // 字根專用資料目錄才開啟，不能借注音的個人資料
    bool read_settings; // 在取得寫入者鎖後依 user_file 讀取桌面設定，取代 engine
    void (*models)(void *host, const uint8_t digest[32], const zc_settings *settings, zc_options *options);
    zc_engine_options engine;
    zc_ipc_options ipc; // 提供時鐘、程序識別碼和設定回呼，存檔事件會在排程後轉告宿主
} zc_service_config;

// 宿主先建立個人資料目錄。若其他程序先開始服務，回傳 NULL 且 *failed=NULL。
zc_service *zc_service_open(zc_service_config config, const char **failed);
zc_ipc_server *zc_service_server(zc_service *s);
const zc_settings *zc_service_settings(const zc_service *s); // 未指定 read_settings 時為 NULL
// 每次喚醒更新學習時間並檢查存檔。交接時斷開連線後以 force=true 再呼叫一次，
// 寫入失敗要保留服務並 zc_ipc_resume，讓後續存檔可以重試。
zc_store_status zc_service_flush(zc_service *s, int64_t unix_seconds, bool force);
// Windows：閒置一段時間後把字典映射頁移出工作集；主迴圈每次喚醒呼叫，沒有新輸入時只動作一次。
#ifdef _WIN32
void zc_service_trim_idle(zc_service *s);
#endif
// 先關閉所有端點與連線，再釋放服務和個人資料鎖。
void zc_service_free(zc_service *s);
#endif
