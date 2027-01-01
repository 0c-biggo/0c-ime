#ifndef ZC_IPC_SETTINGS_H
#define ZC_IPC_SETTINGS_H

#include "ipc.h"

typedef enum { ZC_SETTINGS_OK, ZC_SETTINGS_MISSING, ZC_SETTINGS_CORRUPT, ZC_SETTINGS_UNREADABLE } zc_settings_state;

// 設定只在啟動時讀一次。指標都是靜態字串，沒有借用 JSON 或路徑的空間。
typedef struct {
    zc_engine_options engine;
    zc_settings_state state;
    bool read_only, neural, punctuation, caps_setting, mode_hint, simplified_hotkey;
    const char *toggle, *size;
    unsigned shift_ms;
    char profile[129], fingerprint[65], fuzzy[64];
} zc_settings;

// 缺檔、損毀或不可讀都可以用預設值啟動。false 表示無法建立設定快照。
bool zc_settings_read(const char *user_file, zc_settings *out);
typedef bool (*zc_settings_write)(const char *path, const char *data, size_t size);
// 呼叫端須在同一個 settings-write.lock 內讀取並原子替換設定檔。
bool zc_settings_change(const char *user_file, bool simplified, zc_settings_write write);
// #206：Windows 初次遷移。呼叫端持有設定寫入鎖，成功後才記錄完成。
#ifdef _WIN32
bool zc_settings_adopt_both(const char *user_file, zc_settings_write write);
#endif
bool zc_settings_info(const zc_settings *cfg, zc_ipc_info *out);
// symbols.txt 與設定檔同層，路徑推導同 load（Linux 標準目錄 zuin 改 0c）。
// 回傳 malloc 的字串，呼叫端 free；失敗回傳 NULL。
char *zc_symbols_path(const char *user_file);

// symbols.txt 的宿主讀檔快取：核心開符號選單時呼叫 zc_symbols_file_read（host 是這個結構），
// 每次重讀檔案（上限 1MiB），stamp 是內容雜湊，改過檔下次開表生效，內容沒變核心不重解析。
// 檔案不存在、讀不到或太大時 present 為 false 或 data 為 NULL，核心退回內建目錄。
typedef struct { char *path; char *data; } zc_symbols_file;
void zc_symbols_file_init(zc_symbols_file *file, const char *user_file);
zc_symbol_file zc_symbols_file_read(void *host);
void zc_symbols_file_free(zc_symbols_file *file);

#endif
