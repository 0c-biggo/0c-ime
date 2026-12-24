//go:build linux

// Package linuxinstall 是 Linux 完整套件的安裝工具（#412）：驗證套件、安裝、回復、還原個人詞庫與移除。
//
// 它取代 0.2.18 以前套件裡的 install.py（scripts/install_package.py）。
// 使用者端不需要 python3。套件的 bin/0c-update bundle
// 就是安裝工具，套件仍附一支只轉交參數的 install.py，給 0.2.18 以前的更新器與舊文件用。
//
// 備份（backups/0c-install-*）的目錄配置、transaction.json 與安裝收據的格式不變：舊版 install.py 建立的備份
// 這裡讀得懂，這裡建立的備份在回復到舊版後、舊版的 tools/install.py 也讀得懂。
package linuxinstall

import (
	"regexp"
)

type pair struct{ src, dst string }

const (
	// StableUpdater 是排程（systemd）與外殼選單執行的 0c-update；由更新器管理，不在收據裡（見 refreshStableUpdater）。
	StableUpdater = ".local/share/zuin/bin/0c-update"
	// managedDir 是安裝工具自己的目錄。整個目錄連到別處可以（#250），裡面的項目不行：更新與回復靠同一個檔案系統上的改名
	// （神經模型、核心版本目錄），清理舊備份會刪內容（#179），連到別處就不成立。
	managedDir = ".local/share/zuin"
)

// payload 是每個套件都有的檔案（套件內路徑 → 家目錄內路徑），順序就是安裝順序。
var payload = []pair{
	{"bin/0c-update", ".local/bin/0c-update"},
	{"install.py", ".local/share/zuin/tools/install.py"},
	{"bin/0c-server", ".local/bin/0c-server"},
	{"bin/0c-trace", ".local/bin/0c-trace"},
	{"lib/lib0c.so", ".local/lib/fcitx5/lib0c.so"},
	{"config/0c-addon.conf", ".local/share/fcitx5/addon/0c.conf"},
	// 檔名是 Fcitx 記在每位使用者設定裡的輸入法 ID，不能改。
	{"config/0c-im.conf", ".local/share/fcitx5/inputmethod/zuin.conf"},
	{"data/lexicon.bin", ".local/share/zuin/data/lexicon.bin"},
	{"data/lm.bin", ".local/share/zuin/data/lm.bin"},
	{"data/manifest.json", ".local/share/zuin/data/manifest.json"},
	{"data/NOTICE.txt", ".local/share/zuin/data/NOTICE.txt"},
	{"data/report.txt", ".local/share/zuin/data/report.txt"},
}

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

const (
	iconTheme         = ".local/share/icons/hicolor"
	applicationsDir   = ".local/share/applications"
	classicUI         = ".config/fcitx5/conf/classicui.conf"
	kimpanelIndicator = ".local/share/gnome-shell/extensions/kimpanel@kde.org/indicator.js"
	kimpanelSpacing   = "config/kimpanel-spacing.js"
	kimpanelRecord    = ".local/share/0c/gnome/kimpanel-spacing.json"
	kimpanelStart     = "        // BEGIN 0c compact brand icons\n"
	kimpanelEnd       = "        // END 0c compact brand icons\n"
	kimpanelHook      = "    _setIcon(property) {\n"
)

var uiConfigs = []string{classicUI, ".config/fcitx5/conf/kimpanel.conf"}

// optional 是選用的檔案：套件有才安裝。舊的安裝紀錄沒有它們，所以不算回復時必備的檔案；套件沒帶時，移除先前安裝的
// 舊版（回復時放回），不留下沒人更新、收據也沒記錄的檔案。
var optional = func() []pair {
	out := []pair{
		{"bin/0c-settings", ".local/bin/0c-settings"},
		{"bin/0c-ibus", ".local/bin/0c-ibus"},
		// 只支援 stdio 的 AI 工具用的轉接（#126）；路徑不隨版本變動，設定程式把它填進範例。
		{"bin/0c-mcp", ".local/bin/0c-mcp"},
		{kimpanelSpacing, ".local/share/0c/gnome/kimpanel-spacing.js"},
	}
	out = append(out, statusIcons...)
	out = append(out, legacyStatusIcons...)
	for _, name := range []string{"words.bin", "bigram.bin", "manifest.json", "NOTICE.txt"} {
		out = append(out, pair{"data/english/" + name, ".local/share/zuin/data/english/" + name})
	}
	return out
}()

