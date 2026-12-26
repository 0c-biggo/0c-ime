//go:build darwin

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/settings"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 輸入法程式（0c.app）的交接，說明見 shell_handover_mac.go。
//
// 安裝或回復時若仍選著靈犀，與排程喚起（30 秒）及背景自動安裝一樣，只在使用者離開時
// （macUserAway）交接，同樣要沒有組字、停手 2 秒（解鎖時輸入密碼的按鍵不算組字，但也不在那一刻收掉）。
const (
	uiWaitInstall = 10 * time.Second
	uiWaitTask    = 60 * time.Second
	uiWaitAuto    = 30 * time.Second
	macQuiet      = 2 * time.Second
)

// handOverUI：每次排程喚起時補做交接。0.2.0 以前的更新器在背景安裝新版時不會結束舊的輸入法程式，
// 也不會替升級的人保留右 Shift（#167）；新的穩定副本下一次喚起時在這裡補上。交接只在使用者離開時做（#178）。
func handOverUI(wait time.Duration) {
	base := basePath()
	if keepRightShiftAfterUpgrade(base) {
		markSettingsApply(base)
	}
	if !macReloginRequired(base) {
		if current := currentShellExe(); current != "" && fileExists(current) {
			retireMacShells(current, wait, true)
		}
	}
	applyPendingSettings(base)
}

// stopUI（解除安裝）：結束這個帳號執行中的靈犀注音輸入法程式。
func stopUI(wait time.Duration) { retireMacShells("", wait, false) }

// restartRetiredUI：只有 Windows 要等穩定副本換新才帶起候選窗程式。
func restartRetiredUI() {}

// retireMacShells 請過期的輸入法程式在沒有組字、使用者停手之後結束；whenAway 時只在使用者離開時（背景交接）。
// current 不為空時，全部結束後以不搶前景的方式啟動 current 所在的 App。回傳結束了幾個，以及到期時仍在執行的。
func retireMacShells(current string, wait time.Duration, whenAway bool) (int, []uiProcess) {
	return retireShells(current, wait, macShellQuiet, func() bool { return whenAway || deferSelectedShell(current, inspectInputSource) })
}

// replaceOldShell 在加入 0.9.8 沒有的輸入法之前，把更新前就在執行的輸入法程式換成新版，回報舊的是不是還在。那一版不認得
// 新的種類，選了會打成倉頡。這時按的是設定視窗的按鈕，回到要打字的 App 就是焦點改變，會連上新版（#178），所以正選著
// 靈犀字根也換，也不等滑鼠停下；有組字時仍然不換。
func replaceOldShell() bool {
	current := currentShellExe()
	if current == "" || len(listMacShells(current)) == 0 {
		return false
	}
	if macReloginRequired(basePath()) {
		return true
	}
	idle := func() time.Duration {
		if macComposing() {
			return 0
		}
		return macQuiet
	}
	_, left := retireShells(current, uiExitWait, idle, func() bool { return false })
	return len(left) > 0
}

// retireShells：idle 是使用者停手多久，onlyAway 回報是不是只能在使用者離開時交接。
func retireShells(current string, wait time.Duration, idle func() time.Duration, onlyAway func() bool) (int, []uiProcess) {
	pending := func() []uiProcess { return listMacShells(current) }
	todo := pending()
	if len(todo) == 0 {
		return 0, nil
	}
	var relaunch func()
	if current != "" {
		app := filepath.Dir(filepath.Dir(filepath.Dir(current))) // <App>/Contents/MacOS/<執行檔>
		relaunch = func() { launchMacShell(app) }
	}
	// 已經沒有回應的舊輸入法程式（#393）：不等組字、停手或使用者離開——它收不到按鍵，組字也收不掉，SIGTERM 也不會結束。
	// 結束它，使用者不必登出就能換上新版；人在的時候也做，它在的每一刻按鍵都只會以英文字母進 App。
	retired := 0
	if _, ok := retireStuckMacShell(stuckShellHelper(current), func(p uiProcess) bool { return containsShell(todo, p) }); ok {
		retired = 1
		if todo = pending(); len(todo) == 0 {
			if relaunch != nil {
				relaunch()
			}
			return retired, nil
		}
	}
	whenAway := onlyAway()
	if whenAway && !userAway() {
		return retired, todo // 使用中：不交接，也不在這裡空等
	}
	c := macShellControl()
	c.idle, c.quiet = idle, macQuiet
	if whenAway {
		c = awayOnly(c, userAway)
	}
	n, left := handOverShells(c, pending, wait, relaunch)
	return retired + n, left
}

