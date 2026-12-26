// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#include "flatpak-config.h"
#include <cstdlib>
#include <string_view>
#include <unistd.h>

namespace zuin {
enum class FlatpakMode { Host, Extension, Invalid };

inline FlatpakMode flatpakMode() {
    static const FlatpakMode mode = [] {
        if (::access("/.flatpak-info", F_OK) != 0) return FlatpakMode::Host;
        const char *id = std::getenv("FLATPAK_ID");
        const char *rt = std::getenv("XDG_RUNTIME_DIR");
        if (!id || std::string_view(id) != ZC_FLATPAK_APP || !rt || *rt != '/' ||
            ::access(ZC_FLATPAK_BIN "/0c-server", X_OK) != 0 ||
            ::access(ZC_FLATPAK_BIN "/0c-update", X_OK) != 0)
            return FlatpakMode::Invalid;
        return FlatpakMode::Extension;
    }();
    return mode;
}
} // namespace zuin
