//go:build !windows

package main

import (
	"bytes"
	"strings"
	"time"
)

// 卡住的輸入法程式（#393）：只讀文字與做決定的部分放在這裡，Linux 上也跑得到單元測試；查詢與結束程序在
// shell_stuck_darwin.go。
//
// 安裝前要等引擎沒有組字（#38）、交接要等輸入法程式沒有組字並停手（#170、#178），都是為了不在使用者打字中途把組字
// 弄丟。但輸入法程式的主執行緒卡住時（0.2.16 在系統背景項目服務卡住時卡在 SMAppService，#391），這兩個前提都不成立：
// App 收不到它的回覆，按鍵直接以英文字母進 App；卡住那一刻的組字留在引擎裡，使用者再也收不掉；處理 SIGTERM 的也是
// 主佇列，請它結束不會結束。原本的保護只會一直等，連能修好這個問題的新版也裝不上，要登出才解得開。
//
// 所以：只有確定輸入法程式已經沒有回應時才例外處理——以 App 送按鍵用的那一條 IMK 連線問它（0c --probe-input-method，
// platforms/macos/Sources/ShellProbe.swift），隔幾秒連續幾次都沒回；而且這個帳號只有它一個輸入法程式在跑。這時它
// 留在引擎裡的組字本來就收不回來了：先送 SIGTERM，等不到就 SIGKILL（同威注音安裝程式的做法），它和引擎的連線斷掉，
// 引擎收掉那個組字，安裝與交接照常進行；系統在下一次需要時啟動新版。
// 有一次回應、查不到（不在圖形工作階段、App 內附的 0c 太舊）、或有不只一個輸入法程式時都不處理，照舊等。

// shellProbe 是 0c --probe-input-method 的結果。
type shellProbe int

const (
	probeUnknown      shellProbe = iota // 沒辦法問（工具不支援、執行失敗、看不懂）
	probeResponsive                     // 有回應
	probeUnresponsive                   // 時限內沒有回覆
	probeNone                           // 沒有輸入法程式登記這個連線（或不在圖形工作階段，找不到）
)

// probeFlag 是 App 內附的 0c 判斷輸入法程式有沒有回應的參數；0c 的執行檔裡有這個字串才認得它（helperProbes）。
const probeFlag = "--probe-input-method"

const (
	// probeAttempts、probeGap：連續幾次、隔多久都沒有回應才算卡住。每次最多等 3 秒（ShellProbe.timeout），
	// 加上間隔約 15 秒；主執行緒偶爾的停頓（引擎冷啟動、IPC 逾時 1 秒）不會連續這麼久。
	probeAttempts = 3
	probeGap      = 3 * time.Second
	// strandedIdle：引擎多久沒收到按鍵，才把留在引擎裡的組字當成可能是卡住的輸入法程式留下的。
	strandedIdle = 15 * time.Second
	// stuckTermWait、stuckKillWait：送 SIGTERM、SIGKILL 之後各等多久。
	stuckTermWait = 3 * time.Second
	stuckKillWait = 3 * time.Second
	// strandedAllowance：安裝前檢查多給的時間，夠問完 probeAttempts 次（每次最多等 10 秒）、結束輸入法程式並等引擎收掉組字。
	// 只有真的卡住時才用得到；平常的檢查與交接照舊在 20 秒內完成。
	strandedAllowance = time.Minute
)

// parseShellProbe 讀 0c --probe-input-method 的輸出（第一行）。
func parseShellProbe(out string) shellProbe {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	switch strings.TrimSpace(line) {
	case "responsive":
		return probeResponsive
	case "unresponsive":
		return probeUnresponsive
	case "none":
		return probeNone
	}
	return probeUnknown
}

// helperProbes：這個 0c 執行檔認得 --probe-input-method。更早的 0c 不認得的參數會當成輸入法程式啟動，不能拿來問。
func helperProbes(binary []byte) bool { return bytes.Contains(binary, []byte(probeFlag)) }

// stuckControl 是處理卡住的輸入法程式用到的系統操作；測試以假的取代。
type stuckControl struct {
	probe  func() shellProbe
	term   func(uiProcess) error // SIGTERM（送出前核對 PID 仍是同一個執行檔）
	kill   func(uiProcess) error // SIGKILL（同上）
	exited func(uiProcess, time.Duration) bool
	sleep  func(time.Duration)
}

// shellUnresponsive：連續 probeAttempts 次都沒有回應。任何一次有回應、查不到或無法判斷就停下，回 false。
func shellUnresponsive(c stuckControl) bool {
	for i := 0; i < probeAttempts; i++ {
		if i > 0 {
			c.sleep(probeGap)
		}
		if c.probe() != probeUnresponsive {
			return false
		}
	}
	return true
}

// retireStuckShell 在 shells（這個帳號所有執行中的輸入法程式）只有一個、而且確定沒有回應時結束它：先 SIGTERM，
// 等不到再 SIGKILL。回傳結束的那一個與是否結束。
func retireStuckShell(c stuckControl, shells []uiProcess) (uiProcess, bool) {
	if len(shells) != 1 || !shellUnresponsive(c) {
		return uiProcess{}, false
	}
	p := shells[0]
	if c.term(p) == nil && c.exited(p, stuckTermWait) {
		return p, true
	}
	if c.kill(p) != nil {
		return p, c.exited(p, 0)
	}
	return p, c.exited(p, stuckKillWait)
}

// compositionStranded：引擎有組字、而且已經 strandedIdle 沒有收到按鍵——可能是卡住的輸入法程式留下的，值得問一次。
// 不知道引擎多久沒收到按鍵（太舊的引擎）時不算。
func compositionStranded(composing int, idle time.Duration, idleKnown bool) bool {
	return composing > 0 && idleKnown && idle >= strandedIdle
}
