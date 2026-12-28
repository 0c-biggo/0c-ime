// SPDX-License-Identifier: AGPL-3.0-only
#pragma once

#include <cstdlib>
#include <string>
#include <string_view>
#include <sys/stat.h>
#include <unistd.h>

#ifdef ZC_PRODUCT_ZIGEN
#error "ZC_FLATPAK is for the Zhuyin extension only"
#endif

// 相容社群打包腳本產生的設定。標準擴充目錄只需開啟 ZC_FLATPAK。
#if !defined(ZC_FLATPAK_APP) && __has_include("flatpak-config.h")
#include "flatpak-config.h"
#endif
#ifndef ZC_FLATPAK_APP
#define ZC_FLATPAK_APP "org.fcitx.Fcitx5"
#define ZC_FLATPAK_BIN "/app/addons/ZeroC/bin"
#define ZC_FLATPAK_RUNTIME "/app/" ZC_FLATPAK_APP
#endif

namespace zuin {

enum class FlatpakMode { Host, Extension, Invalid };

struct FlatpakEnv {
    FlatpakMode mode;
    std::string runtime;
};

// 外殼、選單和圖示共用同一次判斷。只有 FLATPAK_ID 不代表 Fcitx 本身在沙盒內。
inline const FlatpakEnv &flatpakEnv() {
    static const FlatpakEnv env = []() -> FlatpakEnv {
        if (::access("/.flatpak-info", F_OK) != 0) { return {FlatpakMode::Host, {}}; }
        const char *id = std::getenv("FLATPAK_ID");
        const char *rt = std::getenv("XDG_RUNTIME_DIR");
        auto launcher = [](const char *path) {
            struct stat st;
            return ::stat(path, &st) == 0 && S_ISREG(st.st_mode) && ::access(path, X_OK) == 0;
        };
        if (!id || std::string_view(id) != ZC_FLATPAK_APP || !rt || *rt != '/' ||
            !launcher(ZC_FLATPAK_BIN "/0c-server") || !launcher(ZC_FLATPAK_BIN "/0c-update")) {
            return {FlatpakMode::Invalid, {}};
        }
        return {FlatpakMode::Extension, std::string(rt) + ZC_FLATPAK_RUNTIME};
    }();
    return env;
}

} // namespace zuin
