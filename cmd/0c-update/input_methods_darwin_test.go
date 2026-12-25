package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/update"
)

// fakeInputMethodApp 在測試的 HOME 裝一個假的 0c：認得兩個參數，加入時把收到的參數寫進 calls。
func fakeInputMethodApp(t *testing.T, script string) (calls string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	calls = filepath.Join(t.TempDir(), "calls")
	tool := update.MacShell(installedApp())
	if err := os.MkdirAll(filepath.Dir(tool), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nCALLS='"+calls+"'\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := reloadInputMenu
	reloadInputMenu = func() error { return nil }
	t.Cleanup(func() { reloadInputMenu = saved })
	return calls
}

const listScript = `[ "$1" = --input-methods ] && { echo '{"cangjie":false,"quick":false,"zhuyin":true}'; exit 0; }
`

func TestPlatformInputMethods(t *testing.T) {
	fakeInputMethodApp(t, listScript+"# --add-input-method\n")
	added, err := platformInputMethods()
	if err != nil || !added["zhuyin"] || added["cangjie"] || added["quick"] {
		t.Fatalf("%v %v", added, err)
	}
}

func TestInputMethodsNeedAppSupport(t *testing.T) {
	// 0.9.7 以前的 0c 會把不認得的參數當成輸入法程式啟動，不能執行。
	calls := fakeInputMethodApp(t, `touch "$CALLS"; sleep 60`)
	if _, err := platformInputMethods(); err == nil || !strings.Contains(err.Error(), "請先更新") {
		t.Fatal(err)
	}
	if _, err := os.Stat(calls); err == nil {
		t.Fatal("執行了不支援的 0c")
	}
	t.Setenv("HOME", t.TempDir())
	if _, err := platformInputMethods(); err == nil {
		t.Fatal("沒有安裝 App 時應回報錯誤")
	}
}

func TestPlatformAddInputMethod(t *testing.T) {
	calls := fakeInputMethodApp(t, listScript+`[ "$1" = --add-input-method ] && { echo "$3" >> "$CALLS"; echo '{"added":true,"settings_open":false}'; }`)
	if note, err := platformAddInputMethod("cangjie"); err != nil || note != "" {
		t.Fatal(note, err)
	}
	// 已加入的不再送要求，也不重啟選單。
	reloadInputMenu = func() error { t.Error("已加入時重啟了選單"); return nil }
	if note, err := platformAddInputMethod("zhuyin"); err != nil || note != "" {
		t.Fatal(note, err)
	}
	if b, _ := os.ReadFile(calls); string(b) != "cangjie\n" {
		t.Fatalf("送出的要求：%q", b)
	}
}

func TestPlatformAddInputMethodError(t *testing.T) {
	fakeInputMethodApp(t, listScript+`[ "$1" = --add-input-method ] && { echo 讀不到系統的輸入方式清單 >&2; exit 2; }`)
	if _, err := platformAddInputMethod("quick"); err == nil || err.Error() != "讀不到系統的輸入方式清單" {
		t.Fatal(err)
	}
}

func TestAddMethodNote(t *testing.T) {
	for out, want := range map[string]string{
		`{"added":true,"settings_open":true}`:   "",
		`{"added":false,"settings_open":true}`:  "請先關閉「系統設定」，再加入一次。",
		`{"added":false,"settings_open":false}`: "請在系統的詢問中按「允許」。",
	} {
		if got, err := addMethodNote([]byte(out)); err != nil || got != want {
			t.Errorf("%s：%q %v", out, got, err)
		}
	}
	if _, err := addMethodNote([]byte("x")); err == nil {
		t.Error("看不懂的輸出要回報錯誤")
	}
}
