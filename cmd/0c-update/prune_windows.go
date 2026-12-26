//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
	"golang.org/x/sys/windows"
)

// pruneCreationFlags：沒有主控台（不繼承安裝精靈的主控台、不閃視窗）、自成行程群組（呼叫端的 Ctrl+C／關閉不連帶），
// 低優先順序。標準輸入輸出由 os/exec 接到 NUL，不繼承呼叫端的管線（安裝精靈的 nsExec 讀輸出到行程結束）。
const pruneCreationFlags = windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP | windows.BELOW_NORMAL_PRIORITY_CLASS

func pruneProcess(exe, base string, flags uint32) *exec.Cmd {
	cmd := exec.Command(exe, "prune")
	cmd.Dir = base // 不占住呼叫端的工作目錄（安裝程式的暫存目錄）
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
	return cmd
}

// spawnPrune 啟動背景清理，不等它結束。優先脫離呼叫端所在的 job（工作排程器、安裝程式結束時不帶走它），
// 不允許脫離時照常啟動。
func spawnPrune(exe string) error {
	var err error
	for _, flags := range []uint32{pruneCreationFlags | createBreakawayFromJob, pruneCreationFlags} {
		cmd := pruneProcess(exe, basePath(), flags)
		if err = cmd.Start(); err == nil {
			return cmd.Process.Release()
		}
	}
	return err
}

// receiptUpdater 是收據目前版本目錄裡的 0c-update。
func receiptUpdater(base string) string {
	if data := installedDataDir(base); data != "" {
		return filepath.Join(filepath.Dir(data), updaterName())
	}
	return ""
}

// keptUpdater 是解除安裝後還留著的 0c-update 裡最新的：核心更新過時用核心目錄的，否則用收據版本目錄的。
// 解除安裝會移除引擎指標，要在那之前呼叫。
func keptUpdater(base string) string {
	if dir, ok := enginedir.Dir(base); ok {
		if exe := filepath.Join(dir, updaterName()); regularFile(exe) {
			return exe
		}
	}
	return receiptUpdater(base)
}

// pruneExecutable：回復時用自己（在安裝目錄裡時），否則用收據目前版本目錄裡的 0c-update。
func pruneExecutable() string {
	self, _ := os.Executable()
	return pruneExecutableFor(self, basePath(), receiptUpdater(basePath()))
}

// pruneCommand 是背景清理行程（0c-update prune）：低 I/O 與記憶體優先順序，拿不到安裝鎖就放棄，交給下一次。
func pruneCommand() error {
	_ = windows.SetPriorityClass(windows.CurrentProcess(), windows.PROCESS_MODE_BACKGROUND_BEGIN)
	removeUninstalledBin(basePath(), time.Minute)
	return pruneOnce(basePath())
}

// removeUninstalledBin 移除解除安裝後留下的 bin\，等執行解除安裝的穩定副本（與還在跑的啟動器）結束，最多等 limit。
// 裡面的程式一直開著時（例如 AI 工具用著 0c-mcp.exe）就留著，重新安裝時會被取代。
func removeUninstalledBin(base string, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for wait := 200 * time.Millisecond; update.RemoveUninstalledBin(base) && time.Now().Before(deadline); wait = min(wait*2, 5*time.Second) {
		time.Sleep(wait)
	}
}

func pruneOnce(base string) error {
	err := update.PruneWindows(base)
	if errors.Is(err, update.ErrInstallLocked) {
		return nil
	}
	return err
}

// pruneInstallsNow：排程喚起時補做的清理（沒有東西可清時不拿鎖、幾乎不花時間）。
func pruneInstallsNow(base string) {
	if err := update.PruneWindows(base); err != nil && !errors.Is(err, update.ErrInstallLocked) {
		fmt.Fprintln(os.Stderr, product.ID+"-update: 清理舊版失敗：", err)
	}
}
