// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#include "flatpak_env.h"
#include "locate.h"
#include <cstdlib>
#include <filesystem>
#include <string>
#include <unistd.h>

// Cinnamon resolves StatusNotifier paths on the host, outside /app.
class ZeroCTrayIcons {
    std::string directory;
public:
    ZeroCTrayIcons() {
        const auto &env = zuin::flatpakEnv();
        if (env.mode != zuin::FlatpakMode::Extension) { return; }
        std::string name = env.runtime + "/zeroc-icons-XXXXXX";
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
