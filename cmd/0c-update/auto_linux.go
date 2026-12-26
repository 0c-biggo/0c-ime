//go:build !windows && !darwin

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/installs"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/godbus/dbus/v5"
)

func runtimeDir() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return dir
	}
	return os.TempDir()
}

func dialEngine(timeout time.Duration) (net.Conn, error) {
	return net.DialTimeout("unix", filepath.Join(runtimeDir(), product.LinuxRuntime), timeout)
}

func coreLayout() (autoupdate.CoreLayout, bool) {
	return autoupdate.CoreLayout{Server: "bin/" + product.ID + "-server", Update: "bin/" + product.ID + "-update", Settings: "bin/" + product.ID + "-settings"}, true
}

// Linux 自動完整安裝使用組字保護、引擎交接與 Fcitx5 重載，不需要登出。
func shellUnattended() bool { return true }

// deferShell 回報這位使用者的 Fcitx5 或引擎是否在執行。
func deferShell() bool {
	entries, _ := os.ReadDir("/proc")
	uid := os.Getuid()
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		var st syscall.Stat_t
		if syscall.Stat(filepath.Join("/proc", e.Name()), &st) != nil || int(st.Uid) != uid {
			continue
		}
		comm, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if name := strings.TrimSpace(string(comm)); name == "fcitx5" || slices.Contains(product.LinuxServers, name) {
			return true
		}
	}
	return false
}
func elevatedOK() bool { return true }
func relaunchElevated([]string) error {
	return fmt.Errorf("不需要提權")
}

// startEngine 以穩定入口啟動引擎；它依 engine.json 轉交到目前的版本目錄。引擎依共用規則找（internal/installs，#181）：
// 官網安裝的 ~/.local/bin/0c-server（不帶參數，與以前相同），沒有時是系統安裝的 libexec/0c/0c-server -data <系統字典>。
//
// 優先請 systemd user manager 以暫時性 service 啟動（#141）：行程由 manager 產生，不繼承呼叫者——
// 自動更新排程 0c-update.service 的 Nice=10 與 idle I/O 類別；直接啟動的引擎會帶著這兩個設定
// 服務到登出，一般使用者也調不回來。新引擎也不留在 0c-update.service 的 cgroup 裡，登出時由
// manager 以 SIGTERM 正常結束（先存檔）。不能用 systemd-run --scope：scope 的行程由呼叫者產生，
// 照樣繼承。沒有 systemd、沒有 user bus（ssh、su、容器）或單元建立失敗時退回直接啟動。
func startEngine(string) error {
	server, args := installs.Default().Server()
	if _, err := os.Stat(server); err == nil {
		err = startEngineUnit(server, args...)
		if err == nil {
			return nil
		}
		fmt.Fprintln(os.Stderr, product.ID+"-update: 改為直接啟動引擎：", err)
	}
	return spawnEngineDirect(server, args...)
}

// 測試替換用。
var (
	lookSystemdRun = func() (string, error) { return exec.LookPath("systemd-run") }
	runSystemdRun  = func(ctx context.Context, path string, args []string) ([]byte, error) {
		return exec.CommandContext(ctx, path, args...).CombinedOutput()
	}
	spawnEngineDirect = spawnEngine
)

func startEngineUnit(server string, args ...string) error {
	path, err := lookSystemdRun()
	if err != nil {
		return err
	}
	// systemd-run 等到 manager 產生行程就返回（Type=simple）；manager 卡住時不能拖住交接。
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := runSystemdRun(ctx, path, engineUnitArgs(server, time.Now(), os.Getenv, args...)); err != nil {
		return fmt.Errorf("systemd-run：%s (%w)", bytes.TrimSpace(out), err)
	}
	return nil
}

