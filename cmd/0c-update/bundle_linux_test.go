//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoFile(t *testing.T, rel string) string {
	_, self, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(self), "..", "..", rel)
}

// 套件附的 install.py（scripts/install_package.py）帶薄殼標記；0.2.18 的完整安裝工具沒有。
func TestInstallPyShimIsRecognized(t *testing.T) {
	if !goInstaller(repoFile(t, "scripts/install_package.py")) {
		t.Fatal("套件的 install.py 沒有薄殼標記")
	}
	if goInstaller(repoFile(t, "internal/linuxinstall/testdata/install_0218.py")) {
		t.Fatal("0.2.18 的 install.py 被當成薄殼")
	}
	if goInstaller(filepath.Join(t.TempDir(), "missing.py")) {
		t.Fatal("沒有 install.py 被當成薄殼")
	}
}

// 新版套件由自己的 bin/0c-update 安裝；舊套件（完整的 Python 安裝工具）由這一支安裝，不需要 python3。
func TestBundleInstallerFollowsTheBundle(t *testing.T) {
	newer, older := t.TempDir(), t.TempDir()
	shim, err := os.ReadFile(repoFile(t, "scripts/install_package.py"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(newer, "install.py"), shim, 0o644)
	os.WriteFile(filepath.Join(older, "install.py"), []byte("def install(): pass\n"), 0o644)
	if got := bundleInstallerFor(newer); got != filepath.Join(newer, "bin/0c-update") {
		t.Fatalf("新版套件：%s", got)
	}
	if got := bundleInstallerFor(older); got != selfExe {
		t.Fatalf("舊套件：%s", got)
	}
	if got := rollbackArgs("/b", true); strings.Join(got, " ") != "rollback --backup /b --restore-user" {
		t.Fatalf("rollbackArgs：%v", got)
	}
}

// 回復與移除預設由這一支處理；已安裝的版本比這一支新、而且是 Go 安裝工具時才交給已安裝的 0c-update。
func TestInstalledInstallerPrefersTheNewerGoInstaller(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	base := filepath.Join(home, ".local/share/zuin")
	os.MkdirAll(filepath.Join(base, "tools"), 0o755)
	os.MkdirAll(filepath.Join(home, ".local/bin"), 0o755)
	installed := filepath.Join(home, ".local/bin/0c-update")
	os.WriteFile(installed, []byte("#!/bin/sh\n"), 0o755)
	shim, _ := os.ReadFile(repoFile(t, "scripts/install_package.py"))
	old := buildVersion
	t.Cleanup(func() { buildVersion = old })
	receipt := func(version string) {
		os.WriteFile(filepath.Join(base, "install-receipt.json"), []byte(`{"version": "`+version+`", "files": {}, "active": true}`), 0o644)
	}
	buildVersion = "0.2.19"
	os.WriteFile(filepath.Join(base, "tools/install.py"), shim, 0o644)
	for _, c := range []struct {
		version, want string
	}{{"0.2.18", selfExe}, {"0.2.19", selfExe}, {"0.2.20", installed}} {
		receipt(c.version)
		if got := installedInstaller(base); got != c.want {
			t.Fatalf("已安裝 %s：%s", c.version, got)
		}
	}
	// 已安裝的是舊的 Python 安裝工具（理論上不會比這一支新）：仍由這一支處理。
	os.WriteFile(filepath.Join(base, "tools/install.py"), []byte("def install(): pass\n"), 0o644)
	if got := installedInstaller(base); got != selfExe {
		t.Fatalf("Python 安裝工具：%s", got)
	}
	buildVersion = "dev"
	os.WriteFile(filepath.Join(base, "tools/install.py"), shim, 0o644)
	if got := installedInstaller(base); got != selfExe {
		t.Fatalf("開發版：%s", got)
	}
}

// 0.2.18 以前的更新器執行 python3 <套件>/install.py install（帶 ZC_UPDATER=1）、回復時執行
// python3 ~/.local/share/zuin/tools/install.py rollback --backup …：薄殼原樣轉給同一版的 0c-update bundle，
// 環境變數與結束碼不變。
func TestInstallPyShimForwardsToTheSameVersionUpdater(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("需要 python3")
	}
	shim, err := os.ReadFile(repoFile(t, "scripts/install_package.py"))
	if err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\necho \"$0 $* ZC_UPDATER=$ZC_UPDATER\"\nexit 3\n"
	root := t.TempDir()
	bundle := filepath.Join(root, "bundle")
	os.MkdirAll(filepath.Join(bundle, "bin"), 0o755)
	os.WriteFile(filepath.Join(bundle, "install.py"), shim, 0o644)
	os.WriteFile(filepath.Join(bundle, "bin/0c-update"), []byte(fake), 0o755)
	runShim := func(script string, args ...string) (string, int) {
		cmd := exec.Command(python, append([]string{script}, args...)...)
		cmd.Env = append(os.Environ(), "ZC_UPDATER=1")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(out), code
	}
	out, code := runShim(filepath.Join(bundle, "install.py"), "install")
	if want := filepath.Join(bundle, "bin/0c-update") + " bundle install --bundle " + bundle + " ZC_UPDATER=1\n"; out != want || code != 3 {
		t.Fatalf("套件的 install.py：%q（%d），預期 %q", out, code, want)
	}

	// 安裝後的 tools/install.py：轉給家目錄裡同一次安裝放的 0c-update，沒有時用穩定副本。
	home := filepath.Join(root, "home")
	tools := filepath.Join(home, ".local/share/zuin/tools")
	os.MkdirAll(tools, 0o755)
	os.WriteFile(filepath.Join(tools, "install.py"), shim, 0o644)
	stable := filepath.Join(home, ".local/share/zuin/bin/0c-update")
	os.MkdirAll(filepath.Dir(stable), 0o755)
	os.WriteFile(stable, []byte(fake), 0o700)
	out, code = runShim(filepath.Join(tools, "install.py"), "rollback", "--backup", "/b", "--restore-user")
	if !strings.HasPrefix(out, stable+" bundle rollback --bundle "+tools+" --backup /b --restore-user ") || code != 3 {
		t.Fatalf("沒有 ~/.local/bin/0c-update 時：%q（%d）", out, code)
	}
	local := filepath.Join(home, ".local/bin/0c-update")
	os.MkdirAll(filepath.Dir(local), 0o755)
	os.WriteFile(local, []byte(fake), 0o755)
	out, _ = runShim(filepath.Join(tools, "install.py"), "uninstall", "--home", home)
	if !strings.HasPrefix(out, local+" bundle uninstall --bundle "+tools+" --home "+home+" ") {
		t.Fatalf("tools/install.py：%q", out)
	}

	// 參數錯誤由 argparse 說明（結束碼 2），找不到 0c-update 時說明原因（結束碼 1）。
	if _, code = runShim(filepath.Join(bundle, "install.py"), "upgrade"); code != 2 {
		t.Fatalf("未知動作的結束碼 %d", code)
	}
	os.Remove(filepath.Join(bundle, "bin/0c-update"))
	out, code = runShim(filepath.Join(bundle, "install.py"), "check")
	if code != 1 || !strings.Contains(out, "安裝工具無法執行：找不到同一版的 0c-update") {
		t.Fatalf("沒有 0c-update：%q（%d）", out, code)
	}
}
