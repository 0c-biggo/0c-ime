//go:build linux

package linuxinstall

// 移植自 0.2.18 以前 scripts/test_release.py 的安裝工具測試：選用的設定程式、IBus 外殼與登錄撤銷、穩定副本更新器、
// WebKit 提示、從 zuin 版本升級、個人詞庫還原、神經模型目錄、回復的各種拒絕與失敗、互斥鎖。

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// pdDigest 是 installer.digest，失敗時中止測試。
func pdDigest(t *testing.T, path string) string {
	t.Helper()
	d, err := digest(path)
	must(t, err)
	return d
}

// pdTreeDigest 是 installer.tree_digest，失敗時中止測試。
func pdTreeDigest(t *testing.T, path string) string {
	t.Helper()
	d, err := treeDigest(path)
	must(t, err)
	return d
}

// pdReceipt 讀家目錄裡的安裝收據。
func pdReceipt(f *fixture) map[string]any {
	f.t.Helper()
	var r map[string]any
	must(f.t, json.Unmarshal([]byte(f.read(receiptPath)), &r))
	return r
}

// pdReceiptFiles 是收據的 files。
func pdReceiptFiles(f *fixture) map[string]any {
	f.t.Helper()
	files, _ := pdReceipt(f)["files"].(map[string]any)
	return files
}

// pdAddSettingsProgram 是 Python 測試的 add_settings_program。
func pdAddSettingsProgram(f *fixture, content ...string) {
	c := "settings program"
	if len(content) > 0 {
		c = content[0]
	}
	f.put("bin/0c-settings", c)
}

// pdAddIBusShell 是 Python 測試的 add_ibus_shell。
func pdAddIBusShell(f *fixture) { f.put("bin/0c-ibus", "ibus shell") }

// pdRegisterIBus 是 Python 測試的 register_ibus：寫元件檔、環境檔與登錄快取，回傳元件檔路徑。
func pdRegisterIBus(f *fixture, name ...string) string {
	f.t.Helper()
	n := ibusComponentName
	if len(name) > 0 {
		n = name[0]
	}
	f.write(ibusComponent, "<component>"+n+"</component>")
	for _, relative := range append(append([]string{}, ibusEnv...), ibusCache) {
		f.write(relative, "x")
	}
	return f.path(ibusComponent)
}

// pdWriteNeural 是 Python 測試的 write_neural：放三個神經模型檔並重算 release.json 的所有檔案。
func pdWriteNeural(f *fixture, label string) {
	f.t.Helper()
	for _, name := range []string{"0c-neural", "select/manifest.json", "select/model.qsel"} {
		path := filepath.Join(f.bundle, "neural", name)
		must(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(f.t, os.WriteFile(path, []byte(label+" "+name), 0o644))
	}
	f.rehash()
}

// pdRecorder 換掉 run：記錄每個命令（逐項參數），回應由 reply 決定。
func pdRecorder(t *testing.T, reply func(args []string) result) *[][]string {
	var calls [][]string
	saved := run
	t.Cleanup(func() { run = saved })
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		all := append([]string{name}, args...)
		calls = append(calls, all)
		return reply(all), nil
	}
	return &calls
}

// pdExec 真的執行外部程式（Python 的 subprocess.run，標準輸入是 /dev/null、標準錯誤丟棄）。
func pdExec(timeout time.Duration, name string, args ...string) (result, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return result{Stdout: string(out), Code: exit.ExitCode()}, nil
	}
	if err != nil {
		return result{Code: -1}, err
	}
	return result{Stdout: string(out)}, nil
}

func pdHasCall(calls [][]string, want ...string) bool {
	for _, c := range calls {
		if reflect.DeepEqual(c, want) {
			return true
		}
	}
	return false
}

func pdContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// pdDropKeys 從 JSON 物件拿掉 keys，其他項目保持原本的順序（Python 的 dict.pop 後 json.dumps）。
func pdDropKeys(t *testing.T, raw []byte, keys map[string]bool) []byte {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	must(t, err)
	if tok != json.Delim('{') {
		t.Fatalf("transaction.json 不是物件")
	}
	var parts []string
	for dec.More() {
		k, err := dec.Token()
		must(t, err)
		var v json.RawMessage
		must(t, dec.Decode(&v))
		if keys[k.(string)] {
			continue
		}
		kb, err := json.Marshal(k.(string))
		must(t, err)
		parts = append(parts, string(kb)+": "+string(v))
	}
	return []byte("{" + strings.Join(parts, ", ") + "}")
}

// 對應 test_release.py 的 test_optional_settings_program_installs_updates_and_uninstalls
func TestOptionalSettingsProgramInstallsUpdatesAndUninstalls(t *testing.T) {
	f := newFixture(t)
	program := ".local/bin/0c-settings"
	f.install()
	if f.exists(program) {
		t.Fatal("套件沒帶設定程式就不裝")
	}
	pdAddSettingsProgram(f)
	f.install()
	if got := f.read(program); got != "settings program" {
		t.Fatalf("設定程式 = %q", got)
	}
	if got := pdReceiptFiles(f)[".local/bin/0c-settings"]; got != pdDigest(t, f.path(program)) {
		t.Fatalf("收據要記錄雜湊，啟動前才能核對：%v", got)
	}
	pdAddSettingsProgram(f, "newer settings program")
	f.install()
	if got := f.read(program); got != "newer settings program" {
		t.Fatalf("設定程式 = %q", got)
	}
	entry := f.path(desktopEntry)
	must(t, os.Mkdir(filepath.Dir(entry), 0o755)) // Python：entry.parent.mkdir(parents=True)，已存在就失敗
	must(t, os.WriteFile(entry, []byte("[Desktop Entry]\n"+desktopMarker+"\n"), 0o644))
	icon := f.path(desktopIcon)
	must(t, os.MkdirAll(filepath.Dir(icon), 0o755))
	must(t, os.WriteFile(icon, []byte("png"), 0o644))
	f.uninstall()
	if f.exists(program) {
		t.Fatal("設定程式沒有移除")
	}
	if exists(entry) {
		t.Fatal("解除安裝要一併移除 0c-update 建立的選單項目")
	}
	if exists(icon) {
		t.Fatal("以及它一起寫入的圖示")
	}
}

