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
	"slices"

	"github.com/0c-biggo/0c-ime/internal/product"
)

type pair struct{ src, dst string }

const (
	// StableUpdater 是排程（systemd）與外殼選單執行的 0c-update；由更新器管理，不在收據裡（見 refreshStableUpdater）。
	StableUpdater = product.LinuxData + "/bin/" + product.ID + "-update"
	// managedDir 是安裝工具自己的目錄。整個目錄連到別處可以（#250），裡面的項目不行：更新與回復靠同一個檔案系統上的改名
	// （神經模型、核心版本目錄），清理舊備份會刪內容（#179），連到別處就不成立。
	managedDir = product.LinuxData
)

// payload 是每個套件都有的檔案（套件內路徑 → 家目錄內路徑），順序就是安裝順序。
var payload = slices.Concat([]pair{
	{"bin/" + product.ID + "-update", ".local/bin/" + product.ID + "-update"},
}, installShim, []pair{
	{"bin/" + product.ID + "-server", ".local/bin/" + product.ID + "-server"},
	{"bin/" + product.ID + "-trace", ".local/bin/" + product.ID + "-trace"},
	{"lib/lib" + product.ID + ".so", ".local/lib/fcitx5/lib" + product.ID + ".so"},
	{"config/" + product.ID + "-addon.conf", addonConfDst},
}, inputMethodFiles, []pair{
	{"data/lexicon.bin", product.LinuxData + "/data/lexicon.bin"},
	{"data/lm.bin", product.LinuxData + "/data/lm.bin"},
	{"data/manifest.json", product.LinuxData + "/data/manifest.json"},
	{"data/NOTICE.txt", product.LinuxData + "/data/NOTICE.txt"},
	{"data/report.txt", product.LinuxData + "/data/report.txt"},
})

const (
	iconTheme         = ".local/share/icons/hicolor"
	applicationsDir   = ".local/share/applications"
	classicUI         = ".config/fcitx5/conf/classicui.conf"
	kimpanelIndicator = ".local/share/gnome-shell/extensions/kimpanel@kde.org/indicator.js"
	kimpanelSpacing   = "config/kimpanel-spacing.js"
	kimpanelRecord    = product.LinuxUser + "/gnome/kimpanel-spacing.json"
	kimpanelStart     = "        // BEGIN 0c compact brand icons\n"
	kimpanelEnd       = "        // END 0c compact brand icons\n"
	kimpanelHook      = "    _setIcon(property) {\n"
)

// optional 是選用的檔案：套件有才安裝。舊的安裝紀錄沒有它們，所以不算回復時必備的檔案；套件沒帶時，移除先前安裝的
// 舊版（回復時放回），不留下沒人更新、收據也沒記錄的檔案。
var optional = func() []pair {
	out := []pair{
		{"bin/" + product.ID + "-settings", ".local/bin/" + product.ID + "-settings"},
		{"bin/" + product.ID + "-ibus", ".local/bin/" + product.ID + "-ibus"},
		// 只支援 stdio 的 AI 工具用的轉接（#126）；路徑不隨版本變動，設定程式把它填進範例。
		{"bin/" + product.ID + "-mcp", ".local/bin/" + product.ID + "-mcp"},
		{kimpanelSpacing, product.LinuxUser + "/gnome/kimpanel-spacing.js"},
	}
	out = append(out, statusIcons...)
	out = append(out, legacyStatusIcons...)
	out = append(out, tableFiles...)
	for _, name := range []string{"words.bin", "bigram.bin", "manifest.json", "NOTICE.txt"} {
		out = append(out, pair{"data/english/" + name, product.LinuxData + "/data/english/" + name})
	}
	return out
}()

// englishRequired：英文資料包要嘛三個檔都在、要嘛都不在；詞頻包（格式 2，#358）另有 bigram.bin，只能跟著這三個檔一起出現。
var englishRequired = []string{"data/english/words.bin", "data/english/manifest.json", "data/english/NOTICE.txt"}

const (
	// IBus 外殼的登錄（0c-ibus register 寫入）。不是套件檔案；外殼移除或回復到沒有它的版本時一併清掉，
	// 免得 IBus 列出一個啟動不了的輸入法。
	ibusComponent     = ".local/share/ibus/component/" + product.ID + ".xml"
	ibusComponentName = "<name>" + product.Bus + ".IBus</name>"
	ibusCache         = ".cache/ibus/bus/registry"
	// Debian 系 X11 桌面（Cinnamon、MATE、Xfce）讀不到 environment.d，0c-ibus register 把元件路徑寫在
	// ~/.xsessionrc 的這一段（cmd/0c-ibus/desktop.go）；移除時只拿掉這一段。
	ibusSessionRC    = ".xsessionrc"
	ibusSessionBegin = "# >>> " + product.ID + "-ibus："
	ibusSessionEnd   = "# <<< " + product.ID + "-ibus"
	// 0c-update 在執行時建立的應用程式選單項目（Exec 要絕對路徑）；解除安裝時一併移除，只動帶標記的檔案。
	desktopEntry  = ".local/share/applications/" + product.ID + "-settings.desktop"
	desktopIcon   = ".local/share/icons/hicolor/128x128/apps/" + product.ID + "-settings.png"
	desktopMarker = "X-0c-Managed=true"
)

