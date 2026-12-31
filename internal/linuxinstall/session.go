//go:build linux

package linuxinstall

// 執行中的桌面：Fcitx5、0c-ibus、引擎行程，以及登入中的 systemd／D-Bus 環境。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// 可在測試中替換的外部環境。
var (
	stdout   io.Writer = os.Stdout
	stderr   io.Writer = os.Stderr
	getenv             = os.Getenv
	homeDir            = os.UserHomeDir
	lookPath           = exec.LookPath
	procRoot           = "/proc"
	sleep              = time.Sleep
)

func show(format string, args ...any) { fmt.Fprintf(stdout, format+"\n", args...) }

// result 是外部程式的結果；Code 是結束碼。
type result struct {
	Stdout string
	Code   int
}

// run 執行外部程式並收下標準輸出（標準錯誤丟棄）。err 是無法執行或逾時，對應 Python 的 OSError 與 SubprocessError；
// 結束碼非 0 不算 err。
var run = func(timeout time.Duration, name string, args ...string) (result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return result{Stdout: out.String(), Code: -1}, fmt.Errorf("%s 逾時", name)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return result{Stdout: out.String(), Code: exit.ExitCode()}, nil
	}
	if err != nil {
		return result{Code: -1}, err
	}
	return result{Stdout: out.String()}, nil
}

func which(name string) bool {
	_, err := lookPath(name)
	return err == nil
}

func sameHome(home string) bool {
	h, err := homeDir()
	return err == nil && realpath(home) == realpath(h)
}

type proc struct {
	name, dir string
}

// userProcesses 是目前使用者名為 names 之一、尚未結束的行程。
func userProcesses(names ...string) []proc {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	var found []proc
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(procRoot, e.Name())
		var st syscall.Stat_t
		if syscall.Stat(dir, &st) != nil || int(st.Uid) != os.Getuid() {
			continue
		}
		stat, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		// 已退出但尚未收屍的行程不再讀取套件；不把 zombie 當成正在使用。
		raw := string(stat)
		if i := strings.LastIndex(raw, ") "); i >= 0 {
			raw = raw[i+2:]
		} else {
			raw = ""
		}
		if strings.HasPrefix(raw, "Z ") {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil {
			continue
		}
		name := pyStrip(string(comm))
		for _, n := range names {
			if name == n {
				found = append(found, proc{name, dir})
				break
			}
		}
	}
	return found
}

func environ(dir string) map[string]string {
	raw, err := os.ReadFile(filepath.Join(dir, "environ"))
	env := map[string]string{}
	if err != nil {
		return env
	}
	for _, pair := range bytes.Split(raw, []byte{0}) {
		if k, v, ok := strings.Cut(string(pair), "="); ok {
			env[k] = v
		}
	}
	return env
}

// fcitxOnBus：Fcitx5 是否持有自己的 D-Bus 名稱；查不出來時 known 為 false。沒有名稱表示系統 addon 載不到（#92），
// 任何程式都打不了字。
func fcitxOnBus() (owned, known bool) {
	if which("busctl") {
		out, err := run(10*time.Second, "busctl", "--user", "call", "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus",
			"NameHasOwner", "s", "org.fcitx.Fcitx5")
		if err != nil || out.Code != 0 {
			return false, false
		}
		switch pyStrip(out.Stdout) {
		case "b true":
			return true, true
		case "b false":
			return false, true
		}
		return false, false
	}
	return fcitxOwnerViaDBusSend()
}

// 安裝前檢查與安裝後 Refresh 共用。查詢失敗或回覆不明時，兩邊都不能假定名稱的狀態（#102）。
func fcitxOwnerViaDBusSend() (owned, known bool) {
	if !which("dbus-send") {
		return false, false
	}
	out, err := run(10*time.Second, "dbus-send", "--session", "--print-reply", "--dest=org.freedesktop.DBus", "/org/freedesktop/DBus",
		"org.freedesktop.DBus.NameHasOwner", "string:org.fcitx.Fcitx5")
	if err != nil || out.Code != 0 {
		return false, false
	}
	// --print-reply 會在布林值前印出一行 method return 標頭。
	reply := pyStrip(out.Stdout)
	if header, body, ok := strings.Cut(reply, "\n"); ok && strings.HasPrefix(header, "method return ") {
		reply = pyStrip(body)
	}
	switch reply {
	case "boolean true":
		return true, true
	case "boolean false":
		return false, true
	}
	return false, false
}

