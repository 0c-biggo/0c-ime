//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/update"
)

// shellDiagnostics 回報 macOS 版本與正在執行的輸入法是哪一份 App、哪個版本，放進 status -json 與
// 設定程式匯出的狀態摘要。使用者不必開終端機，就看得出是否開到備份裡的舊外殼（#77）。
func shellDiagnostics() map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := map[string]any{}
	if v, err := exec.CommandContext(ctx, "/usr/bin/sw_vers", "-productVersion").Output(); err == nil {
		out["os_version"] = strings.TrimSpace(string(v))
	}
	// 已安裝的 App 被改動（例如使用者改過程式並重新簽章、防毒軟體動過檔案）時列出哪些檔案，更新照常進行（#83）。
	if changed, err := update.CheckMac(paths()); err != nil {
		out["app_check"] = err.Error()
	} else if changed != nil {
		out["app_check"] = changed.Error()
	}
	// #266：安全輸入開著時系統停用靈犀（選單變灰、打出英文）。匯出狀態摘要時記下有沒有開著，以及開啟當下的前景 App
	// （foreground_at_enable：系統記的是開啟時的前景 App，不一定是真正呼叫、還沒放掉的程式，只當線索）。
	if v, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-l", "-d", "1", "-w", "0", "-k", "IOConsoleUsers").Output(); err == nil {
		foreground := []map[string]any{}
		for _, pid := range secureInputPIDs(string(v)) {
			h := map[string]any{"pid": pid}
			if comm, err := exec.CommandContext(ctx, "/bin/ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output(); err == nil {
				h["app"] = strings.TrimSpace(string(comm))
			}
			foreground = append(foreground, h)
		}
		out["secure_input"] = map[string]any{"on": len(foreground) > 0, "foreground_at_enable": foreground}
	}
	// 外殼自己記的啟用、按鍵次數與最近喚醒時間（#266）、浮動組字（#84）：分辨按鍵有沒有進到輸入法。
	if stats := inputMethodStats(basePath()); stats != nil {
		out["input_method_stats"] = stats
	}
	// #351：最近一次安裝後的輸入來源自我檢查（查詢、重新登記、重啟 TextInputMenuAgent 各步的結果）。
	if c := loadInputSourceCheck(basePath()); c != nil {
		out["input_source_check"] = c
	}
	// #350：通知授權（輸入法程式記下的狀態、有沒有正式詢問過與回答）；被拒絕時更新只靠選單與設定程式提醒。
	if b, err := os.ReadFile(filepath.Join(basePath(), "notification-permission.json")); err == nil {
		var n map[string]any
		if json.Unmarshal(b, &n) == nil {
			out["notifications"] = n
		}
	}
	installed := filepath.Join(installedApp(), "Contents/MacOS/0c")
	var inode uint64
	if info, err := os.Stat(installed); err == nil {
		inode = info.Sys().(*syscall.Stat_t).Ino
	}
	ps, err := exec.CommandContext(ctx, "/bin/ps", "-U", strconv.Itoa(os.Getuid()), "-o", "pid=,comm=").Output()
	if err != nil {
		return out
	}
	processes := []map[string]any{}
	for _, proc := range macShellProcesses(string(ps)) {
		p := map[string]any{"app": proc.App, "version": bundleBuildVersion(ctx, proc.App)}
		if lsof, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", proc.PID, "-d", "txt", "-F", "fni").Output(); err == nil {
			p["installed_copy"] = mappedMacShell(string(lsof), installed, inode)
		}
		processes = append(processes, p)
	}
	out["input_method_processes"] = processes
	asid, _ := macAquaSession(ctx)
	if r, err := readMacReceiptFile(receiptPath()); err == nil && r != nil {
		ready, _ := macShellBoundary(receiptPath(), r.Version, asid, macBootTime())
		out["new_login_since_install"] = ready
		// #417：排程紀錄可能還是上一版。只在匯出時查當下狀態，沿用診斷的時限，
		// 不執行收據以外、已被改動或不認得 --inspect-input-source 的程式。
		if r.Active && r.App == update.MacApp && out["app_check"] == nil &&
			inspectInputSourceSupported(r.Version) && bundleBuildVersion(ctx, installedApp()) == r.Version {
			live := map[string]any{"version": r.Version}
			if h, err := inspectInputSourceContext(ctx, installed, installedApp()); err == nil {
				live["sources"] = h.Sources
			} else {
				live["error"] = "query_failed"
			}
			out["input_source_live"] = live
		}
	}
	// 安裝時沒啟用成功、還在等排程補做（或已停止補做）的輸入來源（#195）。
	if inputSourcePending(basePath()) {
		pending := map[string]any{}
		if r := loadInputSourceRetry(basePath()); r != nil {
			pending["failed_logins"], pending["stopped"], pending["error"] = r.Failed, r.stopped(), r.Error
		}
		out["input_source_pending"] = pending
	}
	return out
}

// bundleBuildVersion 讀 App 的完整版本：dev.59 起打包時寫入 ZCBuildVersion；更早的只有 CFBundleShortVersionString。
func bundleBuildVersion(ctx context.Context, app string) string {
	plist := filepath.Join(app, "Contents/Info.plist")
	for _, key := range []string{"ZCBuildVersion", "CFBundleVersion"} {
		if v, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", key, "raw", "-o", "-", plist).Output(); err == nil {
			if s := strings.TrimSpace(string(v)); s != "" {
				if key == "CFBundleVersion" {
					return "bundle " + s
				}
				return s
			}
		}
	}
	return ""
}
