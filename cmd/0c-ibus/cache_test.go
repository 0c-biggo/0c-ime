//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const gnomeExec = `ExecStart=sh -c 'exec /usr/bin/ibus-daemon --panel disable $([ "$XDG_SESSION_TYPE" = "x11" ] && echo "--xim")'`

func systemCache(t *testing.T, present bool) {
	t.Helper()
	dir, oldCache, oldDirs := t.TempDir(), systemRegistryCache, systemdUnitDirs
	systemRegistryCache, systemdUnitDirs = filepath.Join(dir, "registry"), []string{dir}
	t.Cleanup(func() { systemRegistryCache, systemdUnitDirs = oldCache, oldDirs })
	os.WriteFile(filepath.Join(dir, ibusUnits[0]), []byte("[Service]\nType=dbus\n# ExecStart=old\n"+gnomeExec+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ibusUnits[1]), []byte("[Service]\nExecStart=sh -c 'exec /usr/bin/ibus-daemon $IBUS_DAEMON_ARGS'\n"), 0o644)
	if present {
		os.WriteFile(systemRegistryCache, []byte("IBus"), 0o644)
	}
}

// #456：Fedora 的系統登錄快取讓 ibus-daemon 不看使用者目錄；登錄時要讓服務重新讀取元件，移除時還原。
func TestRegisterBypassesSystemCache(t *testing.T) {
	home, log := fakeDesktop(t)
	systemCache(t, true)
	if err := register(nil); err != nil {
		t.Fatal(err)
	}
	gnome := setting(t, home, strings.TrimPrefix(cacheDropIn("", ibusUnits[0]), "/"))
	if want := "[Service]\nExecStart=\n" + strings.Replace(gnomeExec, "ibus-daemon ", "ibus-daemon --cache=refresh ", 1) + "\n"; !strings.HasSuffix(gnome, want) {
		t.Errorf("GNOME 服務設定 = %q", gnome)
	}
	if b, _ := os.ReadFile(cacheDropIn(home, ibusUnits[1])); !strings.Contains(string(b), "ibus-daemon --cache=refresh $IBUS_DAEMON_ARGS'") {
		t.Errorf("一般服務設定 = %q", b)
	}
	if got := calls(t, log); !strings.Contains(got, "systemctl --user daemon-reload\n") {
		t.Errorf("沒有重新載入 systemd 設定：\n%s", got)
	}
	if err := register(nil); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, log); strings.Contains(got, "daemon-reload") || strings.Contains(got, "gsettings set") {
		t.Errorf("沒有變更時不該重做：\n%s", got)
	}
	// 別人的 drop-in 不能動。
	other := filepath.Join(filepath.Dir(cacheDropIn(home, ibusUnits[0])), "user.conf")
	os.WriteFile(other, []byte("[Service]\n"), 0o644)
	if err := unregister(); err != nil {
		t.Fatal(err)
	}
	for _, unit := range ibusUnits {
		if _, err := os.Stat(cacheDropIn(home, unit)); !os.IsNotExist(err) {
			t.Errorf("%s 的設定沒有移除", unit)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("移除了使用者自己的設定")
	}
	if _, err := os.Stat(filepath.Dir(cacheDropIn(home, ibusUnits[1]))); !os.IsNotExist(err) {
		t.Error("空目錄沒有移除")
	}
}

func TestNoDropInWithoutSystemCache(t *testing.T) {
	home, _ := fakeDesktop(t)
	systemCache(t, false)
	if err := register(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cacheDropIn(home, ibusUnits[0])); !os.IsNotExist(err) {
		t.Error("沒有系統快取（Ubuntu）時不該改 IBus 服務")
	}
}

// 從 0.9.6 以前更新：已登錄但沒有 drop-in，更新器呼叫的 toolkits 要補上，不重啟 IBus。
func TestToolkitsAddsDropInAfterUpdate(t *testing.T) {
	home, log := fakeDesktop(t)
	systemCache(t, false)
	if err := register(nil); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(systemRegistryCache, []byte("IBus"), 0o644)
	calls(t, log)
	if err := syncRegisteredToolkits(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cacheDropIn(home, ibusUnits[0])); err != nil {
		t.Error(err)
	}
	if got := calls(t, log); strings.Contains(got, "restart") || strings.Contains(got, "gsettings set") {
		t.Errorf("更新時不該重啟 IBus 或改輸入來源：\n%s", got)
	}
}

func TestRefreshExecStartLeavesUnknownUnitsAlone(t *testing.T) {
	for _, unit := range []string{
		"", "[Service]\nExecStart=/usr/bin/other\n",
		"ExecStart=/usr/bin/ibus-daemon --cache=none --xim\n", "ExecStart=/usr/bin/ibus-daemon -t none --xim\n",
		"ExecStart=/usr/bin/ibus-daemon \\\n  --xim\n", "ExecStart=/usr/bin/ibus-daemon --xim\nExecStart=/usr/bin/ibus-daemon --xim\n",
	} {
		if got := refreshExecStart(unit); got != "" {
			t.Errorf("%q → %q", unit, got)
		}
	}
}
