//go:build linux

package linuxinstall

// 命令列：參數、訊息與結束碼與 0.2.18 以前的 install.py 相同（舊的更新器與文件照舊經由套件的 install.py 轉過來，
// 舊更新器還會改寫其中兩句）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseArgsAcceptsTheOldInstallPyArguments(t *testing.T) {
	newFixture(t)
	for _, args := range [][]string{
		{"rollback", "--backup", "/b", "--restore-user", "--home", "/h", "--bundle", "/x"},
		{"--backup", "/b", "rollback", "--restore-user", "--home=/h", "--bundle", "/x"},
		{"-backup", "/b", "-restore-user", "-home", "/h", "-bundle", "/x", "rollback"},
	} {
		o, err := ParseArgs(args, "/default")
		if err != nil {
			t.Fatalf("%v：%v", args, err)
		}
		if *o != (Options{Action: "rollback", Backup: "/b", RestoreUser: true, Home: "/h", Bundle: "/x"}) {
			t.Fatalf("%v → %+v", args, *o)
		}
	}
	o, err := ParseArgs([]string{"install"}, "/default")
	must(t, err)
	if o.Bundle != "/default" || o.Home == "" {
		t.Fatalf("預設值：%+v", *o)
	}
}

func TestCommandRejectsBadArgumentsWithExitCode2(t *testing.T) {
	f := newFixture(t)
	for _, args := range [][]string{{}, {"upgrade"}, {"install", "check"}, {"install", "--nope"}} {
		f.errOut.Reset()
		if code := Command(args, f.bundle, "u", &f.out, &f.errOut); code != 2 {
			t.Fatalf("%v 的結束碼 %d", args, code)
		}
		if !strings.Contains(f.errOut.String(), "用法：0c-update bundle") {
			t.Fatalf("%v 沒有說明用法：%q", args, f.errOut.String())
		}
	}
}

// 失敗時說的是哪個動作失敗（#280），結束碼 1。
func TestCommandNamesTheFailedAction(t *testing.T) {
	f := newFixture(t)
	for action, want := range map[string]string{
		"rollback":     "回復失敗：rollback 需要 --backup",
		"restore-user": "還原個人詞庫失敗：restore-user 需要 --backup",
		"check":        "檢查失敗：",
		"install":      "安裝失敗：",
	} {
		f.errOut.Reset()
		if code := Command([]string{action, "--home", f.home, "--bundle", f.bundle}, f.bundle, "u", &f.out, &f.errOut); code != 1 {
			t.Fatalf("%s 的結束碼 %d", action, code)
		}
		if !strings.HasPrefix(f.errOut.String(), want) {
			t.Fatalf("%s 的訊息：%q", action, f.errOut.String())
		}
	}
	getuid = func() int { return 0 }
	f.errOut.Reset()
	Command([]string{"uninstall", "--home", f.home}, f.bundle, "u", &f.out, &f.errOut)
	if f.errOut.String() != "解除安裝失敗：請以一般使用者執行，不要使用 sudo\n" {
		t.Fatalf("root：%q", f.errOut.String())
	}
}

// #124：Ubuntu ARM64 只有 IBus。模擬 uname 及外部程式，在隔離家目錄執行安裝命令。
func TestLinuxArm64InstallsIBusBundleAndRejectsAmd64(t *testing.T) {
	f := newFixture(t)
	machine = func() string { return "aarch64" }
	stubRuntimeCheck(f)
	lookPath = pcWhichOnly("ibus-daemon")
	f.put("bin/0c-ibus", "arm64 ibus")
	f.env["ZC_UPDATER"] = "1"
	f.env["ZC_INPUT_SETUP"] = "1"
	install := func() int {
		return Command([]string{"install", "--home", f.home, "--bundle", f.bundle}, f.bundle, "0c-update bundle", &f.out, &f.errOut)
	}
	if code := install(); code != 0 || f.read(".local/bin/0c-ibus") != "arm64 ibus" || !f.exists(".local/bin/0c-update") {
		t.Fatalf("ARM64 IBus 安裝失敗：%d %s", code, f.errOut.String())
	}
	f.release.Machine = "x86_64"
	f.put("bin/0c-ibus", "amd64 ibus")
	if code := install(); code == 0 || !strings.Contains(f.errOut.String(), "x86_64") || f.read(".local/bin/0c-ibus") != "arm64 ibus" {
		t.Fatalf("不同架構的套件不可取代既有安裝：%d %s", code, f.errOut.String())
	}
}

