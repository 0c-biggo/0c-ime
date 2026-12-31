//go:build linux

package linuxinstall

// 移植 0.2.18 以前 scripts/test_release.py 裡測安裝工具與執行中桌面（Fcitx5 外殼路徑、#92、#93、工作階段環境）的測試。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// pcProcess 在假的 /proc 存放區建立一個行程目錄（Python 測試的 fake_process），回傳 proc。
// 要讓 userProcesses 看得到，另外以 pcShow 列出。
func pcProcess(f *fixture, name, environ, maps string) proc {
	f.t.Helper()
	store := filepath.Join(f.root, "pcproc")
	must(f.t, os.MkdirAll(store, 0o755))
	entries, err := os.ReadDir(store)
	must(f.t, err)
	pid := fmt.Sprint(len(entries) + 100)
	dir := filepath.Join(store, pid)
	must(f.t, os.Mkdir(dir, 0o755))
	must(f.t, os.WriteFile(filepath.Join(dir, "stat"), []byte(pid+" ("+name+") S 1 1 1 0 -1\n"), 0o644))
	must(f.t, os.WriteFile(filepath.Join(dir, "comm"), []byte(name+"\n"), 0o644))
	must(f.t, os.WriteFile(filepath.Join(dir, "environ"), []byte(environ), 0o644))
	must(f.t, os.WriteFile(filepath.Join(dir, "maps"), []byte(maps), 0o644))
	return proc{name, dir}
}

// pcShow 讓 userProcesses 只看得到 procs（Python 測試的 patch.object(installer, "user_processes", return_value=...)）：
// 建立新的假 /proc，裡面是指向各行程目錄的符號連結。
func pcShow(f *fixture, procs ...proc) {
	f.t.Helper()
	view, err := os.MkdirTemp(f.root, "pcview-")
	must(f.t, err)
	for _, p := range procs {
		must(f.t, os.Symlink(p.dir, filepath.Join(view, filepath.Base(p.dir))))
	}
	procRoot = view
}

// pcRecord 把 run 換成記錄命令（名稱與參數）並以 reply 回應的假程式。
func pcRecord(calls *[][]string, reply func(cmd []string) result) {
	run = func(_ time.Duration, name string, args ...string) (result, error) {
		cmd := append([]string{name}, args...)
		*calls = append(*calls, cmd)
		return reply(cmd), nil
	}
}

// pcWhichAll：每個程式都找得到（Python 的 which side_effect=lambda name: "/usr/bin/" + name）。
func pcWhichAll(name string) (string, error) { return "/usr/bin/" + name, nil }

// pcWhichOnly：只找得到 names 裡的程式。
func pcWhichOnly(names ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		if slices.Contains(names, name) {
			return "/usr/bin/" + name, nil
		}
		return "", errNoProgram
	}
}

// pcDev59 是 dev.59 的安裝：相對的 Library，靠 90-0c.conf 的 FCITX_ADDON_DIRS 找外殼（Python 的 dev59_addon_setup）。
func pcDev59(f *fixture) (conf, env string) {
	f.t.Helper()
	f.release.Channel = "public-beta"
	f.saveRelease()
	f.write(".local/share/fcitx5/addon/0c.conf", "[Addon]\nName=0c\nType=SharedLibrary\nLibrary=lib0c\nOnDemand=False\n")
	f.write(addonEnv, "# 靈犀注音 Fcitx5 外殼路徑；重新登入後生效。\n"+
		"FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\n")
	return f.path(".local/share/fcitx5/addon/0c.conf"), f.path(addonEnv)
}

// pcLines 是輸出裡的非空行（Python 測試的 shown 清單）。
func pcLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// pcSystemAddonDir 在暫存目錄建立一個「系統 addon 目錄」，回傳目錄與指向它旁邊 libFcitx5Core 的 ldd 輸出。
// Python 測試以 patch.object(installer, "system_addon_dir") 指定 /usr/lib64/fcitx5；Go 版 systemAddonDir 不能替換，
// 改由假的 fcitx5 與 ldd 讓它找到這個目錄。
func pcSystemAddonDir(f *fixture) (dir, ldd string) {
	f.t.Helper()
	lib := filepath.Join(f.root, "pcsys/usr/lib64")
	dir = filepath.Join(lib, "fcitx5")
	must(f.t, os.MkdirAll(dir, 0o755))
	must(f.t, os.WriteFile(filepath.Join(dir, "libdbus.so"), []byte("addon"), 0o644))
	must(f.t, os.WriteFile(filepath.Join(lib, "libFcitx5Core.so.7"), []byte("core"), 0o644))
	return dir, "\tlibFcitx5Core.so.7 => " + lib + "/libFcitx5Core.so.7 (0x2)\n"
}

// pcReadJSON 讀家目錄裡的 JSON 檔。
func pcReadJSON(f *fixture, relative string) map[string]any {
	f.t.Helper()
	var v map[string]any
	must(f.t, json.Unmarshal([]byte(f.read(relative)), &v))
	return v
}

// pcCommand 執行 bundle 子命令（Python 測試的 installer.main()），結束碼非 0 時測試失敗。
func pcCommand(f *fixture, env map[string]string, args ...string) {
	f.t.Helper()
	f.env = map[string]string{}
	for k, v := range env {
		f.env[k] = v
	}
	f.errOut.Reset()
	code := Command(args, f.bundle, "~/.local/bin/0c-update bundle", &f.out, &f.errOut)
	stdout, stderr = &f.out, &f.errOut // Command 結束時換回 os.Stdout
	f.env = map[string]string{}
	if code != 0 {
		f.t.Fatalf("%v 結束碼 %d：%s", args, code, f.errOut.String())
	}
}