// shellUnused：執行中的 Fcitx5 沒有透過外殼輸入：沒映射任何一版外殼（#93），或連自己的 D-Bus 介面都沒有（#92）。
// 這時沒有組字要保護，換檔也不影響執行中的 Fcitx5，可以直接安裝、登出再登入後生效。查不出來時當成使用中。
// 0c-update 已確認過時以 ZC_SHELL_UNUSED=1 告知。
func shellUnused(procs []proc) bool {
	if getenv("ZC_SHELL_UNUSED") == "1" {
		return true
	}
	mapped := false
	for _, p := range procs {
		if mapsShell(p.dir) {
			mapped = true
		}
	}
	if !mapped {
		return true
	}
	owned, known := fcitxOnBus()
	return known && !owned
}

// requireDesktopStopped 避免在舊的桌面引擎還用著配對字典時換掉它。checkShell 為 true（安裝）時，沒在使用外殼的 Fcitx5 不算。
func requireDesktopStopped(checkShell bool, verb string) error {
	names := append([]string{"fcitx5", product.ID + "-ibus"}, product.LinuxServers...)
	found := userProcesses(names...)
	seen := map[string]bool{}
	var fcitx []proc
	for _, p := range found {
		seen[p.name] = true
		if p.name == "fcitx5" {
			fcitx = append(fcitx, p)
		}
	}
	if checkShell && seen["fcitx5"] && shellUnused(fcitx) {
		delete(seen, "fcitx5")
	}
	var running []string
	for _, n := range names {
		if seen[n] {
			running = append(running, n)
		}
	}
	if len(running) == 0 {
		return nil
	}
	// 先停輸入法框架，引擎才不會被下一個按鍵重新啟動；引擎收到 SIGTERM 會先存好學習資料。
	stops := make([]string, len(running))
	for i, n := range running {
		stops[i] = "pkill -x " + n
	}
	after := "；完成後切回「" + product.Name + "」即可"
	if seen["fcitx5"] {
		after = "；完成後登出再登入"
	} else if verb == "移除" { // 移除之後沒有可以切回的
		after = ""
	}
	return fmt.Errorf(product.Name+"正在使用中，不能直接%s。請先完成組字，再執行 %s 結束輸入法後重跑這個指令%s。", verb, strings.Join(stops, "; "), after)
}

// systemAddonDir 是這台電腦 Fcitx5 的系統 addon 目錄：fcitx5 實際連結的 libFcitx5Core 旁的 fcitx5/。
// Debian 系是 /usr/lib/<多架構>/fcitx5，Fedora、openSUSE 是 /usr/lib64/fcitx5，Arch 是 /usr/lib/fcitx5；
// 找不到或目錄裡沒有 addon 時回傳空字串。
func systemAddonDir() string {
	fcitx, err := lookPath("fcitx5")
	if err != nil {
		return ""
	}
	out, err := run(10*time.Second, "ldd", fcitx)
	if err != nil {
		return ""
	}
	for _, line := range splitLines(out.Stdout, false) {
		name, sep, rest := partition(line, "=>")
		if sep == "" || !strings.HasPrefix(pyStrip(name), "libFcitx5Core.so") {
			continue
		}
		library := pyStrip(strings.SplitN(rest, "(", 2)[0])
		candidate := filepath.Join(filepath.Dir(realpath(library)), "fcitx5")
		if strings.HasPrefix(library, "/") {
			if matches, _ := filepath.Glob(filepath.Join(candidate, "*.so")); len(matches) > 0 {
				return candidate
			}
		}
	}
	return ""
}

// systemdAddonDirs 是 systemd 使用者管理員環境裡的 FCITX_ADDON_DIRS；沒有設定或查不到時 ok 為 false。
func systemdAddonDirs() (string, bool) {
	out, err := run(10*time.Second, "systemctl", "--user", "show-environment")
	if err != nil {
		return "", false
	}
	for _, line := range splitLines(out.Stdout, false) {
		key, _, value := partition(line, "=")
		if key == "FCITX_ADDON_DIRS" {
			return value, true
		}
	}
	return "", false
}

