//go:build !zigen

package product

const (
	// Zigen 是靈犀字根。
	Zigen = false

	ID       = "0c"     // 收據、套件與更新索引的 product；也是程式名的前綴（0c-server、lib0c.so）
	Name     = "靈犀注音"   // 產品名稱
	Methods  = "「靈犀注音」" // 請使用者切換或加入輸入法時的說法
	Settings = "靈犀注音設定" // 設定程式的名稱
	Mode     = "注音"     // 中英切換時英文的另一邊，畫面上怎麼稱呼

	// SettingsID 是設定程式的識別碼（macOS 的 bundle ID、Tauri 的 identifier），platforms/settings/src/product.rs 有同一份。
	SettingsID = "com.biggo.0c.settings"

	// Feed 是正式發布的已簽章索引（S3 bucket 0c-releases，公開路徑 https://s3.biggo.com/0c-releases/<key>）。
	Feed = "https://s3.biggo.com/0c-releases/feeds/public-beta.json"

	Bus = "org.biggo.ime" // D-Bus 名稱的前綴

	LinuxData    = ".local/share/zuin" // 程式管理的檔案：資料包、收據、備份、更新狀態
	LinuxUser    = ".local/share/0c"   // settings.json 與桌面整合的紀錄
	LinuxRuntime = "0c/0c.sock"        // $XDG_RUNTIME_DIR 底下的引擎連線
	LinuxState   = "zuin"              // $XDG_STATE_HOME 底下的本機 UX 紀錄

	MacApp      = "0c.app"
	MacBundle   = "com.biggo.inputmethod.0c"
	MacData     = "Library/Application Support/0c"
	MacCaches   = "Library/Caches/0c"
	MacAgent    = "com.biggo.0c.update"
	MacLauncher = "com.biggo.0c.settings-launcher"

	// 0.1.0-dev.21 以前的 App 與目錄：升級、回復與移除時要認得。
	MacLegacyApp    = "Zuin.app"
	MacLegacyBundle = "org.zuin.inputmethod.Zuin"
	MacLegacyData   = "Library/Application Support/Zuin"
	MacLegacyCaches = "Library/Caches/Zuin"

	WindowsData      = "Zuin" // %LOCALAPPDATA% 底下
	WindowsPipe      = `\\.\pipe\0c`
	WindowsUninstall = "0c-Zhuyin"
	WindowsToast     = "Zuin.0c.Update"
	WindowsWindow    = "ZuinCandidateWindow"
	WindowsProtocol  = "zc-update"
	WindowsCLSID     = "{138C35D0-7F08-4CEF-BA90-C34C16301528}" // TSF text service
)

// InputMethods 是這套產品登記的輸入法。
var InputMethods = []InputMethod{
	{Kind: "zhuyin", Name: Name, Symbol: "中", Icon: "0c-zhuyin", Fcitx: "zuin", IBus: "0c", TSF: "{EF62F743-9855-4C94-A658-1F0F98B7B840}"},
}

const EnglishIcon = "0c-english" // 英文模式的狀態圖示

// 0.1.0-dev.15 以前的靈犀注音用 zuin-* 檔名；沒有更新過的安裝仍可能在執行。
var (
	LinuxServers = []string{ID + "-server", "zuin-server"}    // 引擎的行程名稱
	LinuxShells  = []string{"lib" + ID + ".so", "libzuin.so"} // Fcitx5 外殼的檔名
)