// 對應 test_release.py 的 test_ibus_shell_is_optional_and_uninstall_removes_its_registration
func TestIbusShellIsOptionalAndUninstallRemovesItsRegistration(t *testing.T) {
	f := newFixture(t)
	program := optionalDst("bin/0c-ibus")
	pdAddIBusShell(f)
	f.install()
	if got := f.read(program); got != "ibus shell" {
		t.Fatalf("IBus 外殼 = %q", got)
	}
	if _, ok := pdReceiptFiles(f)[".local/bin/0c-ibus"]; !ok {
		t.Fatal("收據沒有 .local/bin/0c-ibus")
	}
	component := pdRegisterIBus(f)
	f.uninstall()
	if f.exists(program) {
		t.Fatal("IBus 外殼沒有移除")
	}
	for _, relative := range append(append([]string{ibusComponent}, ibusEnv...), ibusCache) {
		if f.exists(relative) {
			t.Errorf("解除安裝要撤銷 IBus 登錄：%s", relative)
		}
	}
	// 不是靈犀注音的元件檔不動。
	foreign := pdRegisterIBus(f, "<name>org.example.Other</name>")
	f.uninstall()
	if !exists(foreign) {
		t.Fatal("不是靈犀注音的元件檔被刪了")
	}
	if exists(component) && strings.Contains(readFile(t, component), ibusComponentName) {
		t.Fatal("靈犀注音的元件檔還在")
	}
}

// 對應 test_release.py 的 test_rollback_to_a_package_without_the_ibus_shell_drops_the_registration
func TestRollbackToAPackageWithoutTheIbusShellDropsTheRegistration(t *testing.T) {
	f := newFixture(t)
	f.install()
	pdAddIBusShell(f)
	withIBus := f.install()
	pdRegisterIBus(f)
	second := f.install()
	f.rollback(second)
	if !f.exists(ibusComponent) {
		t.Fatal("外殼還在就保留登錄")
	}
	f.rollback(withIBus)
	if f.exists(optionalDst("bin/0c-ibus")) {
		t.Fatal("IBus 外殼沒有移除")
	}
	if f.exists(ibusComponent) {
		t.Fatal("外殼不在了，IBus 不能再列出啟動不了的輸入法")
	}
	if f.exists(ibusEnv[0]) {
		t.Fatalf("%s 還在", ibusEnv[0])
	}
}

// 對應 test_release.py 的 test_runtime_check_accepts_ibus_without_fcitx
func TestRuntimeCheckAcceptsIbusWithoutFcitx(t *testing.T) {
	f := newFixture(t)
	f.release.Machine = machine()
	pdAddIBusShell(f)
	ran := pdRecorder(t, func([]string) result { return result{} })
	ibusOnly := func(name string) (string, error) {
		if name == "ibus-daemon" {
			return "/usr/bin/ibus-daemon", nil
		}
		return "", errNoProgram
	}
	must(t, os.Mkdir(filepath.Join(f.bundle, "neural"), 0o755))
	lookPath = ibusOnly
	if err := RuntimeCheck(f.bundle, f.release); err != nil {
		t.Fatalf("RuntimeCheck：%v", err)
	}
	if !pdHasCall(*ran, filepath.Join(f.bundle, "bin/0c-ibus"), "-version") {
		t.Fatalf("沒有檢查 IBus 外殼：%v", *ran)
	}
	// 內附模型時，安裝前先確認原生推論 worker 在這台電腦啟動得了、讀得了模型
	if !pdHasCall(*ran, filepath.Join(f.bundle, "neural/0c-neural"), "--model", filepath.Join(f.bundle, "neural/select/model.qsel"), "--threads", "1") {
		t.Fatalf("沒有檢查神經推論 worker：%v", *ran)
	}
	for _, args := range *ran {
		if args[0] == "ldd" {
			t.Fatal("沒有 Fcitx5 時不檢查它的外殼函式庫")
		}
	}
	lookPath = func(string) (string, error) { return "", errNoProgram }
	assertErr(t, RuntimeCheck(f.bundle, f.release), "IBus")
	must(t, os.Remove(filepath.Join(f.bundle, "bin/0c-ibus")))
	lookPath = ibusOnly
	assertErr(t, RuntimeCheck(f.bundle, f.release), "Fcitx5")
}

// 對應 test_release.py 的 test_runtime_check_rejects_shell_needing_newer_fcitx
func TestRuntimeCheckRejectsShellNeedingNewerFcitx(t *testing.T) {
	// Ubuntu 24.04 的 Fcitx5 5.1.7：函式庫都找得到，只有 ldd -r 才看得出缺 5.1.9 的符號。
	f := newFixture(t)
	f.release.Machine = machine()
	ran := pdRecorder(t, func(args []string) result {
		if args[0] == "ldd" {
			return result{Stdout: "\tlibFcitx5Core.so.7 => /usr/lib/x86_64-linux-gnu/libFcitx5Core.so.7\n" +
				"undefined symbol: _ZN5fcitx8Instance15eventDispatcherEv\t(lib/lib0c.so)\n"}
		}
		return result{}
	})
	lookPath = func(name string) (string, error) {
		if name == "fcitx5" {
			return "/usr/bin/fcitx5", nil
		}
		return "", errNoProgram
	}
	assertErr(t, RuntimeCheck(f.bundle, f.release), "Fcitx5 版本不相容(.|\n)*eventDispatcher")
	if !pdHasCall(*ran, "ldd", "-r", filepath.Join(f.bundle, "lib/lib0c.so")) {
		t.Fatalf("沒有執行 ldd -r：%v", *ran)
	}
}