// pcRuntimeOK 讓 RuntimeCheck 通過（Python 測試以 patch.object(installer, "runtime_check") 略過）：
// 架構相符、找得到 fcitx5、假的 run 讓套件程式與 ldd 都成功。
func pcRuntimeOK(f *fixture) {
	f.release.Machine = "x86_64"
	f.saveRelease()
	machine = func() string { return "x86_64" }
	lookPath = pcWhichOnly("fcitx5")
	run = func(_ time.Duration, name string, args ...string) (result, error) {
		f.calls = append(f.calls, strings.Join(append([]string{name}, args...), " "))
		return result{}, nil
	}
	getuid = func() int { return 1000 }
}

// 對應 test_release.py 的 test_addon_library_is_absolute_without_environment_file
func TestAddonLibraryIsAbsoluteWithoutEnvironmentFile(t *testing.T) {
	f := newFixture(t)
	// dev.59 以前的套件附有 environment.conf；新安裝器（含降版）一律不再安裝它。
	f.put("config/environment.conf", "FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\n")
	f.install()
	conf := ".local/share/fcitx5/addon/0c.conf"
	var library []string
	for _, line := range splitLines(f.read(conf), false) {
		if strings.HasPrefix(line, "Library=") {
			library = append(library, line)
		}
	}
	if want := []string{"Library=" + realpath(f.home) + "/.local/lib/fcitx5/lib0c"}; !reflect.DeepEqual(library, want) {
		t.Fatalf("Library 行 %q，應為 %q", library, want)
	}
	if !strings.Contains(f.read(conf), "Type=SharedLibrary") { // 其他設定照套件
		t.Fatal("addon 設定少了 Type=SharedLibrary")
	}
	if f.exists(addonEnv) {
		t.Fatal("不應安裝 90-0c.conf")
	}
	receipt := pcReadJSON(f, receiptPath)
	d, err := digest(f.path(conf))
	must(t, err)
	if got := receipt["files"].(map[string]any)[conf]; got != d {
		t.Fatalf("收據的 0c.conf 雜湊 %v，應為 %s", got, d)
	}
	f.uninstall()
	if f.exists(conf) {
		t.Fatal("移除後 0c.conf 仍在")
	}
}

// 對應 test_release.py 的 test_addon_library_rejects_home_fcitx_cannot_express
func TestAddonLibraryRejectsHomeFcitxCannotExpress(t *testing.T) {
	f := newFixture(t)
	content, err := os.ReadFile(filepath.Join(repoRoot(t), "platforms/linux-fcitx5/0c-addon.conf"))
	must(t, err)
	for _, home := range []string{"/home/a;b", "/home/a\"b", "/home/a\\b", "/home/a\nb"} {
		_, err := addonConf(content, home)
		assertErr(t, err, "家目錄")
	}
	_, err = addonConf([]byte("[Addon]\nName=x\n"), f.home)
	assertErr(t, err, "Library")
	out, err := addonConf(content, "/home/王")
	must(t, err)
	if !strings.Contains(string(out), "Library=/home/\xe7\x8e\x8b/.local/lib/fcitx5/lib0c\n") {
		t.Fatalf("addon 設定沒有王的 Library：%q", out)
	}
}

// 對應 test_release.py 的 test_old_addon_dirs_are_recognized_without_touching_user_directories
func TestOldAddonDirsAreRecognizedWithoutTouchingUserDirectories(t *testing.T) {
	home := "/home/u"
	for _, value := range []string{
		"${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5", // dev.59 以前（Debian 建置機）
		"${HOME}/.local/lib/fcitx5:/usr/lib64/fcitx5",                // #92 使用者自己改成 Fedora 路徑
		"/home/u/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5:/usr/lib64/fcitx5",
		"\"$HOME/.local/lib/fcitx5:/usr/lib/fcitx5/\"", "/home/u/.local/lib/fcitx5",
	} {
		if !obsoleteAddonDirs(value, home) {
			t.Errorf("%q 應認作舊版寫的", value)
		}
	}
	for _, value := range []string{
		"/usr/lib64/fcitx5", "", "${HOME}/.local/lib/fcitx5:/opt/my-addons/fcitx5",
		"/home/other/.local/lib/fcitx5:/usr/lib/fcitx5", "${HOME}/build/fcitx5:/usr/lib/fcitx5",
	} {
		if obsoleteAddonDirs(value, home) {
			t.Errorf("%q 不應認作舊版寫的", value)
		}
	}
}

// 對應 test_release.py 的 test_install_removes_only_the_old_addon_path_and_rollback_restores_it
func TestInstallRemovesOnlyTheOldAddonPathAndRollbackRestoresIt(t *testing.T) {
	f := newFixture(t)
	const removed, same = "\x00removed", "\x00same"
	cases := []struct{ before, after string }{
		// dev.59 的套件內容：整個檔案是舊版寫的，移除。
		{"# 靈犀注音 Fcitx5 外殼路徑；重新登入後生效。\nFCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\n", removed},
		// #92：使用者把系統目錄改成 Fedora 的，仍是外殼路徑，移除。
		{"FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib64/fcitx5\n# fixed\n", removed},
		// 同一檔另有使用者自己的設定：只拿掉舊路徑與它的註解。
		{"# 讓 Fcitx 5 在使用者目錄找 Zuin 的 addon（其餘 addon 仍在系統目錄）。需重新登入才生效。\n" +
			"FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\nGTK_IM_MODULE=fcitx\n", "GTK_IM_MODULE=fcitx\n"},
		// 使用者自訂的 addon 目錄：不是舊版寫的，不動。
		{"FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/opt/addons:/usr/lib64/fcitx5\n", same},
	}
	for _, c := range cases {
		f.write(addonEnv, c.before)
		backup := f.install()
		switch c.after {
		case removed:
			if f.exists(addonEnv) {
				t.Fatalf("%q：90-0c.conf 應已移除", c.before)
			}
		default:
			want := c.after
			if want == same {
				want = c.before
			}
			if got := f.read(addonEnv); got != want {
				t.Fatalf("%q：安裝後為 %q，應為 %q", c.before, got, want)
			}
		}
		f.rollback(backup)
		if got := f.read(addonEnv); got != c.before {
			t.Fatalf("%q：回復後為 %q", c.before, got)
		}
	}
}