// clearSessionAddonDirs：登入中的 systemd 使用者管理員與 D-Bus 若還帶著舊版寫的 FCITX_ADDON_DIRS，一併清掉。
//
// environment.d 只在使用者管理員啟動時讀取。管理員與 D-Bus 可能跨登出存活（#93），刪掉檔案後，下次由 D-Bus 啟動的
// Fcitx5 仍會拿到舊值；舊值的系統目錄是建置機的，在 Fedora 等發行版會讓 Fcitx5 找不到自己的 addon（#92）。
// dbus-daemon 的啟動環境刪不掉變數，改設成這台電腦的系統 addon 目錄，與沒有設定時相同；dbus-broker 把它轉給 systemd，
// 所以之後再從 systemd 拿掉。stale：這次安裝移除了舊版的 90-0c.conf，工作階段很可能載入過它。
// 只處理安裝給目前使用者的情況；沒有桌面工作階段時什麼都不做。
func clearSessionAddonDirs(home string, stale bool) bool {
	if addonEnv == "" || !sameHome(home) {
		return false
	}
	managed, _ := systemdAddonDirs()
	stale = stale || obsoleteAddonDirs(managed, home)
	if !stale {
		for _, p := range userProcesses("fcitx5") {
			if obsoleteAddonDirs(environ(p.dir)["FCITX_ADDON_DIRS"], home) {
				stale = true
				break
			}
		}
	}
	if !stale {
		return false
	}
	system := systemAddonDir()
	if system != "" && which("dbus-update-activation-environment") {
		if _, err := run(10*time.Second, "dbus-update-activation-environment", "FCITX_ADDON_DIRS="+system); err != nil {
			return true
		}
	}
	if current, ok := systemdAddonDirs(); ok && (obsoleteAddonDirs(current, home) || system != "" && current == system) {
		run(10*time.Second, "systemctl", "--user", "unset-environment", "FCITX_ADDON_DIRS")
	}
	return true
}

var libraryValue = regexp.MustCompile(`(?m)^[\s\v]*Library[\s\v]*=[\s\v]*(\S+)`)

// stuckWithoutShell：執行中的 Fcitx5 找不到舊版外殼（#93）：它把 zuin 從輸入法清單拿掉，登出時存回 profile。
//
// 要在移除 90-0c.conf 的舊設定之前判斷，以下全部成立才算：
//   - 已安裝的 addon 設定是舊版的相對 Library（0.1.0-dev.59 以前），Fcitx5 只能靠 FCITX_ADDON_DIRS 找到外殼；
//   - 90-0c.conf 還有舊版安裝器寫的 FCITX_ADDON_DIRS（這份安裝確實靠它找外殼）；
//   - 每個執行中的 Fcitx5 都沒映射任何一版外殼，而且它自己的環境裡 FCITX_ADDON_DIRS 沒有外殼的目錄。
//
// 外殼的 addon 是 OnDemand=False：Fcitx5 找得到就會在啟動時載入，與 zuin 在不在輸入法清單無關，所以使用者自己
// 把靈犀注音拿掉時外殼照樣載入，不會走到這裡。最後一項把「找不到外殼」和「找得到卻沒載入」（例如使用者在 Fcitx5
// 停用了這個 addon）分開：後者是使用者的選擇，不補回。讀不到 maps 時當成已映射（不算卡住）。
func stuckWithoutShell(home string, procs []proc) bool {
	if len(procs) == 0 {
		return false
	}
	if c, err := addonEnvChange(home); err != nil || c == nil {
		return false
	}
	conf, err := destination(home, lookup(payload, addonConfSrc))
	if err != nil {
		return false
	}
	raw, err := os.ReadFile(conf)
	if err != nil {
		return false
	}
	m := libraryValue.FindStringSubmatch(string(raw))
	if m == nil || strings.HasPrefix(m[1], "/") {
		return false
	}
	user := userAddonDirs(home)
	for _, p := range procs {
		if mapsShell(p.dir) {
			return false
		}
		for _, part := range addonDirsParts(environ(p.dir)["FCITX_ADDON_DIRS"]) {
			if user[part] {
				return false
			}
		}
	}
	return true
}

