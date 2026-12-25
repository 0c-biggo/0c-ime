//go:build linux

package main

// 有系統登錄快取的發行版（Fedora 等由套件觸發 ibus write-cache --system）上，ibus-daemon 預設的
// --cache=auto 先載入系統快取，而且只核對快取當初看過的目錄（bus/ibusimpl.c、ibus_registry_check_modification），
// 沒過期就直接採用，完全不看 IBUS_COMPONENT_PATH：裝在使用者目錄的元件永遠列不出來，重新登入也一樣（#456）。
// 使用者快取也沒有用，它只在系統快取失效時才會讀。
//
// 桌面以 systemd 使用者服務啟動 ibus-daemon，所以用 drop-in 在原本的啟動指令加上 --cache=refresh；其餘參數照抄。

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/product"
)

const cacheDropInMark = "# " + product.ID + "-ibus："

var (
	// 測試換成暫存目錄。
	systemRegistryCache = "/var/cache/ibus/bus/registry"
	systemdUnitDirs     = []string{"/etc/systemd/user", "/usr/local/lib/systemd/user", "/usr/lib/systemd/user"}

	ibusUnits = []string{"org.freedesktop.IBus.session.GNOME.service", "org.freedesktop.IBus.session.generic.service"}
)

func cacheDropIn(home, unit string) string {
	return filepath.Join(home, ".config/systemd/user", unit+".d", product.ID+"-ibus.conf")
}

// refreshExecStart 從服務檔取出啟動指令並加上 --cache=refresh；看不懂（多行、多個、沒有 ibus-daemon）
// 或已經指定快取模式時回傳空字串，不改桌面的設定。
func refreshExecStart(unit string) string {
	found := ""
	for _, line := range strings.Split(unit, "\n") {
		if !strings.HasPrefix(line, "ExecStart=") {
			continue
		}
		if found != "" || strings.HasSuffix(line, "\\") {
			return ""
		}
		found = line
	}
	if !strings.Contains(found, "/ibus-daemon ") || strings.Contains(found, " --cache") || strings.Contains(found, " -t ") {
		return ""
	}
	return strings.Replace(found, "/ibus-daemon ", "/ibus-daemon --cache=refresh ", 1)
}

// syncCacheDropIns 讓使用者的 IBus 服務略過系統快取；on 為 false、或系統快取已不存在時移除。回報是否改了檔案。
func syncCacheDropIns(home string, on bool) (bool, error) {
	if _, err := os.Stat(systemRegistryCache); err != nil {
		on = false
	}
	changed := false
	for _, unit := range ibusUnits {
		path, exec := cacheDropIn(home, unit), ""
		for _, dir := range systemdUnitDirs {
			if b, err := os.ReadFile(filepath.Join(dir, unit)); err == nil {
				exec = refreshExecStart(string(b))
				break
			}
		}
		if on && exec != "" {
			wrote, err := writeFile(path, cacheDropInMark+"系統的 IBus 登錄快取不含使用者目錄的元件，啟動時重新讀取（"+product.ID+"-ibus unregister 會移除）。\n"+
				"[Service]\nExecStart=\n"+exec+"\n")
			if err != nil {
				return changed, err
			}
			changed = changed || wrote
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(b), cacheDropInMark) {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return changed, err
		}
		os.Remove(filepath.Dir(path)) // 還有別的 drop-in 時刪不掉，留著
		changed = true
	}
	if changed {
		// 沒有 systemd 使用者管理員時失敗：下次登入就會讀到。
		exec.Command("systemctl", "--user", "daemon-reload").Run()
	}
	return changed, nil
}