// stuckShellHelper 是交接時問輸入法程式有沒有回應用的 0c（見 stuckProbeApps）；測試替換成空字串（不問）。
var stuckShellHelper = func(current string) string { return probeHelper(stuckProbeApps(current)...) }

func containsShell(list []uiProcess, p uiProcess) bool {
	for _, q := range list {
		if q.PID == p.PID && q.Path == p.Path {
			return true
		}
	}
	return false
}

// listMacShells、macShellControl、userAway、launchMacShell 測試替換用：go test 不結束、不啟動這台機器上真的輸入法程式
// （isolate_darwin_test.go）。
var (
	listMacShells    = runningMacShells
	observeMacShells = runningMacShellsChecked
	macShellControl  = darwinShellControl
	userAway         = macUserAway
	launchMacShell   = openMacShell
)

// ioregTimeout：ioreg 平常幾十毫秒；卡住時當成查不到（人還在、沒停手），不讓交接或排程一直等下去。
const ioregTimeout = 5 * time.Second

// macUserAway：這個帳號的使用者離開了電腦（螢幕鎖定、螢幕保護程式、螢幕關閉，或切換到別的使用者），見 macConsoleAway。
func macUserAway() bool {
	ctx, cancel := context.WithTimeout(context.Background(), ioregTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-n", "Root", "-d1").Output()
	if err != nil {
		return false
	}
	return macConsoleAway(string(out), os.Getuid())
}

// openMacShell 以不搶前景的方式啟動新的輸入法程式（open -g）。系統本來也會在下一次需要時啟動它，
// 先啟動可以讓焦點一改變就連上新版，不必等到按鍵（那個按鍵會以英文字母交給 App）。
// 不加 -j（隱藏啟動）：隱藏啟動的 App 整個是隱藏狀態，候選窗排好版也不會上螢幕，空白鍵、↓ 叫不出選字窗（#194）。
// 0c.app 是背景程式、啟動時沒有視窗，不隱藏也不會顯示任何東西。
func openMacShell(app string) {
	// 與 LSRegisterURL 一樣經過 LaunchServices，桌面有沒回答的系統詢問時可能一直等（#353）：加上時限。
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/open", "-g", app)
	cmd.WaitDelay = 2 * time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, product.ID+"-update: 無法啟動新的輸入法程式（%s）：%v\n", strings.TrimSpace(string(out)), err)
	}
}

func darwinShellControl() uiControl {
	return uiControl{
		close:  terminateShell,
		exited: waitShellExit,
		sleep:  time.Sleep,
		now:    time.Now,
	}
}

// currentShellExe 是目前安裝的輸入法執行檔；沒有啟用中的安裝時為空。
func currentShellExe() string {
	r, err := readMacReceiptFile(receiptPath())
	if err != nil || r == nil || !r.Active {
		return ""
	}
	name := r.App
	if name == "" {
		name = update.LegacyMacApp // 0.1.0-dev.21 以前的收據
	}
	if name == "" {
		return ""
	}
	return update.MacShell(filepath.Join(paths().InputMethods, name))
}

// macShellRoots 是這個帳號自己的安裝位置：Input Methods 與備份目錄（.12 的備份目錄是連結，連實際位置一起算）。
func macShellRoots() []string {
	p := paths()
	backups := filepath.Join(p.Support, "backups")
	roots := []string{p.InputMethods, backups}
	if real, err := filepath.EvalSymlinks(backups); err == nil && real != backups {
		roots = append(roots, real)
	}
	return roots
}