// englishRequired：英文資料包要嘛三個檔都在、要嘛都不在；詞頻包（格式 2，#358）另有 bigram.bin，只能跟著這三個檔一起出現。
var englishRequired = []string{"data/english/words.bin", "data/english/manifest.json", "data/english/NOTICE.txt"}

const (
	// IBus 外殼的登錄（0c-ibus register 寫入）。不是套件檔案；外殼移除或回復到沒有它的版本時一併清掉，
	// 免得 IBus 列出一個啟動不了的輸入法。
	ibusComponent     = ".local/share/ibus/component/0c.xml"
	ibusComponentName = "<name>org.biggo.ime.IBus</name>"
	ibusCache         = ".cache/ibus/bus/registry"
	ibusSource        = "('ibus', '0c')"
	// Debian 系 X11 桌面（Cinnamon、MATE、Xfce）讀不到 environment.d，0c-ibus register 把元件路徑寫在
	// ~/.xsessionrc 的這一段（cmd/0c-ibus/desktop.go）；移除時只拿掉這一段。
	ibusSessionRC    = ".xsessionrc"
	ibusSessionBegin = "# >>> 0c-ibus："
	ibusSessionEnd   = "# <<< 0c-ibus"
	// 0c-update 在執行時建立的應用程式選單項目（Exec 要絕對路徑）；解除安裝時一併移除，只動帶標記的檔案。
	desktopEntry  = ".local/share/applications/0c-settings.desktop"
	desktopIcon   = ".local/share/icons/hicolor/128x128/apps/0c-settings.png"
	desktopMarker = "X-0c-Managed=true"
)

// ibusToolkitEnv：0c-ibus register 讓 GTK／Qt 改用 IBus 輸入模組的設定檔與變數（cmd/0c-ibus/toolkit.go）；檔案也可能只是停用記號。
var ibusToolkitEnv = []pair{
	{".config/environment.d/92-0c-ibus-gtk.conf", "GTK_IM_MODULE"},
	{".config/environment.d/93-0c-ibus-qt.conf", "QT_IM_MODULES"},
}
var ibusEnv = []string{".config/environment.d/91-0c-ibus.conf", ".config/environment.d/92-0c-ibus-gtk.conf", ".config/environment.d/93-0c-ibus-qt.conf"}

// ibusUnits 是桌面啟動 ibus-daemon 的 systemd 使用者服務。
var ibusUnits = []string{"org.freedesktop.IBus.session.GNOME.service", "org.freedesktop.IBus.session.generic.service"}

// etcDir 是系統 environment 設定；測試換成暫存目錄。
var etcDir = "/etc"

// ibusSourceSchemas 是有靈犀注音的輸入來源清單：GNOME 與 Cinnamon（#237）。
var ibusSourceSchemas = []string{"org.gnome.desktop.input-sources", "org.cinnamon.desktop.input-sources"}

// legacy 是 zuin-* 版本（到 0.1.0-dev.15）的程式檔案。安裝時移入備份，回復可以放回那一版；移除時不動。
// engine.json（相容核心更新所指的引擎版本）同樣在完整安裝時移入備份，回復時放回。
var legacy = []string{".local/share/zuin/engine.json", ".local/bin/zuin-server", ".local/bin/zuin-trace", ".local/lib/fcitx5/libzuin.so",
	".local/share/fcitx5/addon/zuin.conf", ".config/environment.d/90-zuin.conf"}

