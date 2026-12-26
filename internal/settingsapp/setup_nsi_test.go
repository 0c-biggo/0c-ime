package settingsapp

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// setupScript 是安裝精靈的腳本，展開這套產品的名稱。
func setupScript(t *testing.T) (string, map[string]string) {
	t.Helper()
	b, err := os.ReadFile("../../platforms/windows/installer/setup.nsi")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(b), "!ifdef ZIGEN\n")
	half, rest, _ := strings.Cut(rest, "!else\n")
	zhuyin, body, _ := strings.Cut(rest, "!endif\n")
	if !product.Zigen {
		half = zhuyin
	}
	body = half + body
	defines := map[string]string{}
	for range 2 { // 第二次展開 body 裡用到前面名稱的定義
		for _, m := range regexp.MustCompile(`(?m)^\s*!define (\w+) "?(.*?)"?$`).FindAllStringSubmatch(body, -1) {
			defines[m[1]] = m[2]
		}
		for k, v := range defines {
			body = strings.ReplaceAll(body, "${"+k+"}", v)
		}
	}
	return body, defines
}

// 兩套裝在同一個帳號：精靈寫入的名稱要和 0c-update、設定程式用的相同，也就不會和另一套相同。
func TestInstallerHeaderMatchesProduct(t *testing.T) {
	_, got := setupScript(t)
	for k, want := range map[string]string{
		"PRODUCT_NAME": product.Name, "PRODUCT_ID": product.ID, "DATA_DIR": product.WindowsData, "ARP_ID": product.WindowsUninstall,
		"PREFIX_LENGTH": strconv.Itoa(len(product.ID + "-update: ")),
	} {
		if got[k] != want {
			t.Errorf("setup.nsi 的 %s 是 %q，應為 %q", k, got[k], want)
		}
	}
}

// 「已安裝的應用程式」要有自己的圖示；解除安裝要連圖示檔一起刪，否則安裝目錄留得下來。
func TestInstallerRegistersIcon(t *testing.T) {
	body, _ := setupScript(t)
	for _, want := range []string{`File "app.ico"`, `"DisplayIcon" "$INSTDIR\app.ico"`, `Delete "$INSTDIR\app.ico"`} {
		if !strings.Contains(body, want) {
			t.Errorf("setup.nsi 沒有 %s", want)
		}
	}
}

// 升級時連不上更新索引，穩定副本會留在舊版；解除安裝要先跑新的那份，否則這一版的清理步驟不會執行。
func TestUninstallerRunsTheNewerUpdaterFirst(t *testing.T) {
	body, _ := setupScript(t)
	_, un, _ := strings.Cut(body, `Section "Uninstall"`)
	compare := strings.Index(un, "${If} $7 U< $5")
	run := strings.Index(un, "nsExec::ExecToStack")
	if compare < 0 || run < compare || strings.Count(un, "GetDLLVersion") != 2 {
		t.Fatal("setup.nsi 的解除安裝要先比較穩定副本與內附更新器的版本，再執行新的那份")
	}
}

// 安裝程序在建立捷徑之後、寫入標記檔之前被中止時（#138），只有 uninstall.exe 的保險刪得掉設定捷徑。
func TestUninstallerDeletesSettingsShortcut(t *testing.T) {
	body, _ := setupScript(t)
	want := `Delete "$SMPROGRAMS\` + ShortcutFolder + `\` + ShortcutName + `"`
	if !strings.Contains(body, want) {
		t.Fatalf("setup.nsi 的解除安裝沒有刪除 %s", want)
	}
}

// 靈犀字根裝好後還要選輸入法、匯入碼表，完成頁預設勾選開設定程式；由檔案總管開，不帶精靈的系統管理員權限。
// 靈犀注音的完成頁沒有這個勾選。
func TestFinishPageOpensZigenSettings(t *testing.T) {
	body, _ := setupScript(t)
	if !product.Zigen {
		if strings.Contains(body, "MUI_FINISHPAGE_RUN") {
			t.Fatal("靈犀注音的完成頁不能多出勾選")
		}
		return
	}
	for _, want := range []string{
		"!define MUI_FINISHPAGE_RUN\n", `!define MUI_FINISHPAGE_RUN_TEXT "開啟` + product.Settings + `"`,
		`Exec '"$WINDIR\explorer.exe" "$LOCALAPPDATA\` + product.WindowsData + `\bin\` + product.ID + `-settings.exe"'`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("setup.nsi 沒有 %s", want)
		}
	}
	if strings.Contains(body, "MUI_FINISHPAGE_RUN_NOTCHECKED") {
		t.Error("預設要勾選")
	}
}
