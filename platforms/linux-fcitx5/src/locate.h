// 找引擎與工具的共用規則（#181），與 Go 的 internal/installs 相同：每一項都先找官網安裝（家目錄），
// 再找系統安裝（發行版套件，make install PREFIX=/usr）。官網安裝的路徑與做法跟以前一樣：
// 引擎是 ~/.local/bin/0c-server、不帶參數（自己依 engine.json 轉交到核心更新的版本）；0c-update 先找
// 排程用的穩定副本 ~/.local/share/zuin/bin/0c-update，再找 ~/.local/bin/0c-update。系統安裝的引擎帶
// -data 指定系統字典。不依賴 Fcitx，方便單元測試。
#pragma once

#include <string>
#include <vector>

#include "product.h"

#ifndef ZC_SYSTEM_LIBEXECDIR
#define ZC_SYSTEM_LIBEXECDIR "/usr/libexec/" ZC_PRODUCT_ID
#endif
#ifndef ZC_SYSTEM_DATADIR
#define ZC_SYSTEM_DATADIR "/usr/share/" ZC_PRODUCT_ID
#endif

namespace zuin {

struct InstallDirs {
    std::string home;    // 使用者家目錄（空字串時不找官網安裝）
    std::string libexec; // 系統安裝的 libexec/0c
    std::string data;    // 系統安裝的 share/0c（字典在 data/ 底下）
};

// 原生版用 $HOME 和建置時的系統目錄。Flatpak 沙盒內只用擴充套件的 bin 和資料目錄，
// 環境不完整時兩種命令都回傳空路徑，不使用原生版的搜尋規則。
InstallDirs defaultInstallDirs();

struct ServerCommand {
    std::string path;              // 找不到任何安裝時是 "0c-server"（由 PATH 找）
    std::vector<std::string> args; // 系統安裝：{"-data", <系統字典>}
};

ServerCommand locateServer(const InstallDirs &dirs);
// 都找不到時回傳穩定副本的位置（與以前相同，執行失敗由呼叫端顯示）。
std::string locateUpdater(const InstallDirs &dirs);
// 選單用的 0c-update 是不是由套件管理員更新的系統安裝（與 Go 的 installs.PackageManaged 相同）：
// locateUpdater 找到的是系統 libexec 那一份，而且 <data>/distribution.json 寫 {"schema":1,"updates":"package-manager"}。
// 只看檔案，status 查詢失敗也不會變（#181）。
bool packageManaged(const InstallDirs &dirs);

} // namespace zuin