// engineUnitArgs 產生 systemd-run 的參數。單元名稱每次不同：被交接的舊引擎可能還在存檔，
// 它所在的單元還沒卸載，同名會被拒絕；--collect 讓異常結束的單元也自動卸載，不留 failed 紀錄
// 佔住名稱。manager 不傳呼叫者的環境，只帶引擎會讀的 HOME（個人資料與 engine.json）與
// XDG_RUNTIME_DIR（socket），確保與等候交接的 dialEngine 同一個位置。不指定 Nice、
// IOSchedulingClass：沿用 manager 的一般優先權（使用者也無權調低 nice 值，指定 0 反而可能失敗）。
func engineUnitArgs(server string, now time.Time, getenv func(string) string, serverArgs ...string) []string {
	args := []string{"--user", "--collect", "--quiet",
		"--unit=" + product.ID + "-server-" + strconv.FormatInt(now.UnixNano(), 10),
		"--description=" + product.Name + "引擎"}
	for _, k := range []string{"HOME", "XDG_RUNTIME_DIR"} {
		if v := getenv(k); v != "" {
			args = append(args, "--setenv="+k+"="+v)
		}
	}
	return append(append(args, "--", server), serverArgs...)
}

// spawnEngine 直接啟動引擎。新行程自成一個 session，排程服務結束時不會被一併停止
// （0c-update.service 設 KillMode=process），但會繼承呼叫者的優先權與 cgroup。
func spawnEngine(server string, args ...string) error {
	cmd := exec.Command(server, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, devnull, devnull
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func gdbus(args ...string) (string, error) {
	out, err := exec.Command("gdbus", append([]string{"call"}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// conditions：GNOME 以 Mutter IdleMonitor 取得閒置時間；電池讀 /sys。
func conditions() autoupdate.Conditions {
	var c autoupdate.Conditions
	if out, err := gdbus("--session", "--dest", "org.gnome.Mutter.IdleMonitor", "--object-path", "/org/gnome/Mutter/IdleMonitor/Core",
		"--method", "org.gnome.Mutter.IdleMonitor.GetIdletime"); err == nil {
		// (uint64 12345,)
		f := strings.Fields(strings.Trim(out, "(),"))
		if ms, err := strconv.ParseUint(strings.TrimSuffix(f[len(f)-1], ","), 10, 64); err == nil {
			c.Idle, c.IdleKnown = time.Duration(ms)*time.Millisecond, true
		}
	}
	readPower(&c, "/sys/class/power_supply")
	if !c.IdleKnown {
		if conn, err := dbus.ConnectSessionBus(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			if s, err := guardStatus(ctx, conn); err == nil {
				c.Idle = time.Duration(s.Idle) * time.Second
				c.IdleKnown = true
			}
			cancel()
			conn.Close()
		}
	}
	return c
}

// readPower 讀電腦本身的電池與電源。無線滑鼠、鍵盤等周邊的電池標為 scope=Device，
// 不供電給電腦，不列入判斷。
func readPower(c *autoupdate.Conditions, root string) {
	supplies, _ := filepath.Glob(filepath.Join(root, "*"))
	for _, s := range supplies {
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(s, name))
			return strings.TrimSpace(string(b))
		}
		if read("scope") == "Device" {
			continue
		}
		switch read("type") {
		case "Battery":
			if n, err := strconv.Atoi(read("capacity")); err == nil {
				c.Battery, c.BatteryKnown = n, true
			}
			if st := read("status"); st == "Charging" || st == "Full" {
				c.Charging = true
			}
		case "Mains":
			if read("online") == "1" {
				c.Charging = true
			}
		}
	}
}

const (
	notifyName = "org.freedesktop.Notifications"
	notifyPath = "/org/freedesktop/Notifications"
)

// 通知直接走 D-Bus：按鈕的 ActionInvoked 只單播給送出通知的那條連線，所以送出與等待要用同一條連線
// （notify-send 部分版本也會誤判通知服務不支援按鈕）。
func notifyBus() (*dbus.Conn, dbus.BusObject, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, nil, err
	}
	return conn, conn.Object(notifyName, notifyPath), nil
}

func sendNotice(obj dbus.BusObject, n autoupdate.Notice, actions []string) (uint32, error) {
	var id uint32
	expire := int32(-1) // 通知服務預設
	if len(actions) > 0 {
		expire = 0 // 需要使用者確認的通知不自行消失，直到按下或關閉
	}
	err := obj.Call(notifyName+".Notify", 0, product.Name, uint32(0), "input-keyboard", n.Title, n.Body,
		actions, map[string]dbus.Variant{}, expire).Store(&id)
	return id, err
}

func supportsActions(obj dbus.BusObject) bool {
	var caps []string
	if obj.Call(notifyName+".GetCapabilities", 0).Store(&caps) != nil {
		return false
	}
	for _, c := range caps {
		if c == "actions" {
			return true
		}
	}
	return false
}

func notify(n autoupdate.Notice) error {
	conn, obj, err := notifyBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	if n.Action == "" || !supportsActions(obj) {
		_, err = sendNotice(obj, n, nil)
		return err
	}
	// 有按鈕的通知要等使用者回應：交給獨立的 notify-action 行程（自成 session，不隨排程服務結束）。
	self, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"notify-action", "-title", n.Title, "-body", n.Body, "-action", n.Action}
	if n.TargetVersion != "" {
		args = append(args, "-target", n.TargetVersion, "-target-sha256", n.TargetSHA256)
	}
	cmd := exec.Command(self, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return startNoticeHelper(cmd, 15*time.Second)
}

// notifyWithAction 顯示有「立即安裝（手動更新是立即下載）／稍後」按鈕的通知，等到使用者按下（回傳動作名稱）、
// 關閉通知或逾時（回傳空字串）。
func notifyWithAction(ctx context.Context, n autoupdate.Notice) (string, error) {
	return noticeWithActions(ctx, n, []string{n.Action, noticeButtonLabel(n.Action), "later", "稍後 1 小時"})
}

// noticeWithActions 顯示帶按鈕的通知（actions 是 D-Bus 的「動作代碼, 按鈕文字」成對清單），等使用者按下
// （回傳動作代碼）、關閉通知或逾時（回傳空字串）。ZC_NOTIFY_ACK_FD=3 時在通知服務接受後回報父行程。
func noticeWithActions(ctx context.Context, n autoupdate.Notice, actions []string) (string, error) {
	conn, obj, err := notifyBus()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err = conn.AddMatchSignal(dbus.WithMatchInterface(notifyName), dbus.WithMatchObjectPath(notifyPath)); err != nil {
		return "", err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	id, err := sendNotice(obj, n, actions)
	if err != nil {
		return "", err
	}
	// The parent may record success only after the notification service accepts it.
	if os.Getenv("ZC_NOTIFY_ACK_FD") == "3" {
		ack := os.NewFile(3, "notification-delivery")
		if ack == nil {
			return "", fmt.Errorf("通知回報管道不存在")
		}
		_, ackErr := ack.Write([]byte("ready\n"))
		ack.Close()
		if ackErr != nil {
			obj.Call(notifyName+".CloseNotification", 0, id)
			return "", ackErr
		}
	}

	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case sig, ok := <-signals:
			if !ok {
				return "", fmt.Errorf("通知服務連線中斷")
			}
			if len(sig.Body) < 2 {
				continue
			}
			if got, _ := sig.Body[0].(uint32); got != id {
				continue
			}
			switch sig.Name {
			case notifyName + ".ActionInvoked":
				action, _ := sig.Body[1].(string)
				return action, nil
			case notifyName + ".NotificationClosed":
				return "", nil
			}
		}
	}
}

const unitName = product.ID + "-update"

func unitDir() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "systemd/user")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config/systemd/user")
}

