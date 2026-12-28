//go:build linux && zigen

package linuxinstall

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/zigentest"
)

// 靈犀注音（含 0.1.0-dev.15 以前的檔名）裝在同一個帳號時，靈犀字根的安裝、回復與移除都不碰它的檔案。
func TestZigenLeavesZhuyinAlone(t *testing.T) {
	f := newFixture(t)
	zhuyin := []string{".local/bin/0c-server", ".local/bin/zuin-server", ".local/bin/0c-update", ".local/lib/fcitx5/lib0c.so", ".local/lib/fcitx5/libzuin.so",
		".local/share/fcitx5/addon/0c.conf", ".local/share/fcitx5/inputmethod/zuin.conf", ".local/share/zuin/user.json", ".local/share/zuin/install-receipt.json",
		".local/share/icons/hicolor/scalable/status/0c-english.svg", ".config/environment.d/90-0c.conf", ".config/environment.d/90-zuin.conf",
		".config/environment.d/92-0c-ibus-gtk.conf", ".local/share/ibus/component/0c.xml", classicUI}
	for _, p := range zhuyin {
		f.write(p, "FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/fcitx5\n# "+p+"\n")
	}
	f.write(ibusSessionRC, "# >>> 0c-ibus：x\nexport A=1\n# <<< 0c-ibus\n")
	before := f.snapshot()
	same := func(when string) {
		t.Helper()
		after := f.snapshot()
		for p, want := range before {
			if after[p] != want && p != rel(f.home, f.user) {
				t.Errorf("%s動到了 %s：%q", when, p, after[p])
			}
		}
	}
	if !firstInstall(f.home) {
		t.Error("只有靈犀注音時是第一次安裝靈犀字根")
	}
	for _, icon := range statusIcons {
		f.put(icon.src, "<svg/>")
	}
	f.install()
	same("安裝")
	for _, p := range append(append([]pair{}, payload...), statusIcons...) {
		if !f.exists(p.dst) {
			t.Errorf("沒有裝 %s", p.dst)
		}
		if strings.Contains(p.dst, "zuin") {
			t.Errorf("%s 是靈犀注音的位置", p.dst)
		}
	}
	f.release.Version = "0.1.0-beta.2"
	f.put("bin/0c-zigen-server", "newer")
	f.rollback(f.install())
	same("回復")
	if got := f.read(".local/bin/0c-zigen-server"); got != "new bin/0c-zigen-server" {
		t.Errorf("回復後引擎 = %q", got)
	}
	f.uninstall()
	same("移除")
	for _, p := range payload {
		if f.exists(p.dst) && !strings.HasPrefix(p.src, "data/") { // 字典照原本的做法留著
			t.Errorf("移除後還有 %s", p.dst)
		}
	}
}

// 兩套都登錄在 IBus 時共用元件目錄與 GTK／Qt 設定：移除一套不清掉環境變數，另一套才能繼續打字。
func TestZigenUnregisterKeepsSharedIBusEnvironment(t *testing.T) {
	for _, other := range []bool{true, false} {
		f := newFixture(t)
		homeDir = func() (string, error) { return f.home, nil }
		run = func(_ time.Duration, name string, args ...string) (result, error) {
			f.calls = append(f.calls, strings.Join(append([]string{name}, args...), " "))
			if len(args) > 0 && args[0] == "get" {
				return result{Stdout: "[('ibus', '0c'), ('ibus', '0c-quick'), ('ibus', '0c-cangjie')]\n"}, nil
			}
			return result{}, nil
		}
		f.write(ibusComponent, ibusComponentName)
		f.write(ibusToolkitEnv[0].src, "GTK_IM_MODULE=ibus\n")
		if other {
			f.write(".local/share/ibus/component/0c.xml", "<name>org.biggo.ime.IBus</name>")
		}
		if done, err := ibusUnregister(f.home); err != nil || !done {
			t.Fatal(done, err)
		}
		calls := strings.Join(f.calls, "\n")
		if got := strings.Contains(calls, "unset-environment"); got == other {
			t.Errorf("另一套登錄 = %v，清環境變數 = %v：\n%s", other, got, calls)
		}
		if !strings.Contains(calls, "gsettings set org.gnome.desktop.input-sources sources [('ibus', '0c')]") {
			t.Errorf("輸入來源應只留靈犀注音：\n%s", calls)
		}
		if f.exists(ibusComponent) || f.exists(".local/share/ibus/component/0c.xml") != other {
			t.Error("元件檔不對")
		}
	}
}