// GitHub #117：Ubuntu 22.04 的 glibc、libstdc++ 太舊時說明需要的版本；缺整個函式庫時照舊列出。
func TestRuntimeCheckExplainsOldSystem(t *testing.T) {
	for _, tc := range []struct{ ldd, want string }{
		{"lib/lib0c.so: /lib/x86_64-linux-gnu/libstdc++.so.6: version `GLIBCXX_3.4.31' not found (required by lib/lib0c.so)\n" +
			"lib/lib0c.so: /lib/x86_64-linux-gnu/libstdc++.so.6: version `GLIBCXX_3.4.32' not found (required by lib/lib0c.so)\n" +
			"lib/lib0c.so: /lib/x86_64-linux-gnu/libc.so.6: version `GLIBC_2.38' not found (required by lib/lib0c.so)\n" +
			"lib/lib0c.so: /lib/x86_64-linux-gnu/libc.so.6: version `GLIBC_2.4' not found (required by lib/lib0c.so)\n",
			`版本太舊.*需要 glibc 2\.38、libstdc\+\+ 的 GLIBCXX_3\.4\.32`},
		{"\tlibFcitx5Core.so.7 => not found\n", "外殼缺少執行期函式庫"},
	} {
		f := newFixture(t)
		f.release.Machine = machine()
		pdRecorder(t, func(args []string) result {
			if args[0] == "ldd" {
				return result{Stdout: tc.ldd}
			}
			return result{}
		})
		lookPath = func(name string) (string, error) {
			if name == "fcitx5" {
				return "/usr/bin/fcitx5", nil
			}
			return "", errNoProgram
		}
		assertErr(t, RuntimeCheck(f.bundle, f.release), tc.want)
	}
}

// pdGsettingsReply 是 ibus_unregister 測試的假 run：gsettings get 回傳 sources，其他命令沒有輸出。
func pdGsettingsReply(sources string) func([]string) result {
	return func(args []string) result {
		if len(args) >= 2 && args[0] == "gsettings" && args[1] == "get" {
			return result{Stdout: sources}
		}
		return result{}
	}
}

// 對應 test_release.py 的 test_ibus_unregister_only_clears_the_toolkit_settings_it_made
func TestIbusUnregisterOnlyClearsTheToolkitSettingsItMade(t *testing.T) {
	f := newFixture(t)
	gtk, qt := ibusToolkitEnv[0].src, ibusToolkitEnv[1].src
	user := f.path(".config/environment.d/50-im.conf")
	cases := []struct {
		label   string
		files   map[string]string
		mine    string
		cleared map[string]bool
	}{
		{"我們的設定", map[string]string{gtk: "GTK_IM_MODULE=ibus\n", qt: "# x\nQT_IM_MODULES=ibus;wayland\n"}, "", map[string]bool{"GTK_IM_MODULE": true, "QT_IM_MODULES": true}},
		{"只有停用記號", map[string]string{gtk: "# 已停用\n", qt: "# 已停用\n"}, "", map[string]bool{}},
		{"沒有檔案", map[string]string{}, "", map[string]bool{}},
		{"使用者也指定了 Qt", map[string]string{gtk: "GTK_IM_MODULE=ibus\n", qt: "QT_IM_MODULES=ibus;wayland\n"}, "export QT_IM_MODULES=fcitx\n", map[string]bool{"GTK_IM_MODULE": true}},
	}
	homeDir = func() (string, error) { return f.home, nil }
	etcDir = filepath.Join(f.home, "etc")
	for _, c := range cases {
		component := pdRegisterIBus(f)
		for _, p := range ibusToolkitEnv {
			must(t, os.Remove(f.path(p.src)))
		}
		for relative, text := range c.files {
			must(t, os.WriteFile(f.path(relative), []byte(text), 0o644))
		}
		if err := os.Remove(user); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if c.mine != "" {
			must(t, os.WriteFile(user, []byte(c.mine), 0o644))
		}
		calls := pdRecorder(t, pdGsettingsReply("[('xkb', 'us'), ('ibus', '0c')]\n"))
		ok, err := ibusUnregister(f.home)
		if err != nil || !ok {
			t.Fatalf("%s：ibusUnregister = %v, %v", c.label, ok, err)
		}
		if exists(component) {
			t.Errorf("%s：元件檔還在", c.label)
		}
		if !pdHasCall(*calls, "gsettings", "set", "org.gnome.desktop.input-sources", "sources", "[('xkb', 'us')]") {
			t.Errorf("%s：沒有從輸入來源移除：%v", c.label, *calls)
		}
		unset := map[string]bool{}
		for _, args := range *calls {
			if len(args) >= 4 && args[0] == "systemctl" && args[1] == "--user" && args[2] == "unset-environment" && args[3] != "IBUS_COMPONENT_PATH" {
				unset[args[3]] = true
			}
		}
		if !reflect.DeepEqual(unset, c.cleared) {
			t.Errorf("%s：清掉的變數 = %v，應為 %v", c.label, unset, c.cleared)
		}
		for _, relative := range ibusEnv {
			if f.exists(relative) {
				t.Errorf("%s：%s 還在", c.label, relative)
			}
		}
		if exists(user) != (c.mine != "") {
			t.Errorf("%s：使用者自己的設定檔不動", c.label)
		}
	}
}

