//go:build linux && zigen

package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 沒在執行的 Fcitx5 改 profile：只加指定的一種，加在目前的群組，已有就不動。
func TestZigenAddProfileItemUsesTheCurrentGroup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "fcitx5/profile")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("[Groups/0]\n# Group Name\nName=日文\n\n[Groups/0/Items/0]\nName=mozc\n\n[Groups/1]\nName=中文\n\n"+
		"[Groups/1/Items/0]\n# Name\nName=keyboard-us\n\n[Groups/1/Items/1]\nName=0c-cangjie\n\n[GroupOrder]\n0=中文\n1=日文\n"), 0o644)
	for range 2 {
		if err := addProfileItem("0c-quick", func(name string) bool { return name == "0c-quick" }); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	if strings.Count(string(b), "Name=0c-quick") != 1 || !strings.Contains(string(b), "[Groups/1/Items/2]\nName=0c-quick\n") {
		t.Fatalf("%s", b)
	}
	_, _, names := profileGroup(string(b))
	want := map[string]bool{"cangjie": true, "quick": true, "array": false, "dayi": false, "lingmi": false, "table": false}
	if got := kindsIn(fcitxIDs, names); !maps.Equal(got, want) {
		t.Fatalf("%v：%v", names, got)
	}
}

// noFramework 讓 platform* 找不到這台電腦的輸入法框架；installed 是 PATH 裡有的程式。
func noFramework(t *testing.T, installed ...string) (home string) {
	t.Helper()
	home = t.TempDir()
	bin, proc := t.TempDir(), procRoot
	procRoot = t.TempDir()
	t.Cleanup(func() { procRoot = proc })
	for _, name := range installed {
		os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	for _, name := range []string{"XDG_CONFIG_HOME", "GTK_IM_MODULE", "IBUS_ADDRESS"} {
		t.Setenv(name, "")
	}
	return home
}

// 沒在執行的 Fcitx5：只移出目前群組的這一種，後面的往前遞補；其他輸入法、別的群組、註解與預設輸入法都不動。
func TestZigenRemoveFromProfile(t *testing.T) {
	const other = "[Groups/0]\n# Group Name\nName=日文\nDefault Layout=jp\nDefaultIM=0c-lingmi\n\n[Groups/0/Items/0]\nName=0c-lingmi\nLayout=\n\n"
	const order = "[GroupOrder]\n0=中文\n1=日文\n\n"
	profile := func(defaultIM string, names ...string) string {
		text := other + "[Groups/1]\n# Group Name\nName=中文\n# Layout\nDefault Layout=de-nodeadkeys\n# Default Input Method\nDefaultIM=" + defaultIM + "\n\n"
		for i, name := range names {
			text += fmt.Sprintf("[Groups/1/Items/%d]\n# Name\nName=%s\n# Layout\nLayout=%s\n\n", i, name, map[bool]string{true: "us"}[name == "0c-table"])
		}
		return text + order
	}
	for _, c := range []struct{ name, before, after string }{
		{"中間", profile("0c-quick", "keyboard-us", "zuin", "0c-lingmi", "0c-quick", "0c-table"), profile("0c-quick", "keyboard-us", "zuin", "0c-quick", "0c-table")},
		{"最後", profile("zuin", "keyboard-us", "zuin", "0c-lingmi"), profile("zuin", "keyboard-us", "zuin")},
		{"預設輸入法", profile("0c-lingmi", "keyboard-us", "0c-quick", "0c-lingmi", "zuin"), profile("0c-quick", "keyboard-us", "0c-quick", "zuin")},
		{"只剩鍵盤", profile("0c-lingmi", "keyboard-us", "0c-lingmi"), profile("keyboard-us", "keyboard-us")},
		{"只有它", profile("0c-lingmi", "0c-lingmi"), profile("keyboard-de-nodeadkeys", "keyboard-de-nodeadkeys")},
		{"不在清單", profile("0c-quick", "keyboard-us", "0c-quick"), profile("0c-quick", "keyboard-us", "0c-quick")},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(noFramework(t, "fcitx5"), ".config/fcitx5/profile")
			os.MkdirAll(filepath.Dir(path), 0o755)
			os.WriteFile(path, []byte(c.before), 0o644)
			for range 2 { // 第二次已經不在清單，不報錯
				if _, err := platformRemoveInputMethod("lingmi"); err != nil {
					t.Fatal(err)
				}
				if b, _ := os.ReadFile(path); string(b) != c.after {
					t.Fatalf("有\n%s\n要\n%s", b, c.after)
				}
			}
			if b, err := os.ReadFile(path + ".0c-backup"); (err == nil) != (c.before != c.after) || err == nil && string(b) != c.before {
				t.Fatalf("備份：%v\n%s", err, b)
			}
		})
	}
	home := noFramework(t, "fcitx5")
	if _, err := platformRemoveInputMethod("lingmi"); err != nil {
		t.Fatal("還沒有 profile：", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config")); err == nil {
		t.Fatal("移除時不該建立 profile")
	}
}

// IBus 的清單由 0c-ibus 改；失敗時把它的原因帶出來。
func TestZigenRemoveFromIBus(t *testing.T) {
	home := noFramework(t, "ibus-daemon")
	path := filepath.Join(home, ibusShellPath)
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("#!/bin/sh\necho \"$*\" >> \"$HOME/calls\"\n[ \"$2\" = 0c-table ] && { echo 讀不到清單 >&2; exit 1; }\nexit 0\n"), 0o755)
	if _, err := platformRemoveInputMethod("lingmi"); err != nil {
		t.Fatal(err)
	}
	if _, err := platformRemoveInputMethod("table"); err == nil || !strings.Contains(err.Error(), "讀不到清單") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "calls")); string(b) != "remove-source 0c-lingmi\nremove-source 0c-table\n" {
		t.Fatalf("%q", b)
	}
}

// 剛更新、執行中的 IBus 還不認得新的 engine：清單照加，元件檔先跟上（不然重新登入也不會出現），並請使用者重新登入。
func TestZigenAddIBusSourceBeforeRelogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("IBUS_ADDRESS", "")
	for path, text := range map[string]string{
		ibusComponent: "舊",
		ibusShellPath: "#!/bin/sh\n[ \"$1\" = --component ] && printf 新 || echo \"$*\" >> \"$HOME/calls\"\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(home, path)), 0o755)
		os.WriteFile(filepath.Join(home, path), []byte(text), 0o755)
	}
	note, err := addIBusSource("0c-cangjie")
	if err != nil || note != noteRelogin {
		t.Fatalf("%q、%v", note, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ibusComponent)); string(b) != "新" {
		t.Fatalf("元件檔 = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "calls")); string(b) != "add-source 0c-cangjie\n" {
		t.Fatalf("%q", b)
	}
}

func TestZigenEngineToRestoreKeepsTheOneInUse(t *testing.T) {
	for _, c := range []struct{ saved, current, want string }{
		{"0c-cangjie", "", "0c-cangjie"}, // 外殼退出後 ibus-daemon 查不到選用的 engine
		{"0c-quick", "0c-quick", "0c-quick"},
		{"", "", "0c-cangjie"}, // 沒有記下來：叫起第一個
		{"", "0c-cangjie", "0c-cangjie"},
		{"0c-cangjie", "0c-quick", "0c-quick"}, // 更新期間改選另一種
		{"0c-cangjie", "0c", ""},               // 更新期間改用靈犀注音
	} {
		if got := engineToRestore(c.saved, c.current); got != c.want {
			t.Errorf("engineToRestore(%q, %q) = %q，預期 %q", c.saved, c.current, got, c.want)
		}
	}
}