// 對應 test_release.py 的 test_rollback_to_a_release_that_needs_the_addon_path_restores_the_session
func TestRollbackToAReleaseThatNeedsTheAddonPathRestoresTheSession(t *testing.T) {
	f := newFixture(t)
	// dev.59：相對的 Library，靠 90-0c.conf 的 FCITX_ADDON_DIRS 找外殼。
	confRel := ".local/share/fcitx5/addon/0c.conf"
	f.write(confRel, "[Addon]\nName=0c\nType=SharedLibrary\nLibrary=lib0c\n")
	f.write(addonEnv, "# 靈犀注音 Fcitx5 外殼路徑；重新登入後生效。\n"+
		"FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\n")
	tools := map[string]bool{"dbus-update-activation-environment": true, "systemctl": true}
	homeDir = func() (string, error) { return f.home, nil }
	lookPath = func(name string) (string, error) {
		if tools[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errNoProgram
	}
	backup := f.install()
	if f.exists(addonEnv) {
		t.Fatal("安裝後 90-0c.conf 應已移除")
	}
	var calls [][]string
	pcRecord(&calls, func([]string) result { return result{} })
	if got := restoreSessionAddonDirs(f.home); got != "" { // 新版是絕對路徑，不必設定
		t.Fatalf("新版不必設定，卻回傳 %q", got)
	}
	if len(calls) != 0 {
		t.Fatalf("不應執行任何命令：%q", calls)
	}
	// 安裝時已把 D-Bus 啟動環境改成只有系統目錄；回復後依放回的 90-0c.conf 設回，D-Bus 啟動的 Fcitx5 才找得到外殼。
	f.rollback(backup)
	value := realpath(f.home) + "/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5"
	if got := restoreSessionAddonDirs(f.home); got != value {
		t.Fatalf("回傳 %q，應為 %q", got, value)
	}
	if want := [][]string{{"dbus-update-activation-environment", "--systemd", "FCITX_ADDON_DIRS=" + value}}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("命令 %q，應為 %q", calls, want)
	}
	calls = nil
	delete(tools, "dbus-update-activation-environment")
	restoreSessionAddonDirs(f.home)
	if want := [][]string{{"systemctl", "--user", "set-environment", "FCITX_ADDON_DIRS=" + value}}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("命令 %q，應為 %q", calls, want)
	}
	// 安裝給別的家目錄時不碰目前的桌面。
	homeDir = func() (string, error) { return filepath.Join(f.root, "other"), nil }
	run = func(time.Duration, string, ...string) (result, error) {
		t.Error("touched session")
		return result{}, nil
	}
	if got := restoreSessionAddonDirs(f.home); got != "" {
		t.Fatalf("別的家目錄卻回傳 %q", got)
	}
	// 0.1.0-dev.15 以前：zuin.conf 與 90-zuin.conf。
	must(t, os.Remove(f.path(confRel)))
	must(t, os.Remove(f.path(addonEnv)))
	f.write(".local/share/fcitx5/addon/zuin.conf", "[Addon]\nLibrary=libzuin\n")
	f.write(".config/environment.d/90-zuin.conf", "FCITX_ADDON_DIRS=\"$HOME/.local/lib/fcitx5:/usr/lib/fcitx5\"\n")
	home := realpath(f.home)
	if got, want := restoredAddonDirs(home), home+"/.local/lib/fcitx5:/usr/lib/fcitx5"; got != want {
		t.Fatalf("restoredAddonDirs %q，應為 %q", got, want)
	}
	f.write(".config/environment.d/90-zuin.conf", "FCITX_ADDON_DIRS=${XDG_DATA_HOME}/fcitx5:/usr/lib/fcitx5\n")
	if got := restoredAddonDirs(home); got != "" { // 展開不了，不設定錯的值
		t.Fatalf("展開不了卻回傳 %q", got)
	}
}

// 對應 test_release.py 的 test_rollback_command_resets_the_session_addon_path
//
// Python 版以 patch 確認 main 以 --home 呼叫 restore_session_addon_dirs 一次。Go 不能替換函式，改看它的效果：
// 安裝前先放 dev.59 的設定（相對的 Library 與 90-0c.conf），回復後放回的版本需要 FCITX_ADDON_DIRS，
// restoreSessionAddonDirs 若以這個家目錄執行，會恰好呼叫一次 dbus-update-activation-environment 設定這個家目錄的值。
func TestRollbackCommandResetsTheSessionAddonPath(t *testing.T) {
	f := newFixture(t)
	pcDev59(f)
	backup := f.install()
	homeDir = func() (string, error) { return f.home, nil }
	lookPath = pcWhichOnly("dbus-update-activation-environment")
	getuid = func() int { return 1000 }
	var calls [][]string
	pcRecord(&calls, func([]string) result { return result{} })
	pcShow(f) // require_desktop_stopped 被替換：沒有執行中的輸入法
	pcCommand(f, nil, "rollback", "--backup", backup, "--home", f.home)
	var restored [][]string
	for _, c := range calls {
		if c[0] == "dbus-update-activation-environment" {
			restored = append(restored, c)
		}
	}
	value := realpath(f.home) + "/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5"
	if want := [][]string{{"dbus-update-activation-environment", "--systemd", "FCITX_ADDON_DIRS=" + value}}; !reflect.DeepEqual(restored, want) {
		t.Fatalf("restoreSessionAddonDirs 的命令 %q，應為 %q", restored, want)
	}
}