// 對應 test_release.py 的 test_ibus_unregister_cleans_cinnamon_and_xsessionrc
func TestIbusUnregisterCleansCinnamonAndXsessionrc(t *testing.T) {
	// #237：Cinnamon 等 X11 桌面的登錄另有 Cinnamon 輸入來源與 ~/.xsessionrc 的一段。
	f := newFixture(t)
	rc := f.path(ibusSessionRC)
	block := ibusSessionBegin + "說明\ncase x in *) ;; esac\n" + ibusSessionEnd + "\n"
	type rcCase struct {
		label, before string
		after         *string
	}
	str := func(s string) *string { return &s }
	cases := []rcCase{
		{"只有我們那一段", block, nil},
		{"使用者自己的內容", "export A=1\n" + block + "export B=2\n", str("export A=1\nexport B=2\n")},
		{"沒有結尾標記", "export A=1\n" + ibusSessionBegin + "\n", str("export A=1\n" + ibusSessionBegin + "\n")},
	}
	homeDir = func() (string, error) { return f.home, nil }
	etcDir = filepath.Join(f.home, "etc")
	for _, c := range cases {
		pdRegisterIBus(f)
		must(t, os.WriteFile(rc, []byte(c.before), 0o644))
		calls := pdRecorder(t, pdGsettingsReply("[('xkb', 'tw'), ('ibus', '0c')]\n"))
		ok, err := ibusUnregister(f.home)
		if err != nil || !ok {
			t.Fatalf("%s：ibusUnregister = %v, %v", c.label, ok, err)
		}
		for _, schema := range ibusSourceSchemas {
			if !pdHasCall(*calls, "gsettings", "set", schema, "sources", "[('xkb', 'tw')]") {
				t.Errorf("%s：%s 沒有移除靈犀注音：%v", c.label, schema, *calls)
			}
		}
		if c.after == nil {
			if exists(rc) {
				t.Errorf("%s：.xsessionrc 應刪除", c.label)
			}
		} else if got := readFile(t, rc); got != *c.after {
			t.Errorf("%s：.xsessionrc = %q，應為 %q", c.label, got, *c.after)
		}
		if err := os.Remove(rc); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// 對應 test_release.py 的 test_ibus_source_is_removed_without_touching_other_sources
func TestIbusSourceIsRemovedWithoutTouchingOtherSources(t *testing.T) {
	for _, c := range [][2]string{
		{"[('xkb', 'us'), ('ibus', '0c')]", "[('xkb', 'us')]"},
		{"[('ibus', '0c'), ('xkb', 'tw')]", "[('xkb', 'tw')]"},
		{"[('ibus', '0c')]", "[]"},
		{"[('xkb', 'us'), ('ibus', '0c-quick'), ('ibus', '0c')]", "[('xkb', 'us'), ('ibus', '0c-quick')]"}, // 靈犀字根是另一套
		{"[('xkb', 'us'), ('ibus', 'chewing')]", "[('xkb', 'us'), ('ibus', 'chewing')]"},
	} {
		if got := withoutIBusSource(c[0]); got != c[1] {
			t.Errorf("withoutIBusSource(%q) = %q，應為 %q", c[0], got, c[1])
		}
	}
}

// 對應 test_release.py 的 test_stable_updater_copy_follows_the_installed_updater
func TestStableUpdaterCopyFollowsTheInstalledUpdater(t *testing.T) {
	// 自動更新由舊更新器代為安裝，它只會把自己複製成排程用的穩定副本；穩定副本停在舊版，
	// 選單的新子命令（open-settings）就沒有反應。安裝工具要把它換成這次套件的版本。
	f := newFixture(t)
	// Python 測試真的執行假的 0c-update：套件裡的程式交給真的 exec，其他外部程式仍是假的。
	fake := run
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		if isRelativeTo(name, f.bundle) {
			return pdExec(timeout, name, args...)
		}
		return fake(timeout, name, args...)
	}
	stable := f.path(StableUpdater)
	f.install()
	if exists(stable) {
		t.Fatal("沒有排程（沒有穩定副本）就不建立")
	}
	must(t, os.Mkdir(filepath.Dir(stable), 0o755))
	must(t, os.WriteFile(stable, []byte("old updater"), 0o644))
	must(t, os.Chmod(stable, 0o700))
	updater := filepath.Join(f.bundle, "bin/0c-update")

	newer := func(selftestExit int) {
		// 新版更新器換上前先跑 selftest（#293）：只有結束碼 0 才換。
		script := fmt.Sprintf("#!/bin/sh\n# newer updater %d\n[ \"$1\" = selftest ] && exit %d\nexit 0\n", selftestExit, selftestExit)
		must(t, os.WriteFile(updater, []byte(script), 0o644))
		must(t, os.Chmod(updater, 0o755))
		f.rehash()
		f.install()
	}

	for _, failing := range []int{1, 75} { // 自我測試失敗、或連不上索引：保留原本的穩定副本
		f.errOut.Reset()
		newer(failing)
		if got := readFile(t, stable); got != "old updater" {
			t.Errorf("selftest=%d：穩定副本 = %q", failing, got)
		}
		if !strings.Contains(f.errOut.String(), "自我測試") {
			t.Errorf("selftest=%d：沒有警告自我測試：%q", failing, f.errOut.String())
		}
	}
	newer(0)
	if readFile(t, stable) != readFile(t, updater) {
		t.Fatalf("穩定副本沒有換成新版：%q", readFile(t, stable))
	}
	fi, err := os.Stat(stable)
	must(t, err)
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("穩定副本只給使用者執行：%o", fi.Mode().Perm())
	}
	if f.read(".local/bin/0c-update") != readFile(t, updater) {
		t.Fatal(".local/bin/0c-update 不是新版")
	}
	if refreshStableUpdater(f.bundle, f.home) {
		t.Fatal("相同就不動")
	}
	must(t, os.Remove(stable))
	elsewhere := filepath.Join(f.root, "elsewhere")
	must(t, os.Symlink(elsewhere, stable))
	f.install() // 符號連結不跟隨；失敗也不能讓安裝失敗
	if !isSymlink(stable) {
		t.Fatal("穩定副本的符號連結被換掉了")
	}
	if exists(elsewhere) {
		t.Fatal("跟著符號連結寫到了別處")
	}
}

// 對應 test_release.py 的 test_uninstall_keeps_a_settings_program_or_menu_entry_it_does_not_own
func TestUninstallKeepsASettingsProgramOrMenuEntryItDoesNotOwn(t *testing.T) {
	f := newFixture(t)
	pdAddSettingsProgram(f)
	f.install()
	program := ".local/bin/0c-settings"
	f.write(program, "replaced by someone")
	entry := f.path(desktopEntry)
	must(t, os.Mkdir(filepath.Dir(entry), 0o755))
	must(t, os.WriteFile(entry, []byte("[Desktop Entry]\nName=mine\n"), 0o644))
	retained := f.uninstall()
	if !pdContains(retained, ".local/bin/0c-settings") {
		t.Fatalf("保留清單 = %v", retained)
	}
	if got := f.read(program); got != "replaced by someone" {
		t.Fatalf("設定程式 = %q", got)
	}
	if !exists(entry) {
		t.Fatal("不是我們建立的選單項目不動")
	}
}

