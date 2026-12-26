// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#include "flatpak_env.h"
#include <cstdlib>
#include <filesystem>
#include <string>
#include <unistd.h>

// Cinnamon resolves StatusNotifier paths on the host, outside /app.
class ZeroCTrayIcons {
    std::string directory;
public:
    ZeroCTrayIcons() {
        if (zuin::flatpakMode() != zuin::FlatpakMode::Extension) return;
        const char *rt = std::getenv("XDG_RUNTIME_DIR");
        if (!rt || *rt != '/') return;
        std::string name = std::string(rt) + ZC_FLATPAK_RUNTIME "/zeroc-icons-XXXXXX";
        if (!mkdtemp(name.data())) return;
        directory = name;
        const auto source = std::filesystem::path(ZC_SYSTEM_DATADIR).parent_path()
                            / "icons/hicolor/scalable/status";
        for (const auto *file : {"0c-zhuyin.svg", "0c-english.svg"}) {
            std::error_code ec;
            if (!std::filesystem::copy_file(source / file, directory + "/" + file, ec)) {
                clear();
                break;
            }
        }
    }
    ZeroCTrayIcons(const ZeroCTrayIcons &) = delete;
    ZeroCTrayIcons &operator=(const ZeroCTrayIcons &) = delete;
    ~ZeroCTrayIcons() { clear(); }
    std::string resolve(const std::string &name) const {
        return directory.empty() ? name : directory + "/" + name + ".svg";
    }
private:
    void clear() {
        if (directory.empty()) return;
        unlink((directory + "/0c-zhuyin.svg").c_str());
        unlink((directory + "/0c-english.svg").c_str());
        rmdir(directory.c_str());
        directory.clear();
    }
};