// check、install、rollback、restore-user、uninstall 的輸出；「重新登入後生效。」與更新器代為執行時的說明是舊更新器
// 會辨認、改寫的句子，一字不能改。
func TestCommandMessagesMatchTheOldInstaller(t *testing.T) {
	f := newFixture(t)
	stubRuntimeCheck(f)
	run1 := func(args ...string) string {
		f.out.Reset()
		f.errOut.Reset()
		if code := Command(append(args, "--home", f.home, "--bundle", f.bundle), f.bundle, "/stable/0c-update bundle", &f.out, &f.errOut); code != 0 {
			t.Fatalf("%v：%d %s", args, code, f.errOut.String())
		}
		return f.out.String()
	}
	if out := run1("check"); out != "已驗證靈犀注音 0.1.0-beta.1（public-beta）\n" {
		t.Fatalf("check：%q", out)
	}
	f.env["ZC_UPDATER"] = "1"
	f.env["ZC_MANAGED_RELOAD"] = "1"
	out := run1("install")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "安裝完成，舊程式與配對字典備份："+realpath(f.home)+"/.local/share/zuin/backups/0c-install-") ||
		lines[2] != "個人詞庫已保留，更新器將重新載入輸入法並核對生效。" {
		t.Fatalf("install：%q", out)
	}
	delete(f.env, "ZC_MANAGED_RELOAD")
	f.env["ZC_SHELL_UNUSED"] = "1"
	if out := run1("install"); !strings.HasSuffix(out, "\n個人詞庫已保留。登出再登入後生效。\n") {
		t.Fatalf("install（沒用外殼）：%q", out)
	}
	f.env["ZC_INPUT_SETUP"] = "1"
	out = run1("install")
	if !strings.HasSuffix(out, "\n個人詞庫已保留。\n") {
		t.Fatalf("install（首次設定）：%q", out)
	}
	// 安裝成功後只留這一次的備份（#179）。
	backup := strings.TrimPrefix(strings.Split(out, "\n")[1], "安裝完成，舊程式與配對字典備份：")
	if out := run1("rollback", "--backup", backup, "--restore-user"); !strings.Contains(out, "撤回：/stable/0c-update bundle restore-user --backup ") ||
		!strings.HasSuffix(out, "\n重新登入後生效。\n") {
		t.Fatalf("rollback：%q", out)
	}
	if out := run1("restore-user", "--backup", backup); !strings.HasPrefix(out, "已還原個人詞庫；還原前的詞庫另存於：") {
		t.Fatalf("restore-user：%q", out)
	}
	if out := run1("uninstall"); !strings.HasPrefix(out, "已移除套件程式；字典、個人詞庫、診斷紀錄與備份保留。\n") {
		t.Fatalf("uninstall：%q", out)
	}
	if f.exists(lookup(payload, "bin/0c-server")) || !f.exists(userStore) {
		t.Fatal("移除後程式還在或個人詞庫不見了")
	}
}

// 新版安裝 0.2.18 以前的套件（降版）時，神經模型的檢查照那一版的配置：附可攜 Python 的套件檢查它載入得了
// onnxruntime（不經系統的 python3），附原生 worker 的套件檢查 0c-neural。
func TestRuntimeCheckFollowsTheBundlesNeuralWorker(t *testing.T) {
	f := newFixture(t)
	f.release.Machine = machine()
	var ran [][]string
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		ran = append(ran, append([]string{name}, args...))
		return result{}, nil
	}
	lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	portable := filepath.Join(f.bundle, "neural/python/bin/python3")
	must(t, os.MkdirAll(filepath.Dir(portable), 0o755))
	must(t, os.WriteFile(portable, nil, 0o755))
	must(t, RuntimeCheck(f.bundle, f.release))
	want := []string{"env", "ORT_DISABLE_TELEMETRY=1", "ORT_RUNNING_UNIT_TESTS=1", portable, "-I", "-B", "-c", "import numpy, onnxruntime"}
	if !hasCall(ran, want) || hasCall(ran, []string{filepath.Join(f.bundle, "neural/0c-neural")}) {
		t.Fatalf("0.2.18 的套件：%q", ran)
	}
	ran = nil
	must(t, os.WriteFile(filepath.Join(f.bundle, "neural/0c-neural"), nil, 0o755))
	must(t, RuntimeCheck(f.bundle, f.release))
	if hasCall(ran, want) || !hasCall(ran, []string{filepath.Join(f.bundle, "neural/0c-neural"), "--model"}) {
		t.Fatalf("原生 worker 的套件：%q", ran)
	}
}

// 程式因缺函式庫起不來時（#455），安裝要在換掉舊版前停下，並說出缺哪一個。
func TestRuntimeCheckNamesTheMissingLibrary(t *testing.T) {
	f := newFixture(t)
	f.release.Machine = machine()
	lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		if name == "ldd" {
			return result{Stdout: "\tlibfoo.so.3 => not found\n\tlibc.so.6 => /usr/lib64/libc.so.6 (0x1)\n"}, nil
		}
		return result{Code: 127}, nil
	}
	err := RuntimeCheck(f.bundle, f.release)
	if err == nil || !strings.Contains(err.Error(), "缺少函式庫：libfoo.so.3") || !strings.Contains(err.Error(), "結束碼 127") {
		t.Fatalf("錯誤訊息：%v", err)
	}
}

// hasCall：ran 裡有以 prefix 開頭的命令。
func hasCall(ran [][]string, prefix []string) bool {
	for _, c := range ran {
		if len(c) >= len(prefix) && strings.Join(c[:len(prefix)], "\x00") == strings.Join(prefix, "\x00") {
			return true
		}
	}
	return false
}