// 從只有倉頡與速成的 0.9.8 更新：多登記兩種，但不改使用者的 Fcitx5 清單與 IBus 輸入來源；回復後拿掉登記檔。
// 0.9.8 的套件與安裝紀錄沒有這些檔案，也要能核對與回復。
func TestZigenUpdateFromTwoInputMethods(t *testing.T) {
	f := newFixture(t)
	homeDir = func() (string, error) { return f.home, nil }
	for _, icon := range statusIcons {
		f.put(icon.src, "<svg/>")
	}
	const profile = ".config/fcitx5/profile"
	f.write(profile, "[Groups/0]\nName=Default\nDefaultIM=0c-quick\n\n[Groups/0/Items/0]\nName=0c-quick\n")
	want := f.read(profile)
	check := func(when string, installed bool) {
		t.Helper()
		if f.read(profile) != want {
			t.Errorf("%s動到 Fcitx5 的清單：%q", when, f.read(profile))
		}
		for _, call := range f.calls {
			if strings.Contains(call, "gsettings") {
				t.Errorf("%s動到輸入來源：%s", when, call)
			}
		}
		for _, p := range tableFiles {
			if f.exists(p.dst) != installed {
				t.Errorf("%s後 %s 存在 = %v", when, p.dst, !installed)
			}
		}
	}
	f.release.Version = "0.9.8"
	f.rehash()
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal("0.9.8 的套件：", err)
	}
	first := f.install()
	check("安裝 0.9.8 ", false)

	f.release.Version = "0.9.9"
	f.put(tableFiles[0].src, "x")
	f.rehash()
	if _, err := Verify(f.bundle); err == nil {
		t.Error("只有一部分檔案的套件應該不收")
	}
	for _, p := range tableFiles {
		f.put(p.src, "new")
	}
	f.rehash()
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	backup := f.install()
	check("更新", true)
	f.rollback(backup)
	check("回復", false)
	f.rollback(first) // 0.9.8 自己的安裝紀錄
}

func TestZigenDayiUpgrade(t *testing.T) {
	t.Run("regular", func(t *testing.T) { testDayiUpgrade(t, false) })
	t.Run("symlink", func(t *testing.T) { testDayiUpgrade(t, true) })
}

func testDayiUpgrade(t *testing.T, linked bool) {
	f := newFixture(t)
	homeDir = func() (string, error) { return f.home, nil }
	for _, p := range tableFiles {
		f.put(p.src, "old")
	}
	old := string(zigentest.OldDayi(t))
	const data = "data/zigen/dayi.bin"
	const installed = product.LinuxData + "/" + data
	const cache = product.LinuxData + "/tables/dayi.bin"
	f.release.Version = "0.9.12"
	f.put(data, old)
	f.install()
	if linked {
		if err := os.Symlink(t.TempDir(), f.path(product.LinuxData+"/tables")); err != nil {
			t.Fatal(err)
		}
	}
	f.release.Version = "0.9.13"
	f.drop(data)
	if _, err := Verify(f.bundle); err == nil {
		t.Fatal("漏掉大易且未標示可下載")
	}
	f.put("data/zigen/manifest.json", zigentest.DownloadManifest)
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	backup := f.install()
	checkCache := func() {
		t.Helper()
		if linked {
			if f.exists(cache) {
				t.Fatal("不能透過符號連結寫入大易碼表")
			}
		} else if f.read(cache) != old {
			t.Fatal("個人碼表與舊版不符")
		}
	}
	checkCache()
	if f.exists(installed) {
		t.Fatal("更新後應只剩個人碼表")
	}
	f.rollback(backup)
	checkCache()
	if f.read(installed) != old {
		t.Fatal("回復後舊版應仍可讀取內附碼表")
	}
}
