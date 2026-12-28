//go:build linux

package linuxinstall

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// Release 是套件的 release.json（安裝工具用到的欄位）。
type Release struct {
	Schema  int               `json:"schema"`
	Product string            `json:"product"`
	Version string            `json:"version"`
	Channel string            `json:"channel"`
	Machine string            `json:"machine"`
	Files   map[string]string `json:"files"`
}

// Verify 核對套件：格式、必要檔案、選用檔案的組合與每個檔案的雜湊。
func Verify(bundle string) (*Release, error) {
	manifest, err := regular(filepath.Join(bundle, "release.json"))
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(manifest)
	if err != nil {
		return nil, err
	}
	var probe map[string]json.RawMessage
	if err = json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("release.json：%v", err)
	}
	var r Release
	if err = json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("release.json：%v", err)
	}
	if r.Schema != 1 || r.Product != product.ID {
		return nil, fmt.Errorf("不支援的套件格式")
	}
	files := r.Files
	has := func(name string) bool { _, ok := files[name]; return ok }
	for _, p := range payload {
		if !has(p.src) {
			return nil, fmt.Errorf("套件缺少必要檔案")
		}
	}
	englishAny := false
	for _, p := range optional {
		if strings.HasPrefix(p.src, "data/english/") && has(p.src) {
			englishAny = true
		}
	}
	if englishAny {
		for _, n := range englishRequired {
			if !has(n) {
				return nil, fmt.Errorf("英文資料包缺少必要檔案")
			}
		}
	}
	allOf := func(pairs []pair) bool {
		for _, p := range pairs {
			if !has(p.src) {
				return false
			}
		}
		return true
	}
	anyOf := func(pairs []pair) bool {
		for _, p := range pairs {
			if has(p.src) {
				return true
			}
		}
		return false
	}
	if (anyOf(statusIcons) || anyOf(legacyStatusIcons)) && !allOf(statusIcons) {
		return nil, fmt.Errorf("狀態圖示缺少注音或英文檔案")
	}
	if anyOf(legacyStatusIcons) && !allOf(legacyStatusIcons) {
		return nil, fmt.Errorf("舊版單色狀態圖示缺少注音或英文檔案")
	}
	// 舊版的 dayi.bin 仍要納入安裝、備份和回復。新版只有清單明列下載時才能省略這一檔。
	requiredTables := tableFiles
	if product.Zigen && !has("data/zigen/dayi.bin") && zigen.DownloadsDayi(filepath.Join(bundle, "data")) {
		if _, err := os.Lstat(filepath.Join(bundle, "data/zigen/dayi.bin")); !os.IsNotExist(err) {
			return nil, fmt.Errorf("套件含未列入清單的大易碼表")
		}
		requiredTables = slices.DeleteFunc(slices.Clone(tableFiles), func(p pair) bool { return p.src == "data/zigen/dayi.bin" })
	}
	if anyOf(tableFiles) && !allOf(requiredTables) {
		return nil, fmt.Errorf("行列、大易、靈米或自訂碼表缺少登記檔、碼表或圖示")
	}
	if has(kimpanelSpacing) && !allOf(statusIcons) {
		return nil, fmt.Errorf("Kimpanel 留白修正需要注音與英文狀態圖示")
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	outside := filepath.Dir(bundle)
	for _, name := range names {
		if filepath.IsAbs(name) || containsDotDot(name) {
			return nil, fmt.Errorf("套件含不安全的檔案路徑")
		}
		path := filepath.Join(bundle, name)
		for _, parent := range parents(path) {
			if parent != outside && isSymlink(parent) {
				return nil, fmt.Errorf("套件不接受符號連結目錄")
			}
		}
		p, err := regular(path)
		if err != nil {
			return nil, err
		}
		d, err := digest(p)
		if err != nil {
			return nil, err
		}
		if d != files[name] {
			return nil, fmt.Errorf("套件雜湊不符：%s", name)
		}
	}
	return &r, nil
}