const (
	receiptPath = ".local/share/zuin/install-receipt.json"
	pointerPath = ".local/share/zuin/engine.json"
	// 個人詞庫不屬於交易；另存一份供明確要求時還原。
	userStore  = ".local/share/zuin/user.json"
	savedUser  = "personal/user.json"
	vocabStore = ".local/share/zuin/vocab.json" // 自訂詞彙（#122、#127）跟著 user.json 備份與還原；舊版不認得它，照常輸入、不碰它。
	savedVocab = "personal/vocab.json"
	// neuralDir 是內附的神經模型（上千個檔案），以整個目錄安裝與回復，放在配對字典旁；0c-server 在那裡找它。
	neuralDir = ".local/share/zuin/neural"
	// addonConfSrc 是 Fcitx5 外殼的 addon 設定：安裝時把 Library 改寫成家目錄裡 lib0c 的絕對路徑（見 addonConf）。
	addonConfSrc = "config/0c-addon.conf"
	addonLibrary = ".local/lib/fcitx5/lib0c" // Fcitx5 自己補上 .so
	// addonEnv 是 0.1.0-dev.59 以前寫入的 addon 搜尋路徑。新版不需要；安裝時只移除舊版寫的設定（見 addonEnvCleanup）。
	addonEnv = ".config/environment.d/90-0c.conf"
	// zuinRestore：#93 卡住時換上新外殼後，由 0c-update 在重新登入、外殼載入後把 zuin 補回輸入法清單一次的待辦
	// （cmd/0c-update 的 restoreStuckInputMethod 讀取並清除）。
	zuinRestore = ".local/share/zuin/update/fcitx-restore-zuin.json"
	backupsDir  = ".local/share/zuin/backups"
	lockPath    = ".local/share/zuin/upgrade.lock"
)

var servers = []string{"0c-server", "zuin-server"}
var oldAddonEnvComments = []string{"# 讓 Fcitx 5 在使用者目錄找", "# 靈犀注音 Fcitx5 外殼路徑"}

// systemAddonDir 認得各發行版的 Fcitx5 系統 addon 目錄：/usr/lib/<多架構>/fcitx5、/usr/lib64/fcitx5、/usr/lib/fcitx5 等。
var systemAddonDirPattern = regexp.MustCompile(`^/(usr/)?(local/)?lib[^/:]*(/[^/:]+)?/fcitx5$`)

// 回復時要看的 addon 設定與 environment.d（0.1.0-dev.15 以前是 zuin.conf、90-zuin.conf），依 environment.d 的讀取順序。
var addonConfs = []string{".local/share/fcitx5/addon/0c.conf", ".local/share/fcitx5/addon/zuin.conf"}
var addonEnvs = []string{addonEnv, ".config/environment.d/90-zuin.conf"}

// shellLibraries：libzuin.so 是 0.1.0-dev.15 以前的外殼。
var shellLibraries = []string{"lib0c.so", "libzuin.so"}

// installBackup 是 install 建立的備份目錄名稱（8 個 [a-z0-9_] 亂數字元，與舊版 install.py 的 tempfile.mkdtemp 相同）；
// 其他名稱（手動備份、make upgrade 的 upgrade-*、restore-user 另存的 0c-user-*）都不是安裝工具清理的對象。
var installBackup = regexp.MustCompile(`^0c-install-[a-z0-9_]{8}$`)

// selftestTemporary：新版 0c-update 換上穩定副本前的自我測試（#293）結束碼 75 是連不上索引等環境問題。
const selftestTemporary = 75

const relogin = "請登出再登入；如果靈犀注音還是沒有出現，請重新開機"

func lookup(pairs []pair, src string) string {
	for _, p := range pairs {
		if p.src == src {
			return p.dst
		}
	}
	panic("unknown bundle path " + src)
}

func optionalDst(src string) string { return lookup(optional, src) }

// RequiredFiles 是每個套件都要有的檔案（套件內路徑，依安裝順序）。
func RequiredFiles() []string {
	out := make([]string, len(payload))
	for i, p := range payload {
		out[i] = p.src
	}
	return out
}