// zuinRestoreNeeded：這次安裝是不是在 #93 卡住狀態下換外殼。一行安裝（ZC_INPUT_SETUP）由 0c-update 自己設定輸入法清單。
func zuinRestoreNeeded(home string) bool {
	if getenv("ZC_INPUT_SETUP") == "1" || !sameHome(home) {
		return false
	}
	return stuckWithoutShell(realpath(home), userProcesses("fcitx5"))
}

// markZuinRestore 留下補回輸入法清單的待辦；寫不進去只提示，不影響已完成的安裝。
func markZuinRestore(home, version string, now time.Time) {
	err := func() error {
		path, err := destination(home, zuinRestore)
		if err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return err
		}
		v, _ := jsonString(version)
		body := fmt.Sprintf("{\"schema\": 1, \"created\": %q, \"version\": %s}\n", now.Format("2006-01-02T15:04:05-0700"), v)
		return os.WriteFile(path, []byte(body), 0o666)
	}()
	if err != nil {
		fmt.Fprintf(stderr, "無法記下補回輸入法清單的待辦（%v）；重新登入後若切換不到「"+product.Name+"」，請在 Fcitx5 設定把它加回輸入法清單。\n", err)
	}
}

// forgetZuinRestore：回復或移除後，換回的版本不是卡住時換上的那一版；留著的待辦日後可能把使用者自己拿掉的靈犀注音加回去。
func forgetZuinRestore(home string) {
	if path, err := destination(home, zuinRestore); err == nil {
		os.Remove(path)
	}
}

// restoredAddonDirs：放回的舊版要靠 FCITX_ADDON_DIRS 才找得到外殼時，它的 environment.d 設的值（展開 $HOME）；不需要時為空。
func restoredAddonDirs(home string) string {
	var libraries []string
	for _, relative := range addonConfs {
		path, err := destination(home, relative)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, m := range libraryValue.FindAllStringSubmatch(string(raw), -1) {
			libraries = append(libraries, m[1])
		}
	}
	relative := false
	for _, l := range libraries {
		if !strings.HasPrefix(l, "/") {
			relative = true
		}
	}
	if !relative {
		return ""
	}
	value := ""
	for _, rel := range addonEnvs {
		path, err := destination(home, rel)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range splitLines(string(raw), false) {
			key, sep, assigned := partition(strings.TrimPrefix(pyStrip(line), "export "), "=")
			if sep != "" && pyStrip(key) == "FCITX_ADDON_DIRS" {
				value = strings.Trim(pyStrip(assigned), "\"'")
			}
		}
	}
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(strings.ReplaceAll(value, "${HOME}", home), "$HOME", home)
	if strings.Contains(value, "$") {
		return "" // 其他變數展開不了，不設定錯的值
	}
	return value
}

// restoreSessionAddonDirs：回復到靠 FCITX_ADDON_DIRS 找外殼的舊版（Library 是相對路徑）時，依放回的 environment.d
// 重設登入中的工作階段。
//
// 安裝新版時 clearSessionAddonDirs 把 D-Bus 啟動環境改成只有系統 addon 目錄，也從 systemd 拿掉。使用者管理員與 D-Bus
// 跨登出存活時不會重讀 environment.d，回復後 D-Bus 啟動的 Fcitx5 就找不到外殼（#93 重現）。放回的版本已用絕對路徑時
// 不必設定。只處理安裝給目前使用者的情況。回傳設定的值。
func restoreSessionAddonDirs(home string) string {
	home = realpath(home)
	if !sameHome(home) {
		return ""
	}
	value := restoredAddonDirs(home)
	if value == "" {
		return ""
	}
	// --systemd 同時設定 systemd 使用者環境；dbus-broker 本來就轉給 systemd。
	if which("dbus-update-activation-environment") {
		run(10*time.Second, "dbus-update-activation-environment", "--systemd", "FCITX_ADDON_DIRS="+value)
	} else if which("systemctl") {
		run(10*time.Second, "systemctl", "--user", "set-environment", "FCITX_ADDON_DIRS="+value)
	}
	return value
}