// installSchedule 建立 systemd user timer：登入後 5 分鐘起每 15 分鐘喚起一次；是否該查詢由協調器依
// 狀態決定（約 6 小時一次），其餘喚起只推進已下載的更新或確認生效。
func installSchedule(base string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	stable := stableUpdater(base)
	// 換穩定副本前先自我測試（#293）；沒通過時保留原本的，排程照樣指著它。
	if err = adoptStableUpdater(self, buildVersion, base); err != nil && !errors.Is(err, errNotQualified) && !errors.Is(err, errStableNewer) {
		return err
	}
	service := fmt.Sprintf(`[Unit]
Description=`+product.Name+`自動更新
After=network-online.target

[Service]
Type=oneshot
ExecStart=%s auto
# 交接後啟動的新引擎要留下來服務，不隨本服務結束。
KillMode=process
Nice=10
IOSchedulingClass=idle
TimeoutStartSec=30min
`, systemdQuote(stable))
	timer := fmt.Sprintf(`[Unit]
Description=`+product.Name+`自動更新排程

[Timer]
OnStartupSec=5min
OnUnitActiveSec=%ds
AccuracySec=10s

[Install]
WantedBy=timers.target
`, int(scheduleEvery(base).Seconds()))
	// 登入單元：使用者管理員啟動（登入）時、圖形工作階段之前，完成排定的外殼更新。
	login := fmt.Sprintf(`[Unit]
Description=`+product.Name+`登入時完成排定的更新
Before=graphical-session-pre.target xdg-desktop-autostart.target

[Service]
Type=oneshot
ExecStart=%s auto -login
TimeoutStartSec=5min

[Install]
WantedBy=default.target
`, systemdQuote(stable))
	dir := unitDir()
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, unitName+"-login.service"), []byte(login), 0o600); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, unitName+".service"), []byte(service), 0o600); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, unitName+".timer"), []byte(timer), 0o600); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", unitName + ".timer"}, {"enable", unitName + "-login.service"}} {
		if out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl --user %s：%s (%w)", strings.Join(args, " "), bytes.TrimSpace(out), err)
		}
	}
	fmt.Println("已建立自動更新排程（systemd user timer " + product.ID + "-update.timer）")
	return nil
}

func systemdQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s) + `"`
}

func removeSchedule() error {
	exec.Command("systemctl", "--user", "disable", "--now", unitName+".timer").Run()
	exec.Command("systemctl", "--user", "disable", unitName+"-login.service").Run()
	dir := unitDir()
	os.Remove(filepath.Join(dir, unitName+"-login.service"))
	os.Remove(filepath.Join(dir, unitName+".timer"))
	os.Remove(filepath.Join(dir, unitName+".service"))
	exec.Command("systemctl", "--user", "daemon-reload").Run()
	fmt.Println("已移除自動更新排程")
	return nil
}

func scheduleStatus() string {
	out, err := exec.Command("systemctl", "--user", "is-active", unitName+".timer").Output()
	state := strings.TrimSpace(string(out))
	if err != nil && state == "" {
		state = "未建立"
	}
	return "排程：" + state
}

// fcitxRunning 回報這位使用者的 Fcitx5 是否在執行（執行中會在結束時寫回 profile，不能直接改）。
func fcitxRunning() bool { return processRunning("fcitx5") }

// inputFramework 決定首次安裝把靈犀注音設定到哪個輸入法框架：已經在用 Fcitx5 的維持 Fcitx5；
// 目前桌面跑的是 IBus（Ubuntu／GNOME 預設）且套件帶有 IBus 外殼時用 IBus；都沒在跑時看裝了哪一個。
func inputFramework() string {
	ibusShell := false
	if _, err := os.Stat(ibusShellProgram()); err == nil {
		ibusShell = true
	}
	_, err := exec.LookPath("fcitx5")
	fcitxInstalled := err == nil
	switch {
	// 以前用過 Fcitx5 的紀錄（profile、環境變數）只在 Fcitx5 還裝著時才算數。
	case fcitxRunning(), fcitxInstalled && (fcitxHasOurs() || os.Getenv("GTK_IM_MODULE") == "fcitx"):
		return "fcitx"
	case ibusShell && (processRunning("ibus-daemon") || os.Getenv("GTK_IM_MODULE") == "ibus"):
		return frontendIBus
	}
	if fcitxInstalled {
		return "fcitx"
	}
	if _, err := exec.LookPath("ibus-daemon"); err == nil && ibusShell {
		return frontendIBus
	}
	return ""
}

// fcitxHasOurs：這位使用者的 Fcitx5 輸入法清單已有靈犀注音（之前就以 Fcitx5 使用）。
func fcitxHasOurs() bool {
	b, err := os.ReadFile(fcitxProfilePath())
	if err != nil {
		return false
	}
	return slices.ContainsFunc(product.InputMethods, func(m product.InputMethod) bool {
		return regexp.MustCompile(`(?m)^\s*Name=` + m.Fcitx + `\s*$`).Match(b)
	})
}

// fcitxProfilePath 是這位使用者的 Fcitx5 輸入法清單。
func fcitxProfilePath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "fcitx5/profile")
	}
	return homePath(".config/fcitx5/profile")
}

func processRunning(name string) bool {
	pids, err := inputProcesses(name)
	return err == nil && len(pids) > 0
}