// 對應 test_release.py 的 test_rollback_works_in_both_directions_around_the_optional_program
func TestRollbackWorksInBothDirectionsAroundTheOptionalProgram(t *testing.T) {
	f := newFixture(t)
	program := ".local/bin/0c-settings"
	without := f.install()
	pdAddSettingsProgram(f)
	withSettings := f.install()
	if !f.exists(program) {
		t.Fatal("設定程式沒有安裝")
	}
	// 回復到沒有設定程式的那一版：新裝的設定程式要移除。
	f.rollback(withSettings)
	if f.exists(program) {
		t.Fatal("回復後設定程式還在")
	}
	// 先裝有設定程式的，再裝沒帶的新版：舊的移除（不留沒人更新的檔案），回復時放回。
	withAgain := f.install()
	f.drop("bin/0c-settings")
	dropped := f.install()
	if f.exists(program) {
		t.Fatal("套件沒帶設定程式時，先前裝的舊版要移除")
	}
	f.rollback(dropped)
	if got := f.read(program); got != "settings program" {
		t.Fatalf("設定程式 = %q", got)
	}
	// 依序倒退到最初沒有設定程式的安裝：選用檔案不屬於必備清單，整條鏈都回得去。
	f.rollback(withAgain)
	if f.exists(program) {
		t.Fatal("回復後設定程式還在")
	}
	f.rollback(without)
	if f.exists(receiptPath) {
		t.Fatal("回復到最初後收據還在")
	}
}

// 對應 test_release.py 的 test_old_transaction_without_the_optional_entry_still_rolls_back
func TestOldTransactionWithoutTheOptionalEntryStillRollsBack(t *testing.T) {
	f := newFixture(t)
	first := f.install()
	f.put("bin/0c-server", "next engine")
	second := f.install()
	path := filepath.Join(second, "transaction.json")
	raw, err := os.ReadFile(path)
	must(t, err)
	drop := map[string]bool{}
	for _, p := range optional {
		drop[p.dst] = true // 模擬舊版安裝器寫的交易紀錄
	}
	must(t, os.WriteFile(path, pdDropKeys(t, raw, drop), 0o644))
	f.rollback(second)
	if got := f.read(".local/bin/0c-server"); got != "new bin/0c-server" {
		t.Fatalf("0c-server = %q", got)
	}
	if !exists(first) {
		t.Fatal("較早的備份不見了")
	}
}

// 對應 test_release.py 的 test_webkit_install_command_follows_the_distribution
func TestWebkitInstallCommandFollowsTheDistribution(t *testing.T) {
	for _, c := range []struct {
		release string
		command []string
	}{
		{"ID=ubuntu\nID_LIKE=debian\n", []string{"sudo", "apt", "install", "libwebkit2gtk-4.1-0"}},
		{"ID=\"linuxmint\"\nID_LIKE=\"ubuntu debian\"\n", []string{"sudo", "apt", "install", "libwebkit2gtk-4.1-0"}},
		{"ID=fedora\n", []string{"sudo", "dnf", "install", "webkit2gtk4.1"}},
		{"ID=rocky\nID_LIKE=\"rhel centos fedora\"\n", []string{"sudo", "dnf", "install", "webkit2gtk4.1"}},
		{"ID=arch\n", []string{"sudo", "pacman", "-S", "webkit2gtk-4.1"}},
		{"ID=opensuse-tumbleweed\nID_LIKE=\"opensuse suse\"\n", []string{"sudo", "zypper", "install", "libwebkit2gtk-4_1-0"}},
		{"ID=nixos\n", nil}, {"ID=archive\n", nil}, {"", nil},
	} {
		if got := webkitInstallCommand(c.release); !reflect.DeepEqual(got, c.command) {
			t.Errorf("webkitInstallCommand(%q) = %#v，應為 %#v", c.release, got, c.command)
		}
	}
}

// pdMissingLibraries 讓 missingLibraries 回傳 libs（Python 測試以 patch.object(installer, "missing_libraries") 替換）：
// Go 版經由 run 執行 ldd，所以換掉 ldd 的輸出。
func pdMissingLibraries(t *testing.T, libs ...string) {
	pdRecorder(t, func(args []string) result {
		if args[0] != "ldd" {
			return result{}
		}
		var b strings.Builder
		for _, l := range libs {
			b.WriteString("\t" + l + " => not found\n")
		}
		return result{Stdout: b.String()}
	})
}