// 對應 test_release.py 的 test_only_a_fcitx_that_cannot_find_the_old_shell_counts_as_stuck
func TestOnlyAFcitxThatCannotFindTheOldShellCountsAsStuck(t *testing.T) {
	f := newFixture(t)
	conf, env := pcDev59(f)
	home := realpath(f.home)
	library := home + "/.local/lib/fcitx5/lib0c.so"
	found := "FCITX_ADDON_DIRS=" + home + "/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\x00"
	stuck := pcProcess(f, "fcitx5", "DISPLAY=:0\x00", "") // #93：D-Bus 啟動，拿不到登入環境的變數
	if !stuckWithoutShell(home, []proc{stuck}) {
		t.Fatal("D-Bus 啟動、找不到外殼的 Fcitx5 應算卡住")
	}
	// 系統目錄是別的發行版的也一樣找不到外殼。
	other := pcProcess(f, "fcitx5", "FCITX_ADDON_DIRS=/usr/lib64/fcitx5\x00", "")
	if !stuckWithoutShell(home, []proc{other}) {
		t.Fatal("FCITX_ADDON_DIRS 只有系統目錄的 Fcitx5 應算卡住")
	}
	mappedLine := "7f00-7f10 r-xp 00000000 08:02 1 " + library + "\n"
	for _, c := range []struct {
		name  string
		procs []proc
	}{
		{"沒有 Fcitx5 在執行", nil},
		// 找得到外殼卻沒載入：例如使用者在 Fcitx5 停用了這個 addon，是使用者的選擇。
		{"環境帶著外殼目錄", []proc{pcProcess(f, "fcitx5", found, "")}},
		{"環境寫 $HOME", []proc{pcProcess(f, "fcitx5", "FCITX_ADDON_DIRS=$HOME/.local/lib/fcitx5/\x00", "")}},
		// #92：外殼有載入，zuin 一直留在清單裡。使用者自己拿掉靈犀注音時外殼也照樣載入（OnDemand=False）。
		{"外殼已映射", []proc{pcProcess(f, "fcitx5", "", mappedLine)}},
		{"其中一個已映射", []proc{stuck, pcProcess(f, "fcitx5", "", mappedLine)}},
	} {
		if stuckWithoutShell(home, c.procs) {
			t.Errorf("%s：不應算卡住", c.name)
		}
	}
	unreadable := pcProcess(f, "fcitx5", "", "")
	must(t, os.Remove(filepath.Join(unreadable.dir, "maps")))
	if stuckWithoutShell(home, []proc{unreadable}) { // 讀不到 maps：當成已映射
		t.Fatal("讀不到 maps 不應算卡住")
	}
	// 不靠 FCITX_ADDON_DIRS 的安裝：新版的絕對 Library，或 90-0c.conf 沒有舊版寫的那行。
	must(t, os.WriteFile(conf, []byte("[Addon]\nName=0c\nLibrary="+home+"/.local/lib/fcitx5/lib0c\n"), 0o644))
	if stuckWithoutShell(home, []proc{stuck}) {
		t.Fatal("絕對 Library 不應算卡住")
	}
	pcDev59(f)
	must(t, os.WriteFile(env, []byte("FCITX_ADDON_DIRS=/opt/addons:/usr/lib64/fcitx5\n"), 0o644))
	if stuckWithoutShell(home, []proc{stuck}) {
		t.Fatal("90-0c.conf 不是舊版寫的，不應算卡住")
	}
	must(t, os.Remove(env))
	if stuckWithoutShell(home, []proc{stuck}) {
		t.Fatal("沒有 90-0c.conf 不應算卡住")
	}
	pcDev59(f)
	must(t, os.Remove(conf))
	if stuckWithoutShell(home, []proc{stuck}) {
		t.Fatal("沒有 addon 設定不應算卡住")
	}
}

// 對應 test_release.py 的 test_stuck_install_leaves_a_one_time_todo_to_restore_the_input_method
//
// Python 版替換了 runtime_check、require_desktop_stopped、clear_session_addon_dirs、restore_session_addon_dirs 與
// settings_dependencies。Go 不能替換函式：以 pcRuntimeOK 讓檢查通過，其餘走假的 run（ZC_MANAGED_RELOAD=1 本來就略過
// settings_dependencies）；回復與移除時 require_desktop_stopped 會擋下執行中的 Fcitx5，所以那兩步不列出行程
// （Python 版這兩步裡只有被替換掉的 require_desktop_stopped 會看行程）。
func TestStuckInstallLeavesAOneTimeTodoToRestoreTheInputMethod(t *testing.T) {
	f := newFixture(t)
	_, env := pcDev59(f)
	stuck := pcProcess(f, "fcitx5", "DISPLAY=:0\x00", "")
	pcRuntimeOK(f)
	homeDir = func() (string, error) { return f.home, nil }
	main := func(environ map[string]string, argv ...string) {
		t.Helper()
		e := map[string]string{"ZC_MANAGED_RELOAD": "1"}
		for k, v := range environ {
			e[k] = v
		}
		pcCommand(f, e, append(argv, "--bundle", f.bundle, "--home", f.home)...)
	}
	// 0c-update 的 installUnusedShell（dev.60 更新器）以 ZC_SHELL_UNUSED=1 執行新套件的 install.py。
	pcShow(f, stuck)
	main(map[string]string{"ZC_SHELL_UNUSED": "1"}, "install")
	if f.exists(addonEnv) { // 舊設定照常移除；判斷在移除之前
		t.Fatalf("90-0c.conf 應已移除：%s", env)
	}
	todo := pcReadJSON(f, zuinRestore)
	if todo["schema"] != float64(1) || todo["version"] != f.release.Version {
		t.Fatalf("待辦內容 %v", todo)
	}
	// 已換成絕對路徑：之後的安裝不再判定卡住，也不清掉還沒完成的待辦（可能還沒重新登入）。
	main(map[string]string{"ZC_SHELL_UNUSED": "1"}, "install")
	if !f.exists(zuinRestore) {
		t.Fatal("第二次安裝不應清掉待辦")
	}
	// 回復、移除後待辦作廢，免得日後把使用者自己拿掉的靈犀注音加回去。
	backup := pcReadJSON(f, receiptPath)["backup"].(string)
	pcShow(f)
	main(nil, "rollback", "--backup", backup)
	if f.exists(zuinRestore) {
		t.Fatal("回復後待辦應作廢")
	}
	f.write(zuinRestore, "{}")
	main(nil, "uninstall")
	if f.exists(zuinRestore) {
		t.Fatal("移除後待辦應作廢")
	}
}