// setupInputMethod 在首次安裝後設定輸入法框架並告訴使用者下一步：IBus 立即登錄，不必登出；
// Fcitx5 把靈犀注音加入輸入法清單（Fcitx5 執行中時改在下次登入、桌面啟動前加入）。
func setupInputMethod(base string) error {
	if product.Zigen {
		return setupByChoice()
	}
	switch inputFramework() {
	case frontendIBus:
		return setupIBus()
	case "":
		fmt.Println("\n系統尚未安裝 Fcitx5 輸入法框架。請執行下列指令（需要系統管理員密碼），再登出並重新登入：")
		fmt.Println("  " + fcitxInstallHint())
		return markProfileAtLogin(base)
	}
	// 執行中的 Fcitx5 已載入外殼（install.py 請它載入新 addon）時直接加進目前的群組，不必登出（#93）。
	live := false
	if fcitxRunning() {
		if live = shellLoaded(fcitxShellLib) && addInputMethodLive() == nil; !live {
			if err := markProfileAtLogin(base); err != nil {
				return err
			}
		}
	} else if err := addInputMethod(); err != nil {
		return err
	}
	if im := os.Getenv("GTK_IM_MODULE"); im != "" && im != "fcitx" {
		fmt.Printf("\n目前的輸入法框架是 %s。請執行 `im-config -n fcitx5`（或在系統設定改用 Fcitx5），再登出並重新登入。\n", im)
	}
	if live {
		fmt.Println("\n安裝完成。Fcitx5 已載入「" + product.Name + "」並加入輸入法清單，不必登出；按 Ctrl+Space 切換。")
	} else {
		fmt.Println("\n安裝完成。請登出再登入，然後在 Fcitx5 切換到「" + product.Name + "」（預設 Ctrl+Space）。")
	}
	fmt.Println("更新會自動進行；版本、更新與設定在 Fcitx5 工作列圖示的「" + product.Name + "」選單。")
	return nil
}

// setupByChoice 是靈犀字根首次安裝後的步驟：各種輸入法只登記，不替使用者加進清單。現在就能加入時打開設定程式
// （總覽最上面是各種輸入法的「加入」按鈕），不行時說明要先做什麼。
func setupByChoice() error {
	choose := "在「" + product.Settings + "」加入要用的輸入法"
	switch inputFramework() {
	case frontendIBus:
		cmd := exec.Command(homePath(ibusShellPath), "register")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("登錄 IBus 失敗：%w", err)
		}
	case "":
		fmt.Println("\n系統尚未安裝 Fcitx5 輸入法框架。請執行下列指令（需要系統管理員密碼），再登出並重新登入：")
		fmt.Println("  " + fcitxInstallHint())
		fmt.Println("之後" + choose + "。")
		return nil
	default:
		if im := os.Getenv("GTK_IM_MODULE"); im != "" && im != "fcitx" {
			fmt.Printf("\n目前的輸入法框架是 %s。請執行 `im-config -n fcitx5`（或在系統設定改用 Fcitx5），再登出並重新登入。\n", im)
		}
		if fcitxRunning() && !shellLoaded(fcitxShellLib) {
			fmt.Println("\n安裝完成。請登出再登入，然後" + choose + "。")
			return nil
		}
	}
	fmt.Println("\n安裝完成。請" + choose + "，就能切換使用。")
	if err := openSettings(nil); err != nil {
		fmt.Println("也可以用指令加入：~/.local/bin/" + product.ID + "-update input-methods add cangjie（速成 quick、行列 array、大易 dayi）")
	}
	return nil
}

// setupIBus 以 0c-ibus register 把靈犀注音登錄到目前使用者的 IBus 並加入 GNOME 輸入來源。
func setupIBus() error {
	cmd := exec.Command(homePath(ibusShellPath), "register")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("登錄 IBus 失敗：%w", err)
	}
	fmt.Println("\n安裝完成。以 Super+空白鍵（或系統的輸入來源切換）切換到「" + product.Name + "」，右 Shift 切換中英。")
	fmt.Println("更新會自動進行；版本、更新與設定在頂列輸入法選單的「" + product.Name + "」項目。")
	return nil
}

