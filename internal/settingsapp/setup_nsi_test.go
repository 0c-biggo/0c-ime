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
	defines := map[string]string{}
	for range 2 { // 第二次展開 body 裡用到前面名稱的定義
		for _, m := range regexp.MustCompile(`(?m)^\s*!define (\w+) "?(.*?)"?$`).FindAllStringSubmatch(half+body, -1) {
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

// 安裝程序在建立捷徑之後、寫入標記檔之前被中止時（#138），只有 uninstall.exe 的保險刪得掉設定捷徑。
func TestUninstallerDeletesSettingsShortcut(t *testing.T) {
	body, _ := setupScript(t)
	want := `Delete "$SMPROGRAMS\` + ShortcutFolder + `\` + ShortcutName + `"`
	if !strings.Contains(body, want) {
		t.Fatalf("setup.nsi 的解除安裝沒有刪除 %s", want)
	}
}
