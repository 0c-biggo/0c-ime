#ifndef ZC_IPC_SETTINGS_H
#define ZC_IPC_SETTINGS_H

#include "ipc.h"

typedef enum { ZC_SETTINGS_OK, ZC_SETTINGS_MISSING, ZC_SETTINGS_CORRUPT, ZC_SETTINGS_UNREADABLE } zc_settings_state;

// 設定只在啟動時讀一次。指標都是靜態字串，沒有借用 JSON 或路徑的空間。
typedef struct {
    zc_engine_options engine;
    zc_settings_state state;
    bool read_only, neural, punctuation, caps_setting, caps_off_on_zhuyin, mode_hint, simplified_hotkey;
    const char *toggle, *size, *rows;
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

#endif
