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