func runningMacShells(current string) []uiProcess {
	list, _ := runningMacShellsChecked(current)
	return list
}

// 排程接管必須區分「沒有舊外殼」與「觀察失敗」，不能把 ps/lsof 失敗當成已退場。
func runningMacShellsChecked(current string) ([]uiProcess, error) {
	uid := strconv.Itoa(os.Getuid())
	// 先取參數再取執行檔：兩次之間才出現的程序沒有參數紀錄，一律不碰。
	argsOut, err := macShellOutput("/bin/ps", "-U", uid, "-o", "pid=,args=")
	if err != nil {
		return nil, err
	}
	commOut, err := macShellOutput("/bin/ps", "-U", uid, "-o", "pid=,comm=")
	if err != nil {
		return nil, err
	}
	var inode uint64
	if current != "" {
		info, err := os.Stat(current)
		if err != nil {
			return nil, err
		}
		inode = info.Sys().(*syscall.Stat_t).Ino
	}
	procs, args, roots := macShellProcesses(string(commOut)), psArgs(string(argsOut)), macShellRoots()
	for _, p := range procs {
		if _, known := args[p.PID]; !known && underAny(p.Exe, roots) {
			return nil, fmt.Errorf("外殼程序觀察中有變動")
		}
	}
	var observationError error
	list := retirableMacShells(procs, args, roots, current, func(pid string) (bool, error) {
		out, err := macShellOutput("/usr/sbin/lsof", "-a", "-p", pid, "-d", "txt", "-F", "fni")
		if err != nil {
			observationError = err
			return false, err
		}
		return mappedMacShell(string(out), current, inode), nil
	})
	return list, observationError
}

// 一次 status 最多等五秒；個別系統查詢設更短上限，未知時下次既有喚起再試。
func macShellOutput(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}

// psArgs 把 `ps -o pid=,args=` 的輸出整理成 PID → 完整命令列。
func psArgs(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		pid, rest, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if _, err := strconv.Atoi(pid); err == nil {
			m[pid] = strings.TrimSpace(rest)
		}
	}
	return m
}

// macShellQuiet：使用者多久沒有按鍵、移動滑鼠；任何一個引擎正在組字（或無法確認）時為 0。
// 組字狀態在引擎裡：輸入法程式畫的組字區與候選窗都來自引擎的快照。
func macShellQuiet() time.Duration {
	if macComposing() {
		return 0
	}
	if idle, ok := hidIdleTime(); ok {
		return idle
	}
	return 0
}

// macComposing：任何一個引擎正在組字，或無法確認。測試替換用。
var macComposing = func() bool {
	for _, dial := range macEngineDialers() {
		if _, err := macEngineIdle(dial); err != nil {
			return true
		}
	}
	return false
}

// terminateShell 送 SIGTERM。0.2.0 以前的 App 沒有處理，立即結束；之後的 App 等到沒有組字、停手才結束
// （platforms/macos/Sources/Retire.swift）。送出前再核對一次 PID 仍是同一個執行檔，避免 PID 被重用。
func terminateShell(p uiProcess) error {
	if processExe(p.PID) != p.Path {
		return fmt.Errorf("程序已結束")
	}
	return syscall.Kill(int(p.PID), syscall.SIGTERM)
}

func waitShellExit(p uiProcess, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		if err := syscall.Kill(int(p.PID), 0); errors.Is(err, syscall.ESRCH) || processExe(p.PID) != p.Path {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func processExe(pid uint32) string {
	out, err := macShellOutput("/bin/ps", "-p", strconv.FormatUint(uint64(pid), 10), "-o", "comm=")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// macLoginStamp 記下現在所在的登入工作階段（loginStamp）：取不到 ASID 時，再以 IOConsoleUsers 確認是不是根本沒有
// 圖形登入；ioreg 失敗或看不懂時不當成沒有。
func macLoginStamp(now time.Time) loginStamp {
	asid, _ := macAquaSession(context.Background())
	s := loginStamp{ASID: asid, At: now}
	if asid == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), ioregTimeout)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-n", "Root", "-d1").Output(); err == nil {
			has, known := macGUILogin(string(out), os.Getuid())
			s.Headless = known && !has
		}
	}
	return s
}