// 對應 test_release.py 的 test_install_outside_the_stuck_state_leaves_no_restore_todo
func TestInstallOutsideTheStuckStateLeavesNoRestoreTodo(t *testing.T) {
	f := newFixture(t)
	home := realpath(f.home)
	found := "FCITX_ADDON_DIRS=" + home + "/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\x00"
	pcRuntimeOK(f)
	homeDir = func() (string, error) { return f.home, nil }
	for _, c := range []struct {
		name    string
		environ map[string]string
		process string
	}{
		{"一行安裝自己設定輸入法清單", map[string]string{"ZC_INPUT_SETUP": "1"}, "DISPLAY=:0\x00"},
		{"Fcitx5 找得到外殼", map[string]string{"ZC_SHELL_UNUSED": "1"}, found},
	} {
		pcDev59(f)
		pcShow(f, pcProcess(f, "fcitx5", c.process, ""))
		e := map[string]string{"ZC_MANAGED_RELOAD": "1"}
		for k, v := range c.environ {
			e[k] = v
		}
		pcCommand(f, e, "install", "--bundle", f.bundle, "--home", f.home)
		if f.exists(zuinRestore) {
			t.Fatalf("%s：不應留下補回待辦", c.name)
		}
	}
	// 安裝給別的家目錄（--home）時不看目前桌面的 Fcitx5。
	// Python 版讓 user_processes 一被呼叫就失敗；Go 版列出一個卡住的 Fcitx5：若看了桌面就會判定要補回。
	pcDev59(f)
	pcShow(f, pcProcess(f, "fcitx5", "DISPLAY=:0\x00", ""))
	homeDir = func() (string, error) { return filepath.Join(f.root, "other"), nil }
	if zuinRestoreNeeded(f.home) {
		t.Fatal("別的家目錄不應看目前桌面的 Fcitx5")
	}
	homeDir = func() (string, error) { return f.home, nil }
	if !zuinRestoreNeeded(f.home) { // 對照：同一個狀態裝給目前使用者時會判定卡住
		t.Fatal("對照組：目前使用者的卡住狀態應判定要補回")
	}
}

// 對應 test_release.py 的 test_uninstall_removes_the_environment_file_an_old_release_installed
func TestUninstallRemovesTheEnvironmentFileAnOldReleaseInstalled(t *testing.T) {
	f := newFixture(t)
	f.install()
	f.write(addonEnv, "FCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\n")
	receipt := pcReadJSON(f, receiptPath)
	d, err := digest(f.path(addonEnv))
	must(t, err)
	receipt["files"].(map[string]any)[addonEnv] = d // dev.59 的收據
	b, err := json.Marshal(receipt)
	must(t, err)
	f.write(receiptPath, string(b))
	f.uninstall()
	if f.exists(addonEnv) {
		t.Fatal("移除後 90-0c.conf 仍在")
	}
}

// 對應 test_release.py 的 test_blocked_reinstall_says_how_to_stop_instead_of_pointing_to_finish
func TestBlockedReinstallSaysHowToStopInsteadOfPointingToFinish(t *testing.T) {
	f := newFixture(t)
	pcShow(f, pcProcess(f, "0c-server", "", ""), pcProcess(f, "fcitx5", "", ""))
	err := requireDesktopStopped(false, "覆蓋")
	if err == nil {
		t.Fatal("有輸入法在執行時應擋下")
	}
	message := err.Error()
	if !strings.Contains(message, "pkill -x fcitx5; pkill -x 0c-server") { // 先停框架，引擎才不會被重新啟動
		t.Fatalf("訊息 %q", message)
	}
	if !strings.Contains(message, "登出再登入") || strings.Contains(message, "0c-update finish") {
		t.Fatalf("訊息 %q", message)
	}
	pcShow(f, pcProcess(f, "0c-ibus", "", ""))
	err = requireDesktopStopped(false, "覆蓋")
	assertErr(t, err, "切回「靈犀注音」")
	if strings.Contains(err.Error(), "登出") {
		t.Fatalf("訊息 %q", err)
	}
	pcShow(f, pcProcess(f, "0c-server", "", ""))
	err = requireDesktopStopped(false, "移除")
	assertErr(t, err, "不能直接移除。") // #280：解除安裝時不說「覆蓋」
	if strings.Contains(err.Error(), "切回") {
		t.Fatalf("移除後沒有可以切回的：%q", err)
	}
	pcShow(f)
	must(t, requireDesktopStopped(false, "覆蓋"))
}