// 對應 test_release.py 的 test_missing_webkit_is_explained_and_only_installed_with_consent
func TestMissingWebkitIsExplainedAndOnlyInstalledWithConsent(t *testing.T) {
	f := newFixture(t)
	pdAddSettingsProgram(f)
	f.install()
	var ran [][]string
	settle := func(isInteractive bool, answer, osRelease string) bool {
		f.out.Reset()
		ran = nil
		pdMissingLibraries(t, "libwebkit2gtk-4.1.so.0")
		interactive = func() bool { return isInteractive }
		ask = func(string) (string, error) { return answer, nil }
		runInteractive = func(command []string) (int, error) { ran = append(ran, command); return 0, nil }
		must(t, os.WriteFile(osReleasePath, []byte(osRelease), 0o644))
		return settingsDependencies(f.home)
	}
	if !settle(false, "y", "ID=ubuntu\n") {
		t.Fatal("缺函式庫時應回報 true")
	}
	if len(ran) != 0 {
		t.Fatalf("非互動環境（排程、管線）只說明，不執行 sudo：%v", ran)
	}
	text := f.out.String()
	for _, want := range []string{"libwebkit2gtk-4.1.so.0", "sudo apt install libwebkit2gtk-4.1-0"} {
		if !strings.Contains(text, want) {
			t.Errorf("說明沒有 %q：%q", want, text)
		}
	}
	if !strings.Contains(text, "0c-update settings") {
		t.Errorf("要告訴使用者沒有它也能用文字命令設定：%q", text)
	}
	settle(true, "n", "ID=ubuntu\n")
	if len(ran) != 0 {
		t.Fatalf("使用者不同意就不執行：%v", ran)
	}
	settle(true, "", "ID=ubuntu\n")
	if len(ran) != 0 {
		t.Fatalf("直接按 Enter 視為不同意：%v", ran)
	}
	settle(true, "y", "ID=ubuntu\n")
	if !reflect.DeepEqual(ran, [][]string{{"sudo", "apt", "install", "libwebkit2gtk-4.1-0"}}) {
		t.Fatalf("執行的指令 = %v", ran)
	}
	// 認不得的發行版：只說明要裝什麼，不猜指令。
	settle(true, "y", "ID=nixos\n")
	if !strings.Contains(f.out.String(), "WebKitGTK 4.1") {
		t.Fatalf("說明 = %q", f.out.String())
	}
	// 函式庫齊全或沒有設定程式：什麼都不說。
	f.out.Reset()
	pdMissingLibraries(t)
	interactive = func() bool { return false }
	if settingsDependencies(f.home) {
		t.Fatal("函式庫齊全時應回報 false")
	}
	if f.out.Len() != 0 {
		t.Fatalf("函式庫齊全時不該有說明：%q", f.out.String())
	}
}

// 對應 test_release.py 的 test_sudo_failure_never_breaks_the_install
func TestSudoFailureNeverBreaksTheInstall(t *testing.T) {
	f := newFixture(t)
	pdAddSettingsProgram(f)
	f.install()
	pdMissingLibraries(t, "libwebkit2gtk-4.1.so.0")
	// Python 的 run 丟出 OSError("sudo: not found")：讓真的 runInteractive 執行一個不存在的程式。
	real := runInteractive
	runInteractive = func(command []string) (int, error) {
		return real(append([]string{filepath.Join(f.root, "no-such-sudo")}, command[1:]...))
	}
	interactive = func() bool { return true }
	ask = func(string) (string, error) { return "y", nil }
	must(t, os.WriteFile(osReleasePath, []byte("ID=ubuntu\n"), 0o644))
	if !settingsDependencies(f.home) {
		t.Fatal("sudo 失敗時仍應回報 true")
	}
	if !strings.Contains(f.out.String(), "略過安裝；稍後可自行執行上面的指令。") {
		t.Fatalf("無法執行 sudo 時的說明：%q", f.out.String())
	}
}