// ibusSources 是我們的 engine 在輸入來源清單裡的寫法。
var ibusSources = func() []string {
	var out []string
	for _, m := range product.InputMethods {
		out = append(out, "('ibus', '"+m.IBus+"')")
	}
	return out
}()

// ibusToolkitEnv：0c-ibus register 讓 GTK／Qt 改用 IBus 輸入模組的設定檔與變數（cmd/0c-ibus/toolkit.go）；檔案也可能只是停用記號。
var ibusToolkitEnv = []pair{
	{".config/environment.d/92-" + product.ID + "-ibus-gtk.conf", "GTK_IM_MODULE"},
	{".config/environment.d/93-" + product.ID + "-ibus-qt.conf", "QT_IM_MODULES"},
}
var ibusEnv = []string{".config/environment.d/91-" + product.ID + "-ibus.conf", ".config/environment.d/92-" + product.ID + "-ibus-gtk.conf", ".config/environment.d/93-" + product.ID + "-ibus-qt.conf"}

// ibusUnits 是桌面啟動 ibus-daemon 的 systemd 使用者服務。
var ibusUnits = []string{"org.freedesktop.IBus.session.GNOME.service", "org.freedesktop.IBus.session.generic.service"}

// etcDir 是系統 environment 設定；測試換成暫存目錄。
var etcDir = "/etc"

// ibusSourceSchemas 是有靈犀注音的輸入來源清單：GNOME 與 Cinnamon（#237）。
var ibusSourceSchemas = []string{"org.gnome.desktop.input-sources", "org.cinnamon.desktop.input-sources"}

const (
	receiptPath = product.LinuxData + "/install-receipt.json"
	pointerPath = product.LinuxData + "/engine.json"
	// 個人詞庫不屬於交易；另存一份供明確要求時還原。
	userStore  = product.LinuxData + "/user.json"
	savedUser  = "personal/user.json"
	vocabStore = product.LinuxData + "/vocab.json" // 自訂詞彙（#122、#127）跟著 user.json 備份與還原；舊版不認得它，照常輸入、不碰它。
	savedVocab = "personal/vocab.json"
	// neuralDir 是內附的神經模型（上千個檔案），以整個目錄安裝與回復，放在配對字典旁；0c-server 在那裡找它。
	neuralDir = product.LinuxData + "/neural"
	// addonConfSrc 是 Fcitx5 外殼的 addon 設定：安裝時把 Library 改寫成家目錄裡 lib0c 的絕對路徑（見 addonConf）。
	addonConfSrc = "config/" + product.ID + "-addon.conf"
	addonLibrary = ".local/lib/fcitx5/lib" + product.ID // Fcitx5 自己補上 .so
	addonConfDst = ".local/share/fcitx5/addon/" + product.ID + ".conf"
	// zuinRestore：#93 卡住時換上新外殼後，由 0c-update 在重新登入、外殼載入後把 zuin 補回輸入法清單一次的待辦
	// （cmd/0c-update 的 restoreStuckInputMethod 讀取並清除）。
	zuinRestore = product.LinuxData + "/update/fcitx-restore-zuin.json"
	backupsDir  = product.LinuxData + "/backups"
	lockPath    = product.LinuxData + "/upgrade.lock"
)

var oldAddonEnvComments = []string{"# 讓 Fcitx 5 在使用者目錄找", "# " + product.Name + " Fcitx5 外殼路徑"}

// systemAddonDir 認得各發行版的 Fcitx5 系統 addon 目錄：/usr/lib/<多架構>/fcitx5、/usr/lib64/fcitx5、/usr/lib/fcitx5 等。
var systemAddonDirPattern = regexp.MustCompile(`^/(usr/)?(local/)?lib[^/:]*(/[^/:]+)?/fcitx5$`)

// installBackup 是 install 建立的備份目錄名稱（8 個 [a-z0-9_] 亂數字元，與舊版 install.py 的 tempfile.mkdtemp 相同）；
// 其他名稱（手動備份、make upgrade 的 upgrade-*、restore-user 另存的 0c-user-*）都不是安裝工具清理的對象。
var installBackup = regexp.MustCompile(`^0c-install-[a-z0-9_]{8}$`)

// selftestTemporary：新版 0c-update 換上穩定副本前的自我測試（#293）結束碼 75 是連不上索引等環境問題。
const selftestTemporary = 75

const relogin = "請登出再登入；如果" + product.Name + "還是沒有出現，請重新開機"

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