// 對應 test_release.py 的 test_reinstall_proceeds_when_running_fcitx_does_not_use_the_shell
func TestReinstallProceedsWhenRunningFcitxDoesNotUseTheShell(t *testing.T) {
	f := newFixture(t)
	library := realpath(f.home) + "/.local/lib/fcitx5/lib0c.so"
	unused := pcProcess(f, "fcitx5", "", "") // #93：D-Bus 啟動的 Fcitx5 沒載入外殼
	loaded := pcProcess(f, "fcitx5", "", "7f00-7f10 r-xp 00000000 08:02 1 "+library+"\n")
	owner := "b true"
	run = func(time.Duration, string, ...string) (result, error) { return result{Stdout: owner}, nil }
	lookPath = pcWhichAll
	pcShow(f, unused)
	must(t, requireDesktopStopped(true, "覆蓋"))
	pcShow(f, unused, pcProcess(f, "0c-server", "", ""))
	err := requireDesktopStopped(true, "覆蓋")
	assertErr(t, err, "pkill -x 0c-server 結束")
	if strings.Contains(err.Error(), "fcitx5") {
		t.Fatalf("沒用外殼的 Fcitx5 不應列入：%q", err)
	}
	pcShow(f, loaded)
	assertErr(t, requireDesktopStopped(true, "覆蓋"), "pkill -x fcitx5")
	// #92：外殼載入了，但 Fcitx5 沒有自己的 D-Bus 名稱（系統 addon 載不到），沒人能打字。
	owner = "b false"
	must(t, requireDesktopStopped(true, "覆蓋"))
	owner = "" // 查不出來：當成使用中
	if requireDesktopStopped(true, "覆蓋") == nil {
		t.Fatal("查不出 D-Bus 名稱時應當成使用中")
	}
	f.env["ZC_SHELL_UNUSED"] = "1" // 0c-update 已確認
	must(t, requireDesktopStopped(true, "覆蓋"))
	delete(f.env, "ZC_SHELL_UNUSED")
	if requireDesktopStopped(false, "覆蓋") == nil { // 解除安裝、回復不放寬
		t.Fatal("解除安裝、回復不應放寬")
	}
}

// 對應 test_release.py 的 test_replaced_legacy_or_unreadable_shell_still_counts_as_in_use
func TestReplacedLegacyOrUnreadableShellStillCountsAsInUse(t *testing.T) {
	f := newFixture(t)
	// 上次更新換了 lib0c.so 但 Fcitx5 沒重新啟動：使用者還在用舊外殼打字，重跑安裝不能跳過組字保護。
	core := "7f00-7f10 r-xp 00000000 08:01 7 /usr/lib64/libFcitx5Core.so.7\n"
	home := realpath(f.home)
	cases := []struct {
		name, maps string
		mapped     bool
	}{
		{"目前路徑", "7f20-7f30 r-xp 00000000 08:02 1234 " + home + "/.local/lib/fcitx5/lib0c.so\n", true},
		{"已被取代", "7f20-7f30 r-xp 00000000 08:02 1234 " + home + "/.local/lib/fcitx5/lib0c.so (deleted)\n", true},
		{"別的 inode", "7f20-7f30 r-xp 00000000 08:02 99 /var/home/u/.local/lib/fcitx5/lib0c.so\n", true},
		{"dev.15 以前的 libzuin.so", "7f20-7f30 r-xp 00000000 08:02 5 " + home + "/.local/lib/fcitx5/libzuin.so (deleted)\n", true},
		{"家目錄含空白", "7f20-7f30 r-xp 00000000 08:02 5 /home/u v/.local/lib/fcitx5/lib0c.so\n", true},
		{"沒有外殼（#93）", "7f20-7f30 r-xp 00000000 08:02 6 /usr/lib64/fcitx5/libdbus.so\n", false},
		{"名字相近", "7f20-7f30 r-xp 00000000 08:02 6 /opt/x/lib0c.so.bak\n", false},
	}
	run = func(time.Duration, string, ...string) (result, error) { return result{Stdout: "b true"}, nil }
	lookPath = pcWhichAll
	for _, c := range cases {
		p := pcProcess(f, "fcitx5", "", core+c.maps)
		if got := mapsShell(p.dir); got != c.mapped {
			t.Errorf("%s：mapsShell %v，應為 %v", c.name, got, c.mapped)
		}
		pcShow(f, p)
		err := requireDesktopStopped(true, "覆蓋")
		if c.mapped {
			if err == nil || !strings.Contains(err.Error(), "pkill -x fcitx5") {
				t.Errorf("%s：應擋下並說 pkill -x fcitx5，卻是 %v", c.name, err)
			}
		} else if err != nil {
			t.Errorf("%s：不應擋下：%v", c.name, err)
		}
	}
	unreadable := pcProcess(f, "fcitx5", "", "")
	must(t, os.Remove(filepath.Join(unreadable.dir, "maps"))) // 讀不到 maps：當成使用中
	if !mapsShell(unreadable.dir) {
		t.Fatal("讀不到 maps 應當成已映射")
	}
	pcShow(f, unreadable)
	assertErr(t, requireDesktopStopped(true, "覆蓋"), "pkill -x fcitx5")
}

// 對應 test_release.py 的 test_system_addon_dir_follows_the_linked_fcitx_library
func TestSystemAddonDirFollowsTheLinkedFcitxLibrary(t *testing.T) {
	f := newFixture(t)
	lib := filepath.Join(f.root, "usr/lib64")
	must(t, os.MkdirAll(filepath.Join(lib, "fcitx5"), 0o755))
	must(t, os.WriteFile(filepath.Join(lib, "libFcitx5Core.so.5.1.23"), []byte("core"), 0o644))
	must(t, os.Symlink("libFcitx5Core.so.5.1.23", filepath.Join(lib, "libFcitx5Core.so.7")))
	out := "\tlibFcitx5Utils.so.2 => " + lib + "/libFcitx5Utils.so.2 (0x1)\n\tlibFcitx5Core.so.7 => " + lib + "/libFcitx5Core.so.7 (0x2)\n"
	run = func(time.Duration, string, ...string) (result, error) { return result{Stdout: out}, nil }
	lookPath = func(string) (string, error) { return "/usr/bin/fcitx5", nil }
	if got := systemAddonDir(); got != "" { // 目錄裡沒有 addon
		t.Fatalf("目錄裡沒有 addon 卻回傳 %q", got)
	}
	must(t, os.WriteFile(filepath.Join(lib, "fcitx5/libdbus.so"), []byte("addon"), 0o644))
	if got, want := systemAddonDir(), filepath.Join(lib, "fcitx5"); got != want {
		t.Fatalf("systemAddonDir %q，應為 %q", got, want)
	}
	lookPath = func(string) (string, error) { return "", errNoProgram }
	if got := systemAddonDir(); got != "" {
		t.Fatalf("沒有 fcitx5 卻回傳 %q", got)
	}
}

