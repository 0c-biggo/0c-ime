//go:build darwin

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 卡住的輸入法程式（#393）的系統操作；判斷規則與說明見 shell_stuck_mac.go。

// probeMacShell 以 helper（App 內附、認得 --probe-input-method 的 0c）問輸入法程式有沒有回應；測試替換。
var probeMacShell = func(helper string) shellProbe {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, probeFlag)
	cmd.WaitDelay = 2 * time.Second
	out, _ := cmd.Output() // 沒有回應時結束碼是 1，以輸出為準
	if ctx.Err() != nil {
		return probeUnknown
	}
	return parseShellProbe(string(out))
}

// probeHelper 回傳 apps 裡第一個認得 --probe-input-method 的 0c；都沒有時為空字串（不問、不處理）。
func probeHelper(apps ...string) string {
	for _, app := range apps {
		if app == "" {
			continue
		}
		exe := update.MacShell(app)
		if b, err := os.ReadFile(exe); err == nil && helperProbes(b) {
			return exe
		}
	}
	return ""
}

func macStuckControl(helper string) stuckControl {
	return stuckControl{
		probe:  func() shellProbe { return probeMacShell(helper) },
		term:   terminateShell,
		kill:   killShell,
		exited: waitShellExit,
		sleep:  time.Sleep,
	}
}

// killShell 送 SIGKILL；送出前核對 PID 仍是同一個執行檔，避免 PID 被重用。
func killShell(p uiProcess) error {
	if processExe(p.PID) != p.Path {
		return fmt.Errorf("程序已結束")
	}
	return syscall.Kill(int(p.PID), syscall.SIGKILL)
}

// retireStuckMacShell：這個帳號唯一一個執行中的輸入法程式已經沒有回應時結束它（retireStuckShell）。eligible 限定可以
// 結束哪一個（交接只處理過期的那一份）；helper 為空時不處理。
func retireStuckMacShell(helper string, eligible func(uiProcess) bool) (uiProcess, bool) {
	if helper == "" {
		return uiProcess{}, false
	}
	shells := listMacShells("")
	if len(shells) != 1 || !eligible(shells[0]) {
		return uiProcess{}, false
	}
	p, ok := retireStuckShell(macStuckControl(helper), shells)
	if ok {
		fmt.Println(product.Name + "的輸入法程式沒有回應（按鍵已經無法送到它），已將它結束；下一次切換到" + product.Methods + "或開始打字時會重新啟動。")
	} else if p.PID != 0 {
		fmt.Fprintf(os.Stderr, product.ID+"-update: 輸入法程式（PID %d）沒有回應，也無法結束\n", p.PID)
	}
	return p, ok
}

// releaseStrandedComposition 給 prepareMacInstall：引擎有組字、很久沒收到按鍵，而唯一的輸入法程式已經沒有回應時，
// 結束它並等引擎收掉它留下的組字（連線斷開時引擎關閉它的 session）。app 是要安裝的套件裡的 0c.app。
func releaseStrandedComposition(app string) func(autoupdate.Dialer) bool {
	return func(dial autoupdate.Dialer) bool {
		e, running, err := macEngineStatus(dial)
		if err != nil || !running || !compositionStranded(e.Composing, e.Idle, e.IdleKnown) {
			return false
		}
		if !retireStrandedShell(app) {
			return false
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			if e, running, err := macEngineStatus(dial); err == nil && (!running || e.Composing == 0) {
				fmt.Println("它留下的未完成組字已無法保留，繼續安裝。")
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}

// retireStrandedShell 結束留下組字、已經沒有回應的輸入法程式（測試替換）。
var retireStrandedShell = func(app string) bool {
	_, ok := retireStuckMacShell(probeHelper(app), func(uiProcess) bool { return true })
	return ok
}

// stuckProbeApps 是交接時拿來問的 App：目前安裝的、current 所在的（安裝後的新版），以及解除安裝或回復時剛移入備份的。
func stuckProbeApps(current string) []string {
	apps := []string{installedApp()}
	if current != "" {
		apps = append(apps, filepath.Dir(filepath.Dir(filepath.Dir(current))))
	}
	if target, err := update.MacRollbackTarget(paths()); err == nil {
		apps = append(apps, target)
	}
	return apps
}
