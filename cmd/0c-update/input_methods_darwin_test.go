package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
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

// 解除安裝時選單重讀過清單，裝回來要再讀一次；第一次安裝與一般更新不重啟。
func TestMenuReloadsAfterReinstall(t *testing.T) {
	fakeInputMethodApp(t, listScript)
	reloads := 0
	reloadInputMenu = func() error { reloads++; return nil }
	for _, c := range []struct {
		name, receipt string
		want          int
	}{
		{"第一次安裝", "", 0},
		{"更新", `{"active":true}`, 0},
		{"看不懂的收據", `{`, 0},
		{"解除安裝後重裝", `{"active":false}`, 1},
	} {
		os.Remove(receiptPath())
		if c.receipt != "" {
			if err := os.MkdirAll(filepath.Dir(receiptPath()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(receiptPath(), []byte(c.receipt), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		reloads = 0
		out, err := captureStdout(t, func() error {
			showRestoredMethods(macRemoved())
			return nil
		})
		if err != nil || (c.want == 0 && out != "") || (c.want == 1 && !strings.Contains(out, "選單列")) {
			t.Errorf("%s：重裝提示 %q，錯誤 %v", c.name, out, err)
		}
		if reloads != c.want {
			t.Errorf("%s：重啟選單 %d 次，應為 %d", c.name, reloads, c.want)
		}
	}
}

// 解除安裝後以 rollback 裝回來：沒有目前的 App 移入備份，用放回來的那一份啟用；排程、穩定副本照完整安裝補回，選單重讀一次。
func TestRollbackAfterUninstall(t *testing.T) {
	if product.Zigen {
		t.Skip("測試用的套件只有靈犀注音的")
	}
	t.Setenv("HOME", t.TempDir())
	calls := filepath.Join(t.TempDir(), "calls")
	var register []string
	reloads, installs, updater := 0, 0, ""
	saved := []any{reloadInputMenu, directAfterInstall, runLSRegister, bundleUpdater}
	t.Cleanup(func() {
		reloadInputMenu, directAfterInstall = saved[0].(func() error), saved[1].(func())
		runLSRegister, bundleUpdater = saved[2].(func(...string) bool), saved[3].(string)
	})
	reloadInputMenu = func() error { reloads++; return nil }
	directAfterInstall = func() { installs++; updater = bundleUpdater }
	runLSRegister = func(args ...string) bool { register = append(register, args[len(args)-1]); return true }

	for _, version := range []string{"0.9.8", "0.9.9"} {
		bundle := macLauncherBundle(t, version)
		tool := filepath.Join(update.MacApp, "Contents/MacOS/0c")
		if err := os.WriteFile(filepath.Join(bundle, tool), []byte("#!/bin/sh\necho \"$@\" >> '"+calls+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(bundle, tool), 0o755); err != nil {
			t.Fatal(err)
		}
		var release update.Release
		b, _ := os.ReadFile(filepath.Join(bundle, "release.json"))
		if err := json.Unmarshal(b, &release); err != nil {
			t.Fatal(err)
		}
		release.Files[tool], _ = update.Hash(filepath.Join(bundle, tool))
		b, _ = json.Marshal(release)
		if err := os.WriteFile(filepath.Join(bundle, "release.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := update.InstallMac(bundle, "arm64", paths()); err != nil {
			t.Fatal(err)
		}
	}
	activate := "--activate-input-source " + installedApp()
	if err := rollback("", false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), activate) || reloads != 0 || installs != 0 {
		t.Fatalf("一般的回復：呼叫 %q，重載選單 %d 次，重建排程 %d 次", b, reloads, installs)
	}
	os.Remove(calls)
	if _, err := update.UninstallMac(paths()); err != nil {
		t.Fatal(err)
	}
	out, err := captureStdout(t, func() error { return rollback("", false) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "登出再登入") || !strings.Contains(out, "選單列") || strings.Contains(out, "不必登出") {
		t.Errorf("移除後回復的提示 %q", out)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), activate) {
		t.Errorf("沒有啟用放回來的 App：%q", b)
	}
	if want := filepath.Join(installedApp(), "Contents/MacOS/0c-update"); reloads != 1 || installs != 1 || updater != want {
		t.Errorf("重載選單 %d 次，重建排程 %d 次，更新器 %q", reloads, installs, updater)
	}
	if !slices.Contains(register, installedApp()) {
		t.Errorf("沒有登記放回來的 App：%q", register)
	}
}

// 更新前就在執行的輸入法程式不認得 0.9.8 沒有的種類：加入前先換成新版，正選著靈犀字根也換；有組字時不換，請使用者重新登入。
func TestAddReplacesOldShell(t *testing.T) {
	fakeInputMethodApp(t, listScript+`[ "$1" = --add-input-method ] && echo '{"added":true,"settings_open":false}'`)
	if err := os.MkdirAll(basePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	receipt, _ := json.Marshal(update.MacReceipt{Active: true, App: filepath.Base(installedApp())})
	if err := os.WriteFile(receiptPath(), receipt, 0o600); err != nil {
		t.Fatal(err)
	}
	list, control, composing, launch, version := listMacShells, macShellControl, macComposing, launchMacShell, macVersion
	t.Cleanup(func() {
		listMacShells, macShellControl, macComposing, launchMacShell, macVersion = list, control, composing, launch, version
	})
	macVersion = func() string { return "27.2.1" }
	var running []uiProcess
	launched, busy := 0, false
	listMacShells = func(string) []uiProcess { return running }
	macComposing = func() bool { return busy }
	launchMacShell = func(string) { launched++ }
	var now time.Time
	macShellControl = func() uiControl {
		return uiControl{
			close:  func(uiProcess) error { running = nil; return nil },
			exited: func(uiProcess, time.Duration) bool { return len(running) == 0 },
			sleep:  func(d time.Duration) { now = now.Add(d) }, now: func() time.Time { return now },
		}
	}
	for _, tc := range []struct {
		kind     string
		busy     bool
		note     string
		launched int
	}{
		{kind: "array", launched: 1},
		{kind: "array", busy: true, note: "已加入，登出再登入後就能使用。"},
		{kind: "quick"},
	} {
		running, launched, busy = []uiProcess{{PID: 1, Path: "/old/0c-zigen"}}, 0, tc.busy
		if note, err := platformAddInputMethod(tc.kind); err != nil || note != tc.note || launched != tc.launched {
			t.Errorf("%s 組字中=%v：提示 %q（%v），啟動新版 %d 次", tc.kind, tc.busy, note, err, launched)
		}
	}
}

// macOS 26 以前，安裝後還沒重新登入時，先前開著的程式要重新開啟才切得到。
func TestAddAsksToReopenApps(t *testing.T) {
	fakeInputMethodApp(t, listScript+`[ "$1" = --add-input-method ] && echo '{"added":true,"settings_open":false}'`)
	version, login := macVersion, loggedInSinceInstall
	t.Cleanup(func() { macVersion, loggedInSinceInstall = version, login })
	const reopen = "按 Control＋空白切換。先前就開著的程式切不到的話，重新開啟就好。"
	for _, c := range []struct {
		version string
		login   bool
		note    string
	}{
		{"15.8.2", false, reopen},
		{"26.6.2", false, reopen},
		{"15.8.2", true, ""},
		{"27.2.1", false, ""},
		{"", false, ""},
	} {
		macVersion, loggedInSinceInstall = func() string { return c.version }, func() bool { return c.login }
		if note, err := platformAddInputMethod("array"); err != nil || note != c.note {
			t.Errorf("macOS %s、重新登入過=%v：%q（%v）", c.version, c.login, note, err)
		}
	}
}

// 加入時清掉每個程式的輸入來源快取，更新只清「系統設定 → 鍵盤」的；別的檔案不動。
func TestInputSourceCaches(t *testing.T) {
	fakeInputMethodApp(t, listScript+`[ "$1" = --add-input-method ] && echo '{"added":true,"settings_open":false}'`)
	cache := t.TempDir()
	saved := userCacheDir
	userCacheDir = func() string { return cache }
	t.Cleanup(func() { userCacheDir = saved })
	const settings, app = "com.apple.Keyboard-Settings.extension", "com.apple.TextEdit"
	names := []string{"com.apple.IntlDataCache.le", "com.apple.IntlDataCache.le.kbdx", "com.apple.other"}
	for _, c := range []struct {
		step string
		run  func()
		gone []string
	}{
		{"加入", func() { _, _ = platformAddInputMethod("array") }, []string{settings, app}},
		{"安裝", func() { registerInstalledApp(filepath.Join(cache, "none.app")) }, []string{settings}}, // 沒有這個 App，不會登記到這台機器
	} {
		for _, dir := range []string{settings, app} {
			if err := os.MkdirAll(filepath.Join(cache, dir), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, name := range names {
				if err := os.WriteFile(filepath.Join(cache, dir, name), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		c.run()
		for _, dir := range []string{settings, app} {
			for _, name := range names {
				_, err := os.Stat(filepath.Join(cache, dir, name))
				if want := slices.Contains(c.gone, dir) && name != "com.apple.other"; os.IsNotExist(err) != want {
					t.Errorf("%s後 %s/%s：不見了 %v，應該是 %v", c.step, dir, name, os.IsNotExist(err), want)
				}
			}
		}
	}
}

// 更新時清掉還沒有這套輸入法的那幾份（#422）：在安裝或更新前開過的沙箱程式查不到新的輸入法，系統的切換提示框會讓它閃退。
func TestUpdateDropsStaleInputSourceCaches(t *testing.T) {
	cache := t.TempDir()
	saved := userCacheDir
	userCacheDir = func() string { return cache }
	t.Cleanup(func() { userCacheDir = saved })
	var all []string
	for _, m := range product.InputMethods {
		all = append(all, m.MacMode())
	}
	files := []string{"com.apple.IntlDataCache.le", "com.apple.IntlDataCache.le.kbdx"}
	lists := map[string]string{
		"com.microsoft.Word":  "\x00com.apple.keylayout.ABC\x00",                                            // 安裝前產生
		"com.apple.Notes":     "\x00" + product.MacBundle + "\x00" + strings.Join(all[1:], "\x00") + "\x00", // 少一種
		"com.apple.TextEdit":  "\x00" + strings.Join(all, "\x00") + "\x00",
		"com.apple.NoMethods": "",
	}
	write := func() {
		for app, list := range lists {
			if err := os.MkdirAll(filepath.Join(cache, app), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, name := range append(files, "com.apple.other") {
				if err := os.WriteFile(filepath.Join(cache, app, name), []byte(list), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, c := range []struct {
		step  string
		first bool
		kept  []string
	}{
		{"更新", false, []string{"com.apple.TextEdit"}},
		{"第一次安裝", true, nil},
	} {
		write()
		renewInputSourceCaches(c.first)
		for app := range lists {
			for _, name := range files {
				_, err := os.Stat(filepath.Join(cache, app, name))
				if kept := slices.Contains(c.kept, app); (err == nil) != kept {
					t.Errorf("%s後 %s/%s：留著 %v，應該是 %v", c.step, app, name, err == nil, kept)
				}
			}
			if _, err := os.Stat(filepath.Join(cache, app, "com.apple.other")); err != nil {
				t.Errorf("%s後刪了別的檔案：%v", c.step, err)
			}
		}
	}
	userCacheDir = func() string { return "" } // 查不到目錄時不動目前資料夾裡的東西
	write()
	t.Chdir(cache)
	renewInputSourceCaches(false)
	if _, err := os.Stat("com.microsoft.Word/com.apple.IntlDataCache.le.kbdx"); err != nil {
		t.Error(err)
	}
}

func TestPlatformAddInputMethodError(t *testing.T) {
	fakeInputMethodApp(t, listScript+`[ "$1" = --add-input-method ] && { echo 讀不到系統的輸入方式清單 >&2; exit 2; }`)
	if _, err := platformAddInputMethod("quick"); err == nil || err.Error() != "讀不到系統的輸入方式清單" {
		t.Fatal(err)
	}
}

func TestPlatformRemoveInputMethod(t *testing.T) {
	calls := fakeInputMethodApp(t, "# --add-input-method\n"+`[ "$1" = --remove-input-method ] && { echo "$3" >> "$CALLS"; exit 0; }`)
	if note, err := platformRemoveInputMethod("quick"); err != nil || note != "" {
		t.Fatal(note, err)
	}
	if b, _ := os.ReadFile(calls); string(b) != "quick\n" {
		t.Fatalf("送出的要求：%q", b)
	}
	fakeInputMethodApp(t, "# --add-input-method\n"+`[ "$1" = --remove-input-method ] && { echo 請按「−」; exit 0; }`)
	if note, err := platformRemoveInputMethod("quick"); err != nil || note != "請按「−」" {
		t.Fatal(note, err)
	}
	fakeInputMethodApp(t, "# --add-input-method\n"+`[ "$1" = --remove-input-method ] && { echo 系統沒有移除 >&2; exit 2; }`)
	if _, err := platformRemoveInputMethod("quick"); err == nil || err.Error() != "系統沒有移除" {
		t.Fatal(err)
	}
	// 0.9.8 不認得移除的參數，會當成輸入法程式啟動，不能執行。
	calls = fakeInputMethodApp(t, "# --add-input-method\n"+`touch "$CALLS"; sleep 60`)
	if _, err := platformRemoveInputMethod("quick"); err == nil || !strings.Contains(err.Error(), "請先更新") {
		t.Fatal(err)
	}
	if _, err := os.Stat(calls); err == nil {
		t.Fatal("執行了不支援的 0c")
	}
}

func TestAddMethodNote(t *testing.T) {
	for out, want := range map[string]string{
		`{"added":true,"settings_open":true}`:   "",
		`{"added":false,"settings_open":true}`:  "請先關閉「系統設定」，再加入一次。",
		`{"added":false,"settings_open":false}`: "請在系統的詢問中按「允許」。沒看到詢問的話，先關閉「系統設定」再加入一次。",
	} {
		if got, err := addMethodNote([]byte(out)); err != nil || got != want {
			t.Errorf("%s：%q %v", out, got, err)
		}
	}
	if _, err := addMethodNote([]byte("x")); err == nil {
		t.Error("看不懂的輸出要回報錯誤")
	}
}