// 對應 test_release.py 的 test_session_drops_the_old_addon_path
//
// Python 版把 system_addon_dir 換成回傳 /usr/lib64/fcitx5；Go 版由假的 fcitx5 與 ldd 讓它找到暫存目錄裡的系統 addon
// 目錄（pcSystemAddonDir），斷言改比對這個目錄。ldd 是這個替換的一部分，不記入 calls。
func TestSessionDropsTheOldAddonPath(t *testing.T) {
	f := newFixture(t)
	system, ldd := pcSystemAddonDir(f)
	var calls [][]string
	systemd := map[string]string{"FCITX_ADDON_DIRS": realpath(f.home) + "/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5"}
	run = func(_ time.Duration, name string, args ...string) (result, error) {
		if name == "ldd" {
			return result{Stdout: ldd}, nil
		}
		cmd := append([]string{name}, args...)
		calls = append(calls, cmd)
		if len(cmd) >= 3 && reflect.DeepEqual(cmd[:3], []string{"systemctl", "--user", "show-environment"}) {
			var b strings.Builder
			for k, v := range systemd {
				b.WriteString(k + "=" + v + "\n")
			}
			return result{Stdout: b.String()}, nil
		}
		if len(cmd) >= 4 && reflect.DeepEqual(cmd[:3], []string{"systemctl", "--user", "unset-environment"}) {
			delete(systemd, cmd[3])
		}
		if name == "dbus-update-activation-environment" {
			_, _, v := partition(cmd[1], "=")
			systemd["FCITX_ADDON_DIRS"] = v // dbus-broker 轉給 systemd
		}
		return result{}, nil
	}
	homeDir = func() (string, error) { return f.home, nil }
	pcShow(f)
	lookPath = pcWhichAll
	dbusCall := []string{"dbus-update-activation-environment", "FCITX_ADDON_DIRS=" + system}
	containsCall := func(want []string) bool {
		for _, c := range calls {
			if reflect.DeepEqual(c, want) {
				return true
			}
		}
		return false
	}
	if !clearSessionAddonDirs(f.home, false) {
		t.Fatal("systemd 帶著舊值時應清掉")
	}
	// dbus-daemon 的啟動環境刪不掉變數：改成這台電腦的系統目錄，與沒設定時相同；systemd 那邊拿掉。
	if !containsCall(dbusCall) {
		t.Fatalf("命令 %q 少了 %q", calls, dbusCall)
	}
	if want := []string{"systemctl", "--user", "unset-environment", "FCITX_ADDON_DIRS"}; !reflect.DeepEqual(calls[len(calls)-1], want) {
		t.Fatalf("最後的命令 %q，應為 %q", calls[len(calls)-1], want)
	}
	if _, ok := systemd["FCITX_ADDON_DIRS"]; ok {
		t.Fatal("systemd 仍有 FCITX_ADDON_DIRS")
	}
	// 管理員沒帶舊值，但這次移除了舊的 90-0c.conf：D-Bus 可能載入過它，同樣更正。
	calls = nil
	if !clearSessionAddonDirs(f.home, true) {
		t.Fatal("stale 時應清掉")
	}
	if !containsCall(dbusCall) {
		t.Fatalf("命令 %q 少了 %q", calls, dbusCall)
	}
	if _, ok := systemd["FCITX_ADDON_DIRS"]; ok {
		t.Fatal("systemd 仍有 FCITX_ADDON_DIRS")
	}
	// 使用者自己的路徑不動。
	calls = nil
	systemd["FCITX_ADDON_DIRS"] = "/opt/mine:/usr/lib64/fcitx5"
	if clearSessionAddonDirs(f.home, false) {
		t.Fatal("使用者自己的路徑不應動")
	}
	if want := [][]string{{"systemctl", "--user", "show-environment"}}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("命令 %q，應為 %q", calls, want)
	}
	// 安裝給別的家目錄（測試、--home）時不碰目前的桌面。
	homeDir = func() (string, error) { return filepath.Join(f.root, "other"), nil }
	run = func(time.Duration, string, ...string) (result, error) {
		t.Error("touched session")
		return result{}, nil
	}
	if clearSessionAddonDirs(f.home, true) {
		t.Fatal("別的家目錄不應回傳 true")
	}
}

// 對應 test_release.py 的 test_running_fcitx_is_asked_to_load_the_new_addon
func TestRunningFcitxIsAskedToLoadTheNewAddon(t *testing.T) {
	f := newFixture(t)
	library := realpath(f.home) + "/.local/lib/fcitx5/lib0c.so"
	mapped := "7f00-7f10 r-xp 00000000 08:02 1234 " + library + "\n"
	p := pcProcess(f, "fcitx5", "", "")
	var refreshed [][]string
	run = func(_ time.Duration, name string, args ...string) (result, error) {
		refreshed = append(refreshed, append([]string{name}, args...))
		must(t, os.WriteFile(filepath.Join(p.dir, "maps"), []byte(mapped), 0o644)) // Refresh 之後 Fcitx5 載入了 addon
		return result{}, nil
	}
	pcShow(f, p)
	lookPath = pcWhichAll
	if loaded, _ := reportFcitxAddon(f.home, time.Second); !loaded {
		t.Fatal("Refresh 後應已載入")
	}
	if len(refreshed) == 0 || !reflect.DeepEqual(refreshed[0][:3], []string{"busctl", "--user", "--auto-start=no"}) {
		t.Fatalf("命令 %q", refreshed)
	}
	shown := pcLines(f.out.String())
	if len(shown) == 0 || !strings.Contains(shown[len(shown)-1], "不必重新登入") {
		t.Fatalf("輸出 %q", shown)
	}
	refreshed = nil
	if loaded, _ := reportFcitxAddon(f.home, time.Second); !loaded {
		t.Fatal("已載入時應回報已載入")
	}
	if len(refreshed) != 0 { // 已載入就不打擾
		t.Fatalf("已載入卻執行了 %q", refreshed)
	}
	pcShow(f)
	if _, known := reportFcitxAddon(f.home, 3*time.Second); known {
		t.Fatal("沒有 Fcitx5 時應回傳 None（known=false）")
	}
}