// shellMapped：行程已載入 library（目前這個檔案，不是已被取代的舊檔）。用於核對新外殼生效；是否仍在使用看 mapsShell。
func shellMapped(dir, library string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "maps"))
	if err != nil {
		return false
	}
	for _, line := range splitLines(string(raw), false) {
		if f := splitFields(line, 5); len(f) == 6 && f[5] == library {
			return true
		}
	}
	return false
}

// mapsShell：行程映射著任何一版外殼：目前的檔案、已被取代的舊檔（(deleted) 或別的 inode）、舊版的 libzuin.so 都算。
// 上次更新換了 lib0c.so 但 Fcitx5 沒有重新啟動時，使用者仍以舊外殼打字。讀不到 maps 時當成已映射。
func mapsShell(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "maps"))
	if err != nil {
		return true
	}
	for _, line := range splitLines(string(raw), false) {
		f := splitFields(line, 5)
		if len(f) != 6 {
			continue
		}
		base := filepath.Base(strings.TrimSuffix(f[5], " (deleted)"))
		for _, lib := range product.LinuxShells {
			if base == lib {
				return true
			}
		}
	}
	return false
}

// refreshFcitx 請執行中的 Fcitx5 載入新安裝的 addon（Controller1.Refresh），不重新啟動。
// 不能經 D-Bus 另外啟動一個 Fcitx5：busctl 直接關掉自動啟動；沒有 busctl 時用 dbus-send，先確認名稱有人持有。
func refreshFcitx() bool {
	if which("busctl") {
		out, err := run(10*time.Second, "busctl", "--user", "--auto-start=no", "call", "org.fcitx.Fcitx5", "/controller",
			"org.fcitx.Fcitx.Controller1", "Refresh")
		return err == nil && out.Code == 0
	}
	owned, known := fcitxOwnerViaDBusSend()
	if !known || !owned {
		return false
	}
	out, err := run(10*time.Second, "dbus-send", "--session", "--print-reply", "--dest=org.fcitx.Fcitx5", "/controller",
		"org.fcitx.Fcitx.Controller1.Refresh")
	return err == nil && out.Code == 0
}

// reportFcitxAddon 在安裝後核對執行中的 Fcitx5 是否載入了外殼；還沒載入就請它載入，載不到時說明怎麼重新啟動。
// 回傳 known=false 表示沒有執行中的 Fcitx5（下次啟動時載入），否則 loaded 為是否已載入。
func reportFcitxAddon(home string, wait time.Duration) (loaded, known bool) {
	var procs []proc
	procs = append(procs, userProcesses("fcitx5")...)
	if len(procs) == 0 {
		return false, false
	}
	// maps 記的是解開連結後的路徑（家目錄 /home → /var/home、~/.local 連到別的磁碟，#250）。
	library := realpath(filepath.Join(home, addonLibrary+".so"))
	mapped := func() bool {
		for _, p := range procs {
			if shellMapped(p.dir, library) {
				return true
			}
		}
		return false
	}
	if mapped() {
		show("Fcitx5 已載入" + product.Name + "外殼。")
		return true, true
	}
	// 首次安裝：已執行的 Fcitx5 可直接載入新 addon。之前載入失敗過的 addon 要重新啟動 Fcitx5 才會再試。
	if refreshFcitx() {
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			if mapped() {
				show("已讓執行中的 Fcitx5 載入" + product.Name + "，不必重新登入。")
				return true, true
			}
			sleep(100 * time.Millisecond)
		}
	}
	show(product.Name+"已安裝，但目前的 Fcitx5 還沒有載入它。%s。", relogin)
	system := systemAddonDir()
	for _, p := range procs {
		dirs, ok := environ(p.dir)["FCITX_ADDON_DIRS"]
		if !ok || system == "" {
			continue
		}
		var resolved []string
		for _, d := range strings.Split(dirs, ":") {
			if d != "" {
				resolved = append(resolved, realpath(d))
			}
		}
		found := false
		for _, d := range resolved {
			if d == system {
				found = true
			}
		}
		if !found {
			show("（技術細節：目前的 Fcitx5 以 FCITX_ADDON_DIRS=%s 啟動，缺少系統 addon 目錄 %s，其他輸入法也無法使用；重新登入後恢復。）", dirs, system)
			break
		}
	}
	return false, true
}