// 對應 test_release.py 的 test_upgrade_from_zuin_release_removes_old_files_and_rolls_back
func TestUpgradeFromZuinReleaseRemovesOldFilesAndRollsBack(t *testing.T) {
	f := newFixture(t)
	// Files as installed by the zuin-* installers through 0.1.0-dev.15.
	old := map[string]string{".local/bin/zuin-server": "old engine", ".local/bin/zuin-trace": "old trace",
		".local/lib/fcitx5/libzuin.so": "old addon", ".local/share/fcitx5/addon/zuin.conf": "Library=libzuin",
		".local/share/fcitx5/inputmethod/zuin.conf": "Addon=zuin",
		".config/environment.d/90-zuin.conf":        "FCITX_ADDON_DIRS=old",
		".local/share/zuin/tools/install.py":        "old installer", ".local/bin/0c-update": "old updater",
		receiptPath: `{"version": "0.1.0-dev.15", "active": true}`}
	for _, name := range []string{"lexicon.bin", "lm.bin", "manifest.json", "NOTICE.txt", "report.txt"} {
		old[".local/share/zuin/data/"+name] = "old " + name
	}
	for relative, content := range old {
		f.write(relative, content)
	}
	backup := f.install()
	for _, relative := range legacy {
		if f.exists(relative) {
			t.Errorf("%s 還在", relative)
		}
	}
	if got := f.read(".local/bin/0c-server"); got != "new bin/0c-server" {
		t.Fatalf("0c-server = %q", got)
	}
	if got := f.read(".local/share/fcitx5/inputmethod/zuin.conf"); got != "new config/0c-im.conf" {
		t.Fatalf("inputmethod/zuin.conf = %q", got)
	}
	f.rollback(backup)
	for relative, content := range old {
		if !f.exists(relative) {
			t.Errorf("%s 沒有放回", relative)
		} else if got := f.read(relative); got != content {
			t.Errorf("%s = %q，應為 %q", relative, got, content)
		}
	}
	for _, relative := range []string{".local/bin/0c-server", ".local/bin/0c-trace", ".local/lib/fcitx5/lib0c.so",
		".local/share/fcitx5/addon/0c.conf", ".config/environment.d/90-0c.conf"} {
		if f.exists(relative) {
			t.Errorf("%s 還在", relative)
		}
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
	// The old release can be upgraded again after rolling back.
	f.install()
	if f.exists(".local/bin/zuin-server") {
		t.Fatal("再次升級後 zuin-server 還在")
	}
}

// pdRollback 是 installer.rollback(home, backup, restore_user)，失敗時中止測試，回傳另存被取代詞庫的目錄。
func pdRollback(f *fixture, backup string, restoreUser bool) string {
	f.t.Helper()
	kept, err := Rollback(f.home, backup, restoreUser)
	if err != nil {
		f.t.Fatalf("rollback：%v", err)
	}
	return kept
}

func pdRestoreUser(f *fixture, backup string) string {
	f.t.Helper()
	kept, err := RestoreUserStore(f.home, backup)
	if err != nil {
		f.t.Fatalf("restore-user：%v", err)
	}
	return kept
}

// pdWriteBundle 改套件裡的檔案但不更新 release.json（Python 測試直接 write_text）。
func pdWriteBundle(f *fixture, name, content string) {
	must(f.t, os.WriteFile(filepath.Join(f.bundle, name), []byte(content), 0o644))
}

// 對應 test_release.py 的 test_rollback_can_restore_saved_user_store_and_undo_it
func TestRollbackCanRestoreSavedUserStoreAndUndoIt(t *testing.T) {
	f := newFixture(t)
	first := f.install()
	if got := readFile(t, filepath.Join(first, savedUser)); got != "private learning" {
		t.Fatalf("備份的個人詞庫 = %q", got)
	}
	must(t, os.WriteFile(f.user, []byte("written by newer version"), 0o644))
	pdWriteBundle(f, "bin/0c-server", "next engine")
	second := f.install()
	must(t, os.WriteFile(f.user, []byte("newer format"), 0o644))
	f.rollback(second)
	if got := readFile(t, f.user); got != "newer format" { // default keeps learning
		t.Fatalf("個人詞庫 = %q", got)
	}
	f.install()
	third := f.install()
	pdRollback(f, third, true)
	if got := readFile(t, f.user); got != "newer format" { // snapshot of third == state before it
		t.Fatalf("個人詞庫 = %q", got)
	}
	must(t, os.WriteFile(f.user, []byte("after third"), 0o644))
	pdWriteBundle(f, "bin/0c-server", "fourth engine")
	fourth := f.install()
	must(t, os.WriteFile(f.user, []byte("written by fourth"), 0o644))
	kept := pdRollback(f, fourth, true)
	if got := readFile(t, f.user); got != "after third" {
		t.Fatalf("個人詞庫 = %q", got)
	}
	if got := readFile(t, filepath.Join(kept, savedUser)); got != "written by fourth" {
		t.Fatalf("另存的詞庫 = %q", got)
	}
	undo := pdRestoreUser(f, kept)
	if got := readFile(t, f.user); got != "written by fourth" {
		t.Fatalf("撤回後個人詞庫 = %q", got)
	}
	if got := readFile(t, filepath.Join(undo, savedUser)); got != "after third" {
		t.Fatalf("撤回時另存的詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_vocab_store_follows_user_store
func TestVocabStoreFollowsUserStore(t *testing.T) {
	// #127：自訂詞彙跟 user.json 一起備份；預設回復保留目前的詞，-restore-user 一起還原並可撤回；
	// 升級前還沒有自訂詞彙時，還原不刪掉後來加的詞。
	f := newFixture(t)
	vocab := f.path(".local/share/zuin/vocab.json")
	first := f.install()
	if exists(filepath.Join(first, savedVocab)) {
		t.Fatal("沒有自訂詞彙時不該備份")
	}
	must(t, os.WriteFile(vocab, []byte("words added later"), 0o644))
	pdWriteBundle(f, "bin/0c-server", "next engine")
	second := f.install()
	if got := readFile(t, filepath.Join(second, savedVocab)); got != "words added later" {
		t.Fatalf("備份的自訂詞彙 = %q", got)
	}
	f.rollback(second)
	if got := readFile(t, vocab); got != "words added later" { // default keeps everything
		t.Fatalf("自訂詞彙 = %q", got)
	}
	third := f.install()
	must(t, os.WriteFile(vocab, []byte("more words"), 0o644))
	kept := pdRollback(f, third, true)
	if got := readFile(t, vocab); got != "words added later" {
		t.Fatalf("自訂詞彙 = %q", got)
	}
	if got := readFile(t, filepath.Join(kept, savedVocab)); got != "more words" {
		t.Fatalf("另存的自訂詞彙 = %q", got)
	}
	pdRestoreUser(f, kept)
	if got := readFile(t, vocab); got != "more words" {
		t.Fatalf("撤回後自訂詞彙 = %q", got)
	}
	// A snapshot without vocab.json leaves the current file alone.
	pdRestoreUser(f, first)
	if got := readFile(t, vocab); got != "more words" {
		t.Fatalf("沒有自訂詞彙的備份不該動目前的檔案：%q", got)
	}
}

// 對應 test_release.py 的 test_restore_user_without_snapshot_changes_nothing
func TestRestoreUserWithoutSnapshotChangesNothing(t *testing.T) {
	f := newFixture(t)
	must(t, os.Remove(f.user))
	backup := f.install()
	before := f.snapshot()
	_, err := Rollback(f.home, backup, true)
	assertErr(t, err, "一般檔案")
	f.assertSnapshot(before)
	_, err = RestoreUserStore(f.home, f.root)
	assertErr(t, err, "備份目錄")
}

// 對應 test_release.py 的 test_neural_tree_installs_upgrades_rolls_back_and_uninstalls
func TestNeuralTreeInstallsUpgradesRollsBackAndUninstalls(t *testing.T) {
	f := newFixture(t)
	neural := f.path(neuralDir)
	model := filepath.Join(neural, "select/model.qsel")
	pdWriteNeural(f, "v1")
	first := f.install()
	if got := readFile(t, model); got != "v1 select/model.qsel" {
		t.Fatalf("模型 = %q", got)
	}
	v1 := pdTreeDigest(t, neural)
	pdWriteNeural(f, "v2")
	second := f.install()
	if got := readFile(t, model); got != "v2 select/model.qsel" {
		t.Fatalf("模型 = %q", got)
	}
	if got := pdTreeDigest(t, filepath.Join(second, neuralDir)); got != v1 {
		t.Fatal("備份的神經模型目錄不是 v1")
	}
	f.rollback(second)
	if got := pdTreeDigest(t, neural); got != v1 {
		t.Fatal("回復後神經模型目錄不是 v1")
	}
	f.rollback(first)
	if exists(neural) {
		t.Fatal("回復到最初後神經模型目錄還在")
	}
	f.install()
	must(t, os.WriteFile(model, []byte("locally modified"), 0o644))
	if retained := f.uninstall(); !pdContains(retained, neuralDir) {
		t.Fatalf("保留清單 = %v", retained)
	}
	if !exists(neural) {
		t.Fatal("改過的神經模型目錄不該刪")
	}
	must(t, os.WriteFile(model, []byte("v2 select/model.qsel"), 0o644))
	f.install()
	f.uninstall()
	if exists(neural) {
		t.Fatal("解除安裝後神經模型目錄還在")
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_failed_install_restores_previous_neural_tree
func TestFailedInstallRestoresPreviousNeuralTree(t *testing.T) {
	f := newFixture(t)
	neural := f.path(neuralDir)
	pdWriteNeural(f, "v1")
	f.install()
	before := pdTreeDigest(t, neural)
	pdWriteNeural(f, "v2")
	failingCopy(t, func(src, dst string) bool { return filepath.Base(dst) == "install-receipt.json" })
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "disk full")
	if got := pdTreeDigest(t, neural); got != before {
		t.Fatal("安裝失敗後神經模型目錄不是原本的")
	}
	entries, err := os.ReadDir(filepath.Dir(neural))
	must(t, err)
	var staged []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".neural-") {
			staged = append(staged, e.Name())
		}
	}
	if len(staged) != 0 {
		t.Fatalf("暫存目錄沒有清掉：%v", staged)
	}
}

// 對應 test_release.py 的 test_rollback_rejects_modified_neural_tree
func TestRollbackRejectsModifiedNeuralTree(t *testing.T) {
	f := newFixture(t)
	neural := f.path(neuralDir)
	pdWriteNeural(f, "v1")
	f.install()
	pdWriteNeural(f, "v2")
	backup := f.install()
	patched := filepath.Join(neural, "sequence_runtime.py")
	must(t, os.WriteFile(patched, []byte("patched"), 0o644))
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "已變更")
	if got := readFile(t, patched); got != "patched" {
		t.Fatalf("sequence_runtime.py = %q", got)
	}
}

// 對應 test_release.py 的 test_rollback_rejects_reappeared_legacy_file
func TestRollbackRejectsReappearedLegacyFile(t *testing.T) {
	f := newFixture(t)
	legacyServer := f.path(".local/bin/zuin-server")
	must(t, os.MkdirAll(filepath.Dir(legacyServer), 0o755))
	must(t, os.WriteFile(legacyServer, []byte("old engine"), 0o644))
	backup := f.install()
	must(t, os.WriteFile(legacyServer, []byte("someone else's file"), 0o644))
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "又出現")
	if got := readFile(t, legacyServer); got != "someone else's file" {
		t.Fatalf("zuin-server = %q", got)
	}
}

// 對應 test_release.py 的 test_rollback_after_core_update_restores_previous_pointer
func TestRollbackAfterCoreUpdateRestoresPreviousPointer(t *testing.T) {
	// 完整安裝後的核心更新會重新寫入引擎指標；回復完整安裝時改回安裝前的狀態。
	f := newFixture(t)
	pointer := f.path(pointerPath)
	must(t, os.WriteFile(pointer, []byte(`{"directory": "versions/old", "version": "0.1.0-dev.1"}`), 0o644))
	backup := f.install()
	if exists(pointer) {
		t.Fatal("完整安裝後指標還在")
	}
	must(t, os.WriteFile(pointer, []byte(`{"directory": "versions/core", "version": "0.1.0-beta.2"}`), 0o644))
	f.rollback(backup)
	if got := readFile(t, pointer); !strings.Contains(got, "versions/old") {
		t.Fatalf("指標 = %q", got)
	}

	// 安裝前沒有指標：回復時刪除核心更新寫入的指標。
	must(t, os.Remove(pointer))
	backup = f.install()
	must(t, os.WriteFile(pointer, []byte(`{"directory": "versions/core", "version": "0.1.0-beta.2"}`), 0o644))
	f.rollback(backup)
	if exists(pointer) {
		t.Fatal("回復後核心更新寫入的指標還在")
	}

	// 指標位置不是一般檔案：拒絕，且不動其他檔案。
	backup = f.install()
	must(t, os.Mkdir(pointer, 0o755))
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "一般檔案")
	if !f.exists(".local/bin/0c-server") {
		t.Fatal("拒絕回復卻動了 0c-server")
	}
}

