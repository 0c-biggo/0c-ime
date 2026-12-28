// 每個情境各啟動一個行程，模擬 Fcitx 載入外殼時的環境，不需要安裝 Flatpak。
#include "../src/client.h"
#include "../src/locate.h"
#include "../src/menu.h"
#include "../src/tray-icons.h"

#include <cassert>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <string_view>
#include <vector>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>

namespace fs = std::filesystem;

static bool sandbox;
extern "C" int __real_access(const char *, int);
extern "C" int __wrap_access(const char *path, int mode) {
    if (std::string_view(path) == "/.flatpak-info") { return sandbox ? 0 : -1; }
    return __real_access(path, mode);
}

// 讓新 socket 連線失敗，檢查連舊版的第二次嘗試也留在同一個環境。
static std::vector<std::string> sockets;
extern "C" int __wrap_connect(int, const sockaddr *addr, socklen_t) {
    assert(addr->sa_family == AF_UNIX);
    sockets.emplace_back(reinterpret_cast<const sockaddr_un *>(addr)->sun_path);
    return sockets.size() == 2 ? 0 : -1;
}

static void launcher(const fs::path &path) {
    fs::create_directories(path.parent_path());
    std::ofstream(path) << "#!/bin/sh\necho \"$0 $*\"\n";
    fs::permissions(path, fs::perms::owner_exec, fs::perm_options::add);
}

int main(int argc, char **argv) {
    assert(argc == 2);
    const std::string_view scenario = argv[1];
    sandbox = scenario != "host";
    char tmp[] = "/tmp/0c-flatpak-XXXXXX";
    if (!mkdtemp(tmp) || chdir(tmp) != 0) { return 1; }
    const std::string home = std::string(tmp) + "/home", rt = std::string(tmp) + "/run";
    const std::string runtime = rt + ZC_FLATPAK_RUNTIME;
    fs::create_directories(runtime);
    setenv("HOME", home.c_str(), 1);
    setenv("XDG_RUNTIME_DIR", rt.c_str(), 1);
    setenv("FLATPAK_ID", ZC_FLATPAK_APP, 1);
    launcher(home + "/.local/bin/0c-server");
    launcher(home + "/.local/share/zuin/bin/0c-update");
    launcher(ZC_FLATPAK_BIN "/0c-server");
    launcher(ZC_FLATPAK_BIN "/0c-update");
    if (scenario == "wrong-app") { setenv("FLATPAK_ID", "org.example.Other", 1); }
    if (scenario == "no-runtime") { unsetenv("XDG_RUNTIME_DIR"); }
    if (scenario == "relative") { setenv("XDG_RUNTIME_DIR", "run", 1); }
    if (scenario == "no-server") { fs::remove(ZC_FLATPAK_BIN "/0c-server"); }
    if (scenario == "bad-updater") { fs::permissions(ZC_FLATPAK_BIN "/0c-update", fs::perms::owner_read); }
    if (scenario == "directory") {
        fs::remove(ZC_FLATPAK_BIN "/0c-server");
        fs::create_directory(ZC_FLATPAK_BIN "/0c-server");
    }

    auto dirs = zuin::defaultInstallDirs();
    auto server = zuin::locateServer(dirs);
    zuin::Client client;
    std::string out;
    if (!sandbox) {
        // 只有 FLATPAK_ID，仍用原生路徑與穩定副本。
        assert(server.path == home + "/.local/bin/0c-server" && server.args.empty());
        assert(zuin::updaterPath() == home + "/.local/share/zuin/bin/0c-update");
        assert(ZeroCTrayIcons().resolve("0c-zhuyin") == "0c-zhuyin");
    } else if (scenario == "extension") {
        assert(dirs.home.empty() && server.path == ZC_FLATPAK_BIN "/0c-server");
        assert((server.args == std::vector<std::string>{"-data", ZC_SYSTEM_DATADIR "/data"}));
        fs::create_directories(dirs.data);
        std::ofstream(dirs.data + "/distribution.json") << R"({"schema":1,"updates":"package-manager"})";
        assert(zuin::readStatus("").packageManaged);
        assert(zuin::runUpdater(zuin::settingsCommand(false), &out, 3));
        assert(out == ZC_FLATPAK_BIN "/0c-update open-settings\n");

        const fs::path icons = "./addon/share/icons/hicolor/scalable/status";
        fs::create_directories(icons);
        std::ofstream(icons / "0c-zhuyin.svg") << "中";
        // 只複製到第一張就失敗時，清掉半成品並改用圖示名稱。
        ZeroCTrayIcons incomplete;
        assert(incomplete.resolve("0c-zhuyin") == "0c-zhuyin" && fs::is_empty(runtime));
        std::ofstream(icons / "0c-english.svg") << "英";
        {
            ZeroCTrayIcons tray;
            for (auto name : {"0c-zhuyin", "0c-english"}) {
                fs::path file = tray.resolve(name);
                assert(file.parent_path().parent_path() == runtime && fs::is_regular_file(file));
                assert(file.filename() == std::string(name) + ".svg");
            }
        }
        assert(fs::is_empty(runtime));
    } else {
        assert(dirs.home.empty() && dirs.libexec.empty() && dirs.data.empty());
        assert(server.path.empty() && zuin::updaterPath().empty());
        assert(!zuin::runUpdater({"status"}, &out, 3));
        assert(!client.connect() && sockets.empty());
        assert(ZeroCTrayIcons().resolve("0c-english") == "0c-english");
    }
    if (!sandbox || scenario == "extension") {
        assert(client.connect());
        const auto &base = sandbox ? runtime : rt;
        assert((sockets == std::vector<std::string>{base + "/0c/0c.sock", base + "/zuin/zuin.sock"}));
    }
    fs::current_path("/");
    fs::remove_all(tmp);
}