func markRelogin(base string) {
	_ = os.MkdirAll(filepath.Dir(reloginMarker(base)), 0o700)
	_ = os.WriteFile(reloginMarker(base), formatReloginMarker(macLoginStamp(time.Now())), 0o600)
}

// macReloginRequired 見 reloginRequired。
func macReloginRequired(base string) bool {
	current, _ := macAquaSession(context.Background())
	return reloginRequired(base, current, macBootTime())
}

func settingsFile(base string) string { return settings.Path(filepath.Join(base, "user.json")) }

// keepRightShift（#167）：升級的人保留右 Shift。只在設定檔沒有記下切換鍵時寫入，回報是否寫入。
func keepRightShift(base string) bool {
	wrote := false
	err := autoupdate.WithLock(base, "settings-write.lock", func() error {
		var err error
		wrote, err = settings.KeepToggleKey(settingsFile(base), settings.ToggleRight)
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, product.ID+"-update: 無法保留右 Shift 切換中英：", err)
	}
	if wrote {
		fmt.Println("保留原本的中英切換鍵：單按右 Shift（可在設定程式「中英切換」頁改成「不用 Shift」）。")
	}
	return wrote
}

// keepRightShiftAfterUpgrade 依收據與備份判斷剛完成的安裝是不是從右 Shift 還是預設的版本升級，是的話保留右 Shift。
// 每次安裝只判斷一次（記下收據的備份位置）：之後使用者把設定檔整個清掉，也不會再寫回來。
func keepRightShiftAfterUpgrade(base string) bool {
	r, err := readMacReceiptFile(receiptPath())
	if err != nil || r == nil || r.Previous == "" {
		return false
	}
	marker := filepath.Join(base, "update", "toggle-key-checked")
	if b, _ := os.ReadFile(marker); strings.TrimSpace(string(b)) == r.Previous {
		return false
	}
	wrote := macUpgradedFromRightShift(base) && keepRightShift(base)
	_ = os.MkdirAll(filepath.Dir(marker), 0o700)
	_ = os.WriteFile(marker, []byte(r.Previous+"\n"), 0o600)
	return wrote
}

// 事後補寫設定時，執行中的引擎是用舊設定啟動的：記下來，沒有組字時請它交接，下一個按鍵以新設定啟動。
func settingsApplyMarker(base string) string { return filepath.Join(base, "update", "settings-apply") }

func markSettingsApply(base string) {
	_ = os.MkdirAll(filepath.Dir(settingsApplyMarker(base)), 0o700)
	_ = os.WriteFile(settingsApplyMarker(base), nil, 0o600)
}

func applyPendingSettings(base string) {
	if !fileExists(settingsApplyMarker(base)) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, running, err := autoupdate.Health(dialEngine); err == nil && !running {
		os.Remove(settingsApplyMarker(base))
		return
	}
	if err := autoupdate.Drain(ctx, dialEngine, 15*time.Second); err != nil {
		return // 正在組字：下一次喚起再試
	}
	os.Remove(settingsApplyMarker(base))
	ensureEngineService(base)
}

// hidIdleTime 是使用者多久沒有按鍵或移動滑鼠（IOHIDSystem 的 HIDIdleTime）。
func hidIdleTime() (time.Duration, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), ioregTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ioreg", "-c", "IOHIDSystem", "-d", "4").Output()
	if err != nil {
		return 0, false
	}
	if m := hidIdle.FindSubmatch(out); m != nil {
		if ns, err := strconv.ParseInt(string(bytes.TrimSpace(m[1])), 10, 64); err == nil {
			return time.Duration(ns), true
		}
	}
	return 0, false
}

// shellPendingAfterInstall：舊的輸入法程式在安裝時（使用者自己安裝）或使用者離開時（背景）結束，不必重新登入；
// 只有要重新登入的情況（見 macReloginRequired）才算待生效，其餘由協調器以 ShellReady 核對。
func shellPendingAfterInstall() bool { return macReloginRequired(basePath()) }