// 對應 test_release.py 的 test_refresh_never_starts_another_fcitx_over_dbus
func TestRefreshNeverStartsAnotherFcitxOverDbus(t *testing.T) {
	f := newFixture(t)
	// #102：沒有 busctl 時，已載入外殼的 Fcitx5 只有確知沒持有名稱才允許覆蓋，
	// 也只有確知持有名稱才能送 Refresh，避免 D-Bus 另外啟動一個 Fcitx5。
	lookPath = pcWhichOnly("dbus-send")
	maps := "7f00-7f10 r-xp 00000000 08:02 1 " + filepath.Join(f.home, addonLibrary+".so") + "\n"
	pcShow(f, pcProcess(f, "fcitx5", "", maps))
	const header = "method return time=1798731017.899456 sender=org.freedesktop.DBus -> destination=:1.0 serial=3 reply_serial=2\n"
	for _, tc := range []struct {
		name                  string
		reply                 result
		err                   error
		allowInstall, refresh bool
	}{
		{name: "有持有者", reply: result{Stdout: header + "   boolean true\n"}, refresh: true},
		{name: "無持有者", reply: result{Stdout: header + "   boolean false\n"}, allowInstall: true},
		{name: "只有真值", reply: result{Stdout: "boolean true"}, refresh: true},
		{name: "只有假值", reply: result{Stdout: "boolean false"}, allowInstall: true},
		{name: "空白", reply: result{Stdout: " \n"}},
		{name: "不明回覆", reply: result{Stdout: "unknown"}},
		{name: "殘缺", reply: result{Stdout: header}},
		{name: "夾雜文字", reply: result{Stdout: "unexpected boolean true"}},
		{name: "矛盾", reply: result{Stdout: header + "   boolean true\n   boolean false\n"}},
		{name: "結束碼非零仍有真值", reply: result{Code: 1, Stdout: "boolean true"}},
		{name: "結束碼非零仍有假值", reply: result{Code: 1, Stdout: "boolean false"}},
		{name: "無法執行", err: errNoProgram},
		{name: "逾時仍有真值", reply: result{Stdout: "boolean true"}, err: os.ErrDeadlineExceeded},
		{name: "逾時仍有假值", reply: result{Stdout: "boolean false"}, err: os.ErrDeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refreshed := false
			run = func(_ time.Duration, name string, args ...string) (result, error) {
				switch {
				case name == "dbus-send" && slices.Contains(args, "org.freedesktop.DBus.NameHasOwner"):
					return tc.reply, tc.err
				case name == "dbus-send" && slices.Contains(args, "org.fcitx.Fcitx.Controller1.Refresh"):
					refreshed = true
					return result{}, nil
				}
				t.Fatalf("非預期命令 %s %q", name, args)
				return result{}, nil
			}
			if err := requireDesktopStopped(true, "覆蓋"); (err == nil) != tc.allowInstall {
				t.Errorf("應允許覆蓋 %v，實際錯誤 %v", tc.allowInstall, err)
			}
			if got := refreshFcitx(); got != tc.refresh || refreshed != tc.refresh {
				t.Errorf("Refresh 呼叫 %v、回傳 %v，兩者應為 %v", refreshed, got, tc.refresh)
			}
		})
	}
}

// 對應 test_release.py 的 test_fcitx_that_cannot_load_the_addon_gets_restart_hint
//
// Python 版把 system_addon_dir 換成回傳 /usr/lib64/fcitx5；Go 版由假的 fcitx5 與 ldd 讓它找到暫存目錄裡的系統 addon
// 目錄（pcSystemAddonDir），其餘命令照 Python 版一律失敗（結束碼 1）。
func TestFcitxThatCannotLoadTheAddonGetsRestartHint(t *testing.T) {
	f := newFixture(t)
	system, ldd := pcSystemAddonDir(f)
	// #92：Fcitx5 以只含 Debian 路徑的 FCITX_ADDON_DIRS 啟動，連 D-Bus addon 都沒載入，Refresh 也失敗。
	p := pcProcess(f, "fcitx5", "FCITX_ADDON_DIRS=/h/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\x00", "")
	run = func(_ time.Duration, name string, args ...string) (result, error) {
		if name == "ldd" {
			return result{Stdout: ldd}, nil
		}
		return result{Code: 1}, nil
	}
	pcShow(f, p)
	lookPath = pcWhichAll
	if loaded, _ := reportFcitxAddon(f.home, 200*time.Millisecond); loaded {
		t.Fatal("載不到時不應回報已載入")
	}
	shown := pcLines(f.out.String())
	if len(shown) < 2 {
		t.Fatalf("輸出 %q", shown)
	}
	if !strings.Contains(shown[0], "請登出再登入") {
		t.Fatalf("第一行 %q", shown[0])
	}
	if !strings.Contains(shown[1], system) {
		t.Fatalf("第二行 %q 沒有 %s", shown[1], system)
	}
}
