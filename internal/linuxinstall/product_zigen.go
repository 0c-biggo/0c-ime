//go:build linux && zigen

package linuxinstall

import "github.com/0c-biggo/0c-ime/internal/product"

// inputMethodFiles 是倉頡、速成的 Fcitx5 登記檔與詞庫（cmd/0c-zigen）。登記檔名是輸入法 ID，不能改。
var inputMethodFiles = []pair{
	{"config/0c-cangjie.conf", ".local/share/fcitx5/inputmethod/0c-cangjie.conf"},
	{"config/0c-quick.conf", ".local/share/fcitx5/inputmethod/0c-quick.conf"},
	{"data/zigen/quick.bin", product.LinuxData + "/data/zigen/quick.bin"},
	{"data/zigen/cangjie.bin", product.LinuxData + "/data/zigen/cangjie.bin"},
	{"data/zigen/manifest.json", product.LinuxData + "/data/zigen/manifest.json"},
	{"data/zigen/NOTICE.txt", product.LinuxData + "/data/zigen/NOTICE.txt"},
}

// tableFiles 是 0.9.9 起才有的輸入法：行列、大易，和碼表由使用者匯入的靈米與自訂碼表（docs/zigen-tables.md）。0.9.8 沒有
// 它們，所以是選用的檔案：那一版的套件與安裝紀錄沒有也算完整，回復時一併拿掉。
var tableFiles = []pair{
	{"config/0c-array.conf", ".local/share/fcitx5/inputmethod/0c-array.conf"},
	{"config/0c-dayi.conf", ".local/share/fcitx5/inputmethod/0c-dayi.conf"},
	{"data/zigen/array.bin", product.LinuxData + "/data/zigen/array.bin"},
	{"data/zigen/dayi.bin", product.LinuxData + "/data/zigen/dayi.bin"},
	{"icons/0c-zigen-array.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-array.svg"},
	{"icons/0c-zigen-dayi.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-dayi.svg"},
	{"config/0c-lingmi.conf", ".local/share/fcitx5/inputmethod/0c-lingmi.conf"},
	{"config/0c-table.conf", ".local/share/fcitx5/inputmethod/0c-table.conf"},
	{"icons/0c-zigen-lingmi.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-lingmi.svg"},
	{"icons/0c-zigen-table.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-table.svg"},
}

var statusIcons = []pair{
	{"icons/0c-zigen-cangjie.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-cangjie.svg"},
	{"icons/0c-zigen-quick.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-quick.svg"},
	{"icons/0c-zigen-english.svg", ".local/share/icons/hicolor/scalable/status/0c-zigen-english.svg"},
}

// engine.json 是相容核心更新所指的引擎版本，完整安裝時移入備份，回復時放回。
var legacy = []string{product.LinuxData + "/engine.json"}

// 以下是靈犀注音早期版本留下的東西，或它才會改的桌面設定。靈犀字根沒有這些舊版，也不碰另一套的檔案。
var (
	installShim       []pair
	legacyStatusIcons []pair
	uiConfigs         []string
	addonConfs        = []string{addonConfDst}
	addonEnvs         []string
)

const addonEnv = ""