func fcitxInstallHint() string {
	osRelease, _ := os.ReadFile("/etc/os-release")
	id := strings.ToLower(string(osRelease))
	switch {
	case strings.Contains(id, "fedora"), strings.Contains(id, "rhel"):
		return "sudo dnf install fcitx5 fcitx5-gtk fcitx5-qt fcitx5-configtool && imsettings-switch fcitx5"
	case strings.Contains(id, "arch"):
		return "sudo pacman -S fcitx5 fcitx5-gtk fcitx5-qt fcitx5-configtool"
	}
	return "sudo apt install fcitx5 fcitx5-frontend-gtk3 fcitx5-frontend-gtk4 fcitx5-frontend-qt5 fcitx5-config-qt && im-config -n fcitx5"
}

// inputSourcePending：Linux 只在 ProfileAtLogin 時於登入時補加輸入法（macOS 見 auto_darwin.go）。
func inputSourcePending(string) bool { return false }

// retryInputMethod：此平台登入時補做就是 addInputMethod，不分是不是背景排程（macOS 見 auto_darwin.go）。
func retryInputMethod(bool) error { return addInputMethod() }

// addInputMethod 把靈犀注音加入 Fcitx5 profile 目前的群組；已有靈犀的輸入法時不動（只留倉頡的人不會多出注音）。
// 只能在 Fcitx5 沒有執行時呼叫（首次安裝或登入時、桌面啟動前）。
func addInputMethod() error { return addProfileItem(product.InputMethods[0].Fcitx, product.IsFcitx) }

// addProfileItem 把輸入法 ID 加到 Fcitx5 profile 目前的群組；沒有 profile 時以系統鍵盤配置建立。群組裡已有 has
// 認得的輸入法時不動。修改前備份原檔。Fcitx5 結束時會整個覆寫 profile，只能在它沒有執行時呼叫。
func addProfileItem(id string, has func(string) bool) error {
	path := fcitxProfilePath()
	dir := filepath.Dir(path)
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		layout := keyboardLayout()
		profile := fmt.Sprintf("[Groups/0]\nName=Default\nDefault Layout=%s\nDefaultIM=keyboard-%s\n\n[Groups/0/Items/0]\nName=keyboard-%s\nLayout=\n\n"+
			"[Groups/0/Items/1]\nName=%s\nLayout=\n\n[GroupOrder]\n0=Default\n", layout, layout, layout, id)
		if err = os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(profile), 0o644)
	}
	if err != nil {
		return err
	}
	group, next, names := profileGroup(string(b))
	if slices.ContainsFunc(names, has) {
		return nil
	}
	return replaceProfile(path, b, strings.TrimRight(string(b), "\n")+fmt.Sprintf("\n\n[Groups/%d/Items/%d]\nName=%s\nLayout=\n", group, next, id))
}

// removeProfileItem 把輸入法 ID 移出 Fcitx5 profile 目前的群組；沒有 profile 或不在群組裡時不動。只能在 Fcitx5 沒有執行時呼叫。
func removeProfileItem(id string) error {
	path := fcitxProfilePath()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if text := withoutProfileItem(string(b), id); text != string(b) {
		return replaceProfile(path, b, text)
	}
	return nil
}

