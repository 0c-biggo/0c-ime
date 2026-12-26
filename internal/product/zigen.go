//go:build zigen

package product

const (
	Zigen = true

	ID       = "0c-zigen"
	Name     = "靈犀字根"
	Methods  = "靈犀字根"
	Settings = "靈犀字根設定"
	Mode     = "中文"

	SettingsID = "com.biggo.zigen.settings"

	Feed = "https://s3.biggo.com/0c-releases/feeds/zigen-public-beta.json"

	Bus = "org.biggo.zigen"

	LinuxData    = ".local/share/0c-zigen"
	LinuxUser    = LinuxData
	LinuxRuntime = "0c-zigen/0c-zigen.sock"
	LinuxState   = "0c-zigen"

	// macOS 的識別碼不以靈犀注音的識別碼開頭：已發布的版本有以開頭比對自己輸入模式的地方。
	MacApp      = "0c-zigen.app"
	MacBundle   = "com.biggo.inputmethod.zigen"
	MacData     = "Library/Application Support/0c-zigen"
	MacCaches   = "Library/Caches/0c-zigen"
	MacAgent    = "com.biggo.zigen.update"
	MacLauncher = "com.biggo.zigen.settings-launcher"

	// 靈犀字根沒有舊名稱；Zuin 的 App 與個人詞庫屬於靈犀注音，不讀、不搬、不刪。
	MacLegacyApp    = ""
	MacLegacyBundle = ""
	MacLegacyData   = ""
	MacLegacyCaches = ""

	WindowsData      = "0c-Zigen"
	WindowsPipe      = `\\.\pipe\0c-zigen`
	WindowsUninstall = "0c-Zigen"
	WindowsToast     = "Zigen.0c.Update"
	WindowsWindow    = "ZigenCandidateWindow"
	WindowsProtocol  = "zc-zigen-update"
	WindowsCLSID     = "{21D8866A-6BEB-4EA0-A9CC-0E87BF3808D3}"
)

var InputMethods = []InputMethod{
	{Kind: "cangjie", Name: "靈犀倉頡", Short: "倉頡", Symbol: "倉", Icon: "0c-zigen-cangjie", Fcitx: "0c-cangjie", IBus: "0c-cangjie", TSF: "{41E9D178-6C91-4544-BE81-5AAF7329CD78}"},
	{Kind: "quick", Name: "靈犀速成", Short: "速成", Symbol: "速", Icon: "0c-zigen-quick", Fcitx: "0c-quick", IBus: "0c-quick", TSF: "{6CD813AA-2767-4B7B-9FA9-8AAD75F7FFFC}"},
	{Kind: "array", Name: "靈犀行列", Short: "行列", Symbol: "列", Icon: "0c-zigen-array", Fcitx: "0c-array", IBus: "0c-array", TSF: "{38EAEFB1-89F4-4C9B-B582-54FAB2DFB306}"},
	{Kind: "dayi", Name: "靈犀大易", Short: "大易", Symbol: "易", Icon: "0c-zigen-dayi", Fcitx: "0c-dayi", IBus: "0c-dayi", TSF: "{2F728152-DB2C-43C5-ADBD-2F8D91637E9D}"},
	{Kind: "lingmi", Name: "靈米", Short: "靈米", Symbol: "米", Icon: "0c-zigen-lingmi", Fcitx: "0c-lingmi", IBus: "0c-lingmi", TSF: "{82F80712-CBE4-4461-A8F2-4452EF32CF6D}", Table: true},
	{Kind: "table", Name: "靈犀自訂碼表", Short: "自訂", Symbol: "自", Icon: "0c-zigen-table", Fcitx: "0c-table", IBus: "0c-table", TSF: "{345D4044-D810-46E4-9EB4-9C25D908CB8C}", Table: true},
}

const EnglishIcon = "0c-zigen-english"

var (
	LinuxServers = []string{ID + "-server"}
	LinuxShells  = []string{"lib" + ID + ".so"}
)