func containsDotDot(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// machine 是 uname -m（Python 的 platform.machine()）。
var machine = func() string {
	var u unix.Utsname
	if unix.Uname(&u) != nil {
		return ""
	}
	return unix.ByteSliceToString(u.Machine[:])
}

func mustRun(timeout time.Duration, name string, args ...string) (result, error) {
	out, err := run(timeout, name, args...)
	if err != nil {
		return out, err
	}
	if out.Code != 0 {
		return out, fmt.Errorf("執行 %s 失敗（結束碼 %d）", strings.Join(append([]string{name}, args...), " "), out.Code)
	}
	return out, nil
}

// RuntimeCheck 確認套件能在這台電腦執行：CPU 架構、輸入法框架、各程式能啟動、字典完整，Fcitx5 外殼的函式庫都找得到。
func RuntimeCheck(bundle string, r *Release) error {
	if r.Machine == "" || machine() != r.Machine {
		return fmt.Errorf("此套件需要 Linux %s", r.Machine)
	}
	ibusShell := isFile(filepath.Join(bundle, "bin/"+product.ID+"-ibus"))
	fcitx := which("fcitx5")
	if !fcitx && !(ibusShell && which("ibus-daemon")) {
		if ibusShell {
			return fmt.Errorf("請先安裝 Fcitx5（或使用 IBus 的桌面，例如 Ubuntu／GNOME）")
		}
		return fmt.Errorf("請先安裝 Fcitx5 與 fcitx5-configtool")
	}
	for _, name := range []string{"bin/" + product.ID + "-server", "bin/" + product.ID + "-trace"} {
		program := filepath.Join(bundle, name)
		if _, err := mustRun(time.Minute, program, "-h"); err != nil {
			// 標準錯誤沒有收下，缺函式庫時只看得到結束碼 127（#455）。
			if missing := missingLibraries(program); len(missing) > 0 {
				return fmt.Errorf("這台電腦缺少函式庫：%s\n%w", strings.Join(missing, "、"), err)
			}
			return err
		}
	}
	if ibusShell {
		if _, err := mustRun(time.Minute, filepath.Join(bundle, "bin/"+product.ID+"-ibus"), "-version"); err != nil {
			return err
		}
	}
	if isDir(filepath.Join(bundle, "neural")) {
		worker, portable := filepath.Join(bundle, "neural/0c-neural"), filepath.Join(bundle, "neural/python/bin/python3")
		var err error
		if !exists(worker) && exists(portable) {
			// 0.2.18 以前的套件（降版時由這一版安裝）附可攜 Python 與 onnxruntime：照當時的 install.py 檢查載入得了。
			// onnxruntime 一 import 就啟動遙測並連到外部伺服器；環境同 internal/neural 的 NoTelemetryEnv。
			_, err = mustRun(60*time.Second, "env", "ORT_DISABLE_TELEMETRY=1", "ORT_RUNNING_UNIT_TESTS=1",
				portable, "-I", "-B", "-c", "import numpy, onnxruntime")
		} else {
			// 原生推論 worker 在這台電腦能啟動、讀得了模型：載入後回報就緒，stdin 關閉就結束。安裝前就檢查。
			_, err = mustRun(60*time.Second, worker, "--model", filepath.Join(bundle, "neural/select/model.qsel"), "--threads", "1")
		}
		if err != nil {
			return err
		}
	}
	if _, err := mustRun(10*time.Minute, filepath.Join(bundle, "bin/"+product.ID+"-server"), "-check-data", "-data", filepath.Join(bundle, "data")); err != nil {
		return err
	}
	if !fcitx {
		return nil // 只用 IBus：Fcitx5 外殼照樣裝，但這台電腦沒有它的函式庫也不影響輸入。
	}
	// -r 另外解析符號：Fcitx5 函式庫找得到但版本太舊時，ldd 不加 -r 看不出來，Fcitx5 會靜默載入失敗。
	out, err := mustRun(time.Minute, "ldd", "-r", filepath.Join(bundle, "lib/lib"+product.ID+".so"))
	if err != nil {
		return err
	}
	if strings.Contains(out.Stdout, "not found") {
		if need := newerRuntime(out.Stdout); need != "" {
			return fmt.Errorf("這台電腦的 Linux 版本太舊，官網套件的 Fcitx5 外殼無法執行（需要 %s）。請升級系統，或用原始碼在這台電腦建置：https://github.com/0c-biggo/0c-ime\n%s", need, out.Stdout)
		}
		return fmt.Errorf("外殼缺少執行期函式庫：\n%s", out.Stdout)
	}
	if strings.Contains(out.Stdout, "undefined symbol") {
		var missing []string
		for _, line := range splitLines(out.Stdout, false) {
			if strings.Contains(line, "undefined symbol") {
				missing = append(missing, line)
			}
		}
		return fmt.Errorf("外殼與這台電腦的 Fcitx5 版本不相容，Fcitx5 會無法載入：\n%s", strings.Join(missing, "\n"))
	}
	return nil
}

var missingVersion = regexp.MustCompile("version [`'](GLIBC|GLIBCXX)_([0-9]+(?:\\.[0-9]+)+)' not found")

// newerRuntime 從 ldd 的輸出找出外殼需要、這台電腦的 glibc 與 libstdc++ 沒有的最高版本（GitHub #117，Ubuntu 22.04）；
// 缺的是整個函式庫、不是版本太舊時回傳空字串。
func newerRuntime(ldd string) string {
	highest := map[string][]int{}
	for _, m := range missingVersion.FindAllStringSubmatch(ldd, -1) {
		var v []int
		for _, part := range strings.Split(m[2], ".") {
			n, _ := strconv.Atoi(part)
			v = append(v, n)
		}
		if slices.Compare(v, highest[m[1]]) > 0 {
			highest[m[1]] = v
		}
	}
	var need []string
	for _, lib := range []struct{ tag, name string }{{"GLIBC", "glibc "}, {"GLIBCXX", "libstdc++ 的 GLIBCXX_"}} {
		if v := highest[lib.tag]; v != nil {
			need = append(need, lib.name+strings.Trim(strings.ReplaceAll(fmt.Sprint(v), " ", "."), "[]"))
		}
	}
	return strings.Join(need, "、")
}

// webkitInstall：WebKitGTK 是設定程式（Tauri）的執行期相依，輸入法本身不需要它；缺少時只提示，不讓安裝失敗。
var webkitInstall = []struct {
	names   []string
	command []string
}{
	{[]string{"debian", "ubuntu"}, []string{"sudo", "apt", "install", "libwebkit2gtk-4.1-0"}},
	{[]string{"fedora", "rhel", "centos"}, []string{"sudo", "dnf", "install", "webkit2gtk4.1"}},
	{[]string{"arch", "manjaro"}, []string{"sudo", "pacman", "-S", "webkit2gtk-4.1"}},
	{[]string{"suse", "opensuse", "opensuse-leap", "opensuse-tumbleweed"}, []string{"sudo", "zypper", "install", "libwebkit2gtk-4_1-0"}},
}

// webkitInstallCommand 依 /etc/os-release 的 ID 與 ID_LIKE 回傳安裝 WebKitGTK 的指令；認不得的發行版回傳 nil。
func webkitInstallCommand(osRelease string) []string {
	fields := map[string]string{}
	for _, line := range splitLines(osRelease, false) {
		key, sep, value := partition(line, "=")
		if sep != "" {
			fields[key] = strings.Trim(pyStrip(value), "\"'")
		}
	}
	family := map[string]bool{}
	for _, f := range strings.Fields(fields["ID"] + " " + fields["ID_LIKE"]) {
		family[f] = true
	}
	for _, w := range webkitInstall {
		for _, n := range w.names {
			if family[n] {
				return w.command
			}
		}
	}
	return nil
}

// missingLibraries 是設定程式需要、但這台電腦找不到的共用函式庫；沒有 ldd 或查不出來時回傳空清單。
func missingLibraries(program string) []string {
	out, err := run(10*time.Second, "ldd", program)
	if err != nil {
		return nil
	}
	var missing []string
	for _, line := range splitLines(out.Stdout, false) {
		if strings.Contains(line, "=>") && strings.Contains(line, "not found") {
			missing = append(missing, pyStrip(strings.SplitN(line, "=>", 2)[0]))
		}
	}
	return missing
}

// 設定程式相依的互動：測試替換。
var (
	osReleasePath = "/etc/os-release"
	interactive   = func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stdout) }
	ask           = func(prompt string) (string, error) {
		fmt.Fprint(stdout, prompt)
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", err
		}
		return line, nil
	}
	// runInteractive 執行命令並接上終端機，回傳結束碼；err 只代表無法執行（Python 的 OSError）。
	runInteractive = func(command []string) (int, error) {
		cmd := exec.Command(command[0], command[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), nil
		}
		if err != nil {
			return 0, err
		}
		return 0, nil
	}
)