// replaceProfile 備份原本的內容再換上新的。
func replaceProfile(path string, old []byte, text string) error {
	err := os.WriteFile(path+".0c-backup", old, 0o644)
	if err != nil {
		return err
	}
	tmp := path + ".0c-new"
	if err = os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var profileSection = regexp.MustCompile(`^\[Groups/(\d+)(?:/Items/(\d+))?\]$`)

// profileGroup 讀 Fcitx5 profile 目前的群組（GroupOrder 的第一個，找不到時是 Groups/0）：編號、下一個項目的編號
// 與裡面的輸入法 ID。逐段解析：Fcitx5 寫出的 profile 在每個鍵前有註解行。
func profileGroup(text string) (group, next int, names []string) {
	type content struct {
		next  int
		names []string
	}
	groups := map[int]*content{}
	numbers := map[string]int{} // 群組名稱 → 編號
	section, item, order, first := -1, -1, false, ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section, item, order = -1, -1, line == "[GroupOrder]"
			if m := profileSection.FindStringSubmatch(line); m != nil {
				section, _ = strconv.Atoi(m[1])
				if groups[section] == nil {
					groups[section] = &content{}
				}
				if m[2] != "" {
					item, _ = strconv.Atoi(m[2])
					groups[section].next = max(groups[section].next, item+1)
				}
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		switch value = strings.TrimSpace(value); {
		case !ok:
		case order && key == "0":
			first = value
		case key != "Name" || section < 0:
		case item >= 0:
			groups[section].names = append(groups[section].names, value)
		default:
			numbers[value] = section
		}
	}
	group = numbers[first]
	if g := groups[group]; g != nil {
		next, names = g.next, g.names
	}
	return group, next, names
}

var (
	profileHeader = regexp.MustCompile(`(?m)^[ \t]*\[`)
	profileLayout = regexp.MustCompile(`(?m)^[ \t]*Default Layout=[ \t]*(\S+)`)
)

// withoutProfileItem 從 profile 目前的群組拿掉輸入法 ID，其餘原樣保留。Fcitx5 從 0 依序讀到缺號為止，所以後面的項目往前遞補。
// 它是預設輸入法時改成清單的第二項（第一項通常是鍵盤；同 Fcitx5 自己的規則）；原本只有它時換成群組的鍵盤，不留空清單。
func withoutProfileItem(text, id string) string {
	group, _, names := profileGroup(text)
	if !slices.Contains(names, id) {
		return text
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == id })
	only := len(names) == 0
	if only {
		names = []string{"keyboard-" + keyboardLayout()}
	}
	line := func(key string) *regexp.Regexp {
		return regexp.MustCompile(`(?m)^([ \t]*` + key + `=[ \t]*)` + regexp.QuoteMeta(id) + `[ \t]*$`)
	}
	item, defaultIM := line("Name"), line("DefaultIM")
	var out strings.Builder
	start, removed := 0, 0
	for _, at := range append(profileHeader.FindAllStringIndex(text, -1), []int{len(text)}) {
		part := text[start:at[0]] // 從 [ 開頭的那一行到下一段之前
		start = at[0]
		header, _, _ := strings.Cut(part, "\n")
		m := profileSection.FindStringSubmatch(strings.TrimSpace(header))
		switch {
		case m == nil || m[1] != strconv.Itoa(group):
		case m[2] == "":
			if layout := profileLayout.FindStringSubmatch(part); only && layout != nil {
				names[0] = "keyboard-" + layout[1]
			}
			part = defaultIM.ReplaceAllString(part, "${1}"+names[min(1, len(names)-1)])
		case !item.MatchString(part):
			n, _ := strconv.Atoi(m[2])
			part = strings.Replace(part, "/Items/"+m[2]+"]", fmt.Sprintf("/Items/%d]", n-removed), 1)
		case only:
			part = item.ReplaceAllString(part, "${1}"+names[0])
		default:
			removed++
			part = ""
		}
		out.WriteString(part)
	}
	return out.String()
}

// keyboardLayout 取系統的 X11 鍵盤配置（localectl），預設 us。
func keyboardLayout() string {
	out, _ := exec.Command("localectl", "status").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && k == "X11 Layout" {
			if l := strings.TrimSpace(strings.Split(v, ",")[0]); regexp.MustCompile(`^[a-z]{2,8}$`).MatchString(l) {
				return l
			}
		}
	}
	return "us"
}

// scheduleExists：修復只針對 Windows 防毒軟體移除排程的情況；這裡不檢查。
func scheduleExists() bool { return true }

// openScheduleSettings：只有 macOS 的排程可能在系統設定被關閉。
func openScheduleSettings() error {
	return fmt.Errorf("此平台沒有系統設定的背景執行開關")
}

// A separate pipe acknowledges delivery without keeping the scheduler alive
// until the user clicks. stdout remains detached for later update diagnostics.
func startNoticeHelper(cmd *exec.Cmd, timeout time.Duration) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	cmd.ExtraFiles = []*os.File{writer}
	cmd.Env = append(cmd.Environ(), "ZC_NOTIFY_ACK_FD=3")
	if err = cmd.Start(); err != nil {
		writer.Close()
		return err
	}
	writer.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	accepted := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(reader).ReadString('\n')
		if err == nil && line != "ready\n" {
			err = fmt.Errorf("通知回報格式錯誤")
		}
		accepted <- err
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err = <-accepted:
		if err == nil {
			return nil
		}
	case <-timer.C:
		err = fmt.Errorf("等候通知服務接受逾時")
	}
	cmd.Process.Kill()
	<-done
	return fmt.Errorf("通知未送達：%w", err)
}
