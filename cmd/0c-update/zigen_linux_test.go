//go:build linux && zigen

package main

import (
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
	if got := kindsIn(fcitxIDs, names); !got["cangjie"] || !got["quick"] || len(got) != 2 {
		t.Fatalf("%v：%v", names, got)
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
