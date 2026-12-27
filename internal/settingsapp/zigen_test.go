//go:build zigen

package settingsapp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/product"
)

func TestZigenSettingsProgramNames(t *testing.T) {
	_, zigen := rustProducts(t)
	checkRustProduct(t, zigen)
	b, err := os.ReadFile("../../platforms/settings/tauri.zigen.conf.json")
	var conf struct{ ProductName, Identifier string }
	if err != nil || json.Unmarshal(b, &conf) != nil || conf.ProductName != product.Settings || conf.Identifier != product.SettingsID {
		t.Errorf("tauri.zigen.conf.json：%v %+v", err, conf)
	}
}

// 精靈的歡迎頁列出這一套的每一種輸入法。
func TestZigenInstallerListsEveryInputMethod(t *testing.T) {
	_, defines := setupScript(t)
	for _, m := range product.InputMethods {
		if !strings.Contains(defines["WELCOME"], m.Short) {
			t.Errorf("setup.nsi 的歡迎頁沒有%s：%s", m.Short, defines["WELCOME"])
		}
	}
}

func TestZigenPages(t *testing.T) {
	for _, page := range []string{"styles", "models", "input"} {
		if got := Page(page); got != "overview" {
			t.Errorf("%s 開到 %s", page, got)
		}
	}
	if got := Page("vocab"); got != "vocab" {
		t.Error(got)
	}
	if got := Page("candidates"); got != "candidates" {
		t.Error(got)
	}
}

func TestZigenIconsMatchTheSettingsApp(t *testing.T) {
	icons := filepath.Join("..", "..", "platforms", "settings", "icons")
	for name, embedded := range map[string][]byte{"128x128.png": icon, "icon.ico": ico} {
		want, err := os.ReadFile(filepath.Join(icons, "zigen", name))
		if err != nil || !bytes.Equal(embedded, want) {
			t.Errorf("%s 與 internal/settingsapp 的不一致：%v", name, err)
		}
		if zhuyin, _ := os.ReadFile(filepath.Join(icons, name)); bytes.Equal(embedded, zhuyin) {
			t.Errorf("%s 還是靈犀注音的圖示", name)
		}
	}
}
