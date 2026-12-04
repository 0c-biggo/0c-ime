//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/updatew"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// shellDiagnostics 回報輸入法註冊實際指向哪裡，與這個帳號的安裝收據並列，放進 status -json -diagnostics
// 與設定程式匯出的狀態摘要。註冊與收據不一致時（#82），不必請使用者自己查登錄。
// 另附 tsf.log 整理出的最近用過的程式與判定（tsf_log.apps，#257）。
func shellDiagnostics() map[string]any {
	out := map[string]any{}
	read := func(root registry.Key, path string) string {
		key, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
		if err != nil {
			return ""
		}
		defer key.Close()
		v, _, _ := key.GetStringValue("")
		return v
	}
	out["registered_dll"] = read(registry.CLASSES_ROOT, clsid)                          // 實際生效（HKCU 優先於 HKLM）
	out["registered_dll_x86"], _ = registeredIn(registry.WOW64_32KEY)                   // 32 位元應用程式載入的那份（#112）
	out["registered_dll_user"] = read(registry.CURRENT_USER, `Software\Classes\`+clsid) // 只屬於這個帳號的註冊
	if b, err := os.ReadFile(receiptPath()); err == nil {
		var r struct {
			Version   string `json:"version"`
			Directory string `json:"directory"`
			Active    bool   `json:"active"`
		}
		if json.Unmarshal(b, &r) == nil {
			out["receipt"] = map[string]any{"version": r.Version, "directory": filepath.ToSlash(r.Directory), "active": r.Active}
		}
	}
	out["install_base"] = basePath()
	// 背景更新啟動器的退回紀錄：新版 0c-update 連續異常而改用上一版時，從這裡看得到原因與時間。
	if s, err := updatew.Load(basePath()); err == nil && (s.Stable != "" || len(s.Events) > 0) {
		out["updater_launcher"] = s
	}
	// 最近用過輸入法的程式與輸入法在各程式的判定（#257）：只有程式檔名、時間與判定種類，不含輸入內容。
	if apps := tsfAppsFromFile(filepath.Join(basePath(), "tsf.log"), time.Now(), processStillRunning); apps != nil {
		out["tsf_log"] = apps
	}
	return out
}

// processStillRunning：tsf.log 在 at 記下舊 DLL 的行程 pid 是否還在跑（#392）。行程不在、已結束、在那之後才建立
// （pid 被重複使用）或執行檔不是 exe 都算不在；權限不足查不到時當成還在。只用 PROCESS_QUERY_LIMITED_INFORMATION，
// 不讀其他行程的記憶體。
func processStillRunning(pid int, exe string, at time.Time) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) == nil && code != uint32(windows.STATUS_PENDING) {
		return false // STILL_ACTIVE（259）＝STATUS_PENDING
	}
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil &&
		time.Unix(0, created.Nanoseconds()).After(at.Add(time.Second)) {
		return false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) == nil {
		return strings.EqualFold(baseName(windows.UTF16ToString(buf[:size])), exe)
	}
	return true
}
