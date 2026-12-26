//go:build zigen

package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// 靈犀字根的安裝、更新、回復與移除只動自己的 App；同一個資料夾裡的靈犀注音（0c.app，以及更早的 Zuin.app）原封不動。
func TestMacZigenLeavesZhuyinAlone(t *testing.T) {
	home := t.TempDir()
	p := MacPaths{InputMethods: filepath.Join(home, "Library/Input Methods"), Support: filepath.Join(home, product.MacData)}
	others := map[string]string{}
	for _, name := range []string{"0c.app/Contents/MacOS/0c", "0c.app/Contents/Info.plist", "Zuin.app/Contents/MacOS/Zuin"} {
		file := filepath.Join(p.InputMethods, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte(name), 0o755)
		others[file] = name
	}
	step := func(name, version string) {
		t.Helper()
		for file, want := range others {
			if b, _ := os.ReadFile(file); string(b) != want {
				t.Fatalf("%s 之後 %s 變成 %q", name, file, b)
			}
		}
		if got, _, _ := strings.Cut(appVersion(t, p), " "); got != version {
			t.Fatalf("%s 之後是 %s，應為 %s", name, got, version)
		}
	}
	for _, v := range []string{"0.1.0", "0.1.1"} {
		app, _, err := InstallMac(macBundle(t, v), "arm64", p)
		if err != nil || app != filepath.Join(p.InputMethods, "0c-zigen.app") {
			t.Fatal(app, err)
		}
		step("安裝 "+v, v)
	}
	if MacShell(p.app()) != filepath.Join(p.InputMethods, "0c-zigen.app/Contents/MacOS/0c-zigen") {
		t.Fatal(MacShell(p.app()))
	}
	r, err := RollbackMac(p)
	if err != nil || r.App != p.app() {
		t.Fatal(r, err)
	}
	step("回復", "0.1.0")
	if _, err := UninstallMac(p); err != nil {
		t.Fatal(err)
	}
	step("移除", "absent")
	if _, err := RollbackMac(p); err != nil {
		t.Fatal(err)
	}
	step("移除後恢復", "0.1.0")
}

// 沒有 App 欄位的收據是 Zuin.app 時代的，靈犀字根沒有；當成有效會把整個 Input Methods 資料夾當成 App。
func TestMacZigenRefusesReceiptsWithoutAnApp(t *testing.T) {
	home := t.TempDir()
	p := MacPaths{InputMethods: filepath.Join(home, "Input Methods"), Support: filepath.Join(home, "0c-zigen")}
	os.MkdirAll(p.InputMethods, 0o755)
	os.MkdirAll(p.Support, 0o755)
	for _, app := range []string{"", "Zuin.app", "0c.app"} {
		if err := writeJSON(p.receipt(), &MacReceipt{Schema: 1, Product: product.ID, Version: "0.1.0", App: app, Active: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := UninstallMac(p); err == nil {
			t.Fatalf("接受了 App 是 %q 的收據", app)
		}
		if _, err := os.Stat(p.InputMethods); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMacZigenBundleNeedsItsData(t *testing.T) {
	bundle := macBundle(t, "0.1.0")
	if _, err := Verify(bundle, "darwin", "arm64"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(bundle, "release.json"))
	os.WriteFile(filepath.Join(bundle, "release.json"), []byte(strings.ReplaceAll(string(b), "zigen/quick.bin", "zigen/other.bin")), 0o600)
	if _, err := Verify(bundle, "darwin", "arm64"); err == nil || !strings.Contains(err.Error(), "zigen/quick.bin") {
		t.Fatalf("少了速成的詞庫仍通過：%v", err)
	}
	// 0.9.8 沒有行列、大易：更新後要回復得了。
	bundle = macBundle(t, "0.9.8")
	var r Release
	b, _ = os.ReadFile(filepath.Join(bundle, "release.json"))
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"array.bin", "dayi.bin"} {
		name = MacApp + "/Contents/Resources/data/zigen/" + name
		if err := os.Remove(filepath.Join(bundle, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
		delete(r.Files, name)
	}
	if err := writeJSON(filepath.Join(bundle, "release.json"), r); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(bundle, "darwin", "arm64"); err != nil {
		t.Fatal("0.9.8 的套件：", err)
	}
}
