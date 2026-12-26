//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/update"
	"golang.org/x/sys/windows/registry"
)

// 沒註冊過的 profile 不算預設啟用（新安裝要設成不啟用）；0.9.8 註冊的倉頡、速成沒有 Enable，算啟用。
func TestZigenProfileOnByDefault(t *testing.T) {
	const path = `SOFTWARE\0c-test-on-by-default`
	if onByDefault(registry.CURRENT_USER, path) {
		t.Error("沒有註冊卻算啟用")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { key.Close(); registry.DeleteKey(registry.CURRENT_USER, path) })
	if !onByDefault(registry.CURRENT_USER, path) {
		t.Error("沒有 Enable 應算啟用")
	}
	for value, want := range map[uint32]bool{0: false, 1: true} {
		if err := key.SetDWordValue("Enable", value); err != nil {
			t.Fatal(err)
		}
		if got := onByDefault(registry.CURRENT_USER, path); got != want {
			t.Errorf("Enable=%d：%v", value, got)
		}
	}
}

// 還有程式載著 0.9.8 的 DLL 才提醒重新開啟；那一版就有的倉頡、速成不用。
func TestZigenReopenNote(t *testing.T) {
	base := t.TempDir()
	if note := reopenNote(base, "array"); note != "" {
		t.Errorf("沒有舊 DLL：%q", note)
	}
	dir := filepath.Join(base, update.FixedDir, "x86")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := func(version string) {
		if err := os.WriteFile(filepath.Join(dir, "0c-zigen_tsf.dll.old-"+version), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	old("0.9.9-1234567890ab")
	if note := reopenNote(base, "array"); note != "" {
		t.Errorf("0.9.9 認得行列：%q", note)
	}
	old("0.9.8-24746aee5bdd")
	if note := reopenNote(base, "array"); note == "" {
		t.Error("沒有提醒重新開啟")
	}
	if note := reopenNote(base, "cangjie"); note != "" {
		t.Errorf("倉頡不用重新開啟：%q", note)
	}
}