// 對應 test_release.py 的 test_rollback_rejects_modified_installation_and_backup
func TestRollbackRejectsModifiedInstallationAndBackup(t *testing.T) {
	f := newFixture(t)
	f.install()
	backup := f.install()
	server := f.path(".local/bin/0c-server")
	content := readFile(t, server)
	must(t, os.WriteFile(server, []byte("local modification"), 0o644))
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "已變更")
	must(t, os.WriteFile(server, []byte(content), 0o644))
	must(t, os.WriteFile(filepath.Join(backup, ".local/bin/0c-server"), []byte("damaged backup"), 0o644))
	_, err = Rollback(f.home, backup, false)
	assertErr(t, err, "備份雜湊")
	if got := readFile(t, server); got != content {
		t.Fatalf("0c-server = %q", got)
	}
}

// 對應 test_release.py 的 test_failed_rollback_restores_current_files
func TestFailedRollbackRestoresCurrentFiles(t *testing.T) {
	f := newFixture(t)
	f.install()
	pdWriteBundle(f, "bin/0c-server", "next engine")
	backup := f.install()
	before := f.snapshot()
	failed := false
	failingCopy(t, func(src, dst string) bool {
		if strings.HasPrefix(src, backup) && filepath.Base(dst) == "0c-server" && !failed {
			failed = true
			return true
		}
		return false
	})
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "disk full")
	if !failed {
		t.Fatal("沒有注入失敗")
	}
	// Python 只核對先前的每個檔案內容不變（不檢查多出來的檔案）。
	after := f.snapshot()
	for path, content := range before {
		if got, ok := after[path]; !ok || got != content {
			t.Errorf("%s 與回復前不同", path)
		}
	}
}

// 對應 test_release.py 的 test_concurrent_mutations_are_rejected
func TestConcurrentMutationsAreRejected(t *testing.T) {
	f := newFixture(t)
	unlock, err := lock(f.home)
	must(t, err)
	defer unlock()
	second, err := lock(f.home)
	if err == nil {
		second()
		t.Fatal("second lock acquired")
	}
	assertErr(t, err, "正在執行")
}