func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}

// settingsDependencies：設定程式缺函式庫時說明並（在互動終端、使用者同意時）以 sudo 安裝；任何情況都不讓安裝失敗。
func settingsDependencies(home string) bool {
	program := filepath.Join(home, optionalDst("bin/"+product.ID+"-settings"))
	if !isFile(program) {
		return false
	}
	missing := missingLibraries(program)
	if len(missing) == 0 {
		return false
	}
	osRelease, _ := os.ReadFile(osReleasePath)
	command := webkitInstallCommand(string(osRelease))
	show("輸入法已安裝；但「"+product.Settings+"」需要這台電腦還沒有的函式庫：%s", strings.Join(missing, "、"))
	show("沒有它也能正常輸入，之後可用 " + product.ID + "-update settings 與 " + product.ID + "-update set 查看、修改設定。")
	if command == nil {
		show("請安裝 WebKitGTK 4.1（libwebkit2gtk-4.1）。")
		return true
	}
	show("安裝指令：%s", strings.Join(command, " "))
	if interactive() {
		answer, err := ask("要現在安裝嗎？（會用 sudo，需要輸入密碼）[y/N] ")
		switch {
		case err != nil:
			show("略過安裝；稍後可自行執行上面的指令。")
		case strings.ToLower(pyStrip(answer)) == "y" || strings.ToLower(pyStrip(answer)) == "yes":
			if code, err := runInteractive(command); err != nil {
				show("略過安裝；稍後可自行執行上面的指令。")
			} else if code == 0 {
				show("已安裝。")
			} else {
				show("安裝沒有完成；稍後可自行執行上面的指令。")
			}
		}
	}
	return true
}
