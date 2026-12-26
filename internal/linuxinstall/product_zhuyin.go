//go:build linux && !zigen

package linuxinstall

import "github.com/0c-biggo/0c-ime/internal/product"

// installShim 是只轉交參數的 install.py（scripts/install_package.py），給 0.2.18 以前的更新器與舊文件用。
var installShim = []pair{{"install.py", product.LinuxData + "/tools/install.py"}}

// inputMethodFiles 是 Fcitx5 的登記檔。檔名是 Fcitx 記在每位使用者設定裡的輸入法 ID，不能改。
var inputMethodFiles = []pair{{"config/0c-im.conf", ".local/share/fcitx5/inputmethod/zuin.conf"}}

// tableFiles 只有靈犀字根有。
var tableFiles []pair

// statusIcons 是自有的彩色狀態圖示；legacyStatusIcons 是舊套件曾附的單色圖。新版不再附單色圖，避免 Kimpanel
// 優先選它而失去綠底；保留它們的交易路徑，才能清除、降版及回復舊套件。
var statusIcons = []pair{
	{"icons/0c-zhuyin.svg", ".local/share/icons/hicolor/scalable/status/0c-zhuyin.svg"},
	{"icons/0c-english.svg", ".local/share/icons/hicolor/scalable/status/0c-english.svg"},
}
var legacyStatusIcons = []pair{
	{"icons/0c-zhuyin-symbolic.svg", ".local/share/icons/hicolor/scalable/status/0c-zhuyin-symbolic.svg"},
	{"icons/0c-english-symbolic.svg", ".local/share/icons/hicolor/scalable/status/0c-english-symbolic.svg"},
}

// uiConfigs 是安裝時關掉「偏好文字圖示」的 Fcitx5 介面設定。
var uiConfigs = []string{classicUI, ".config/fcitx5/conf/kimpanel.conf"}

// legacy 是 zuin-* 版本（到 0.1.0-dev.15）的程式檔案。安裝時移入備份，回復可以放回那一版；移除時不動。
// engine.json（相容核心更新所指的引擎版本）同樣在完整安裝時移入備份，回復時放回。
var legacy = []string{product.LinuxData + "/engine.json", ".local/bin/zuin-server", ".local/bin/zuin-trace", ".local/lib/fcitx5/libzuin.so",
	".local/share/fcitx5/addon/zuin.conf", ".config/environment.d/90-zuin.conf"}

// addonEnv 是 0.1.0-dev.59 以前寫入的 addon 搜尋路徑。新版不需要；安裝時只移除舊版寫的設定（見 addonEnvCleanup）。
const addonEnv = ".config/environment.d/90-0c.conf"

// 回復時要看的 addon 設定與 environment.d（0.1.0-dev.15 以前是 zuin.conf、90-zuin.conf），依 environment.d 的讀取順序。
var addonConfs = []string{addonConfDst, ".local/share/fcitx5/addon/zuin.conf"}
var addonEnvs = []string{addonEnv, ".config/environment.d/90-zuin.conf"}
