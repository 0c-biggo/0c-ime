//go:build linux

package linuxinstall

// 測試環境：對應 0.2.18 以前 scripts/test_release.py 的 ReleaseTests.setUp。每個測試另有一個假的家目錄與套件，
// 外部程式、目前使用者的家目錄、/proc 都換成假的：測試不會動到這台機器的桌面、systemd 與 gsettings。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// repoRoot 是 repo 根目錄（測試從 internal/linuxinstall 執行）。
func repoRoot(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

type fixture struct {
	t                        *testing.T
	root, bundle, home, user string
	release                  *Release
	// calls 記錄假的外部程式收到的命令（名稱與參數以空白相接）。
	calls []string
	// env 是假的環境變數（ZC_* 等）；warnings 是 warn 的訊息。
	env         map[string]string
	warnings    []string
	out, errOut strings.Builder
}

// errNoProgram 是預設的假外部程式：什麼都執行不了。
var errNoProgram = errors.New("測試環境沒有外部程式")

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, root: root, bundle: filepath.Join(root, "bundle"), home: filepath.Join(root, "home")}
	must(t, os.Mkdir(f.home, 0o755))
	for _, p := range payload {
		path := filepath.Join(f.bundle, p.src)
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte("new "+p.src), 0o644))
	}
	conf, err := os.ReadFile(filepath.Join(repoRoot(t), "platforms/linux-fcitx5", filepath.Base(addonConfSrc)))
	must(t, err)
	must(t, os.WriteFile(filepath.Join(f.bundle, addonConfSrc), conf, 0o644))
	f.release = &Release{Schema: 1, Product: product.ID, Version: "0.1.0-beta.1", Channel: "public-beta", Files: map[string]string{}}
	f.rehash()
	f.user = filepath.Join(f.home, userStore)
	must(t, os.MkdirAll(filepath.Dir(f.user), 0o755))
	must(t, os.WriteFile(f.user, []byte("private learning"), 0o644))
	f.isolate()
	return f
}

// isolate 把外部環境換成假的，測試結束時換回。
func (f *fixture) isolate() {
	realLstat := lstat
	f.t.Cleanup(func() { lstat = realLstat })
	saved := struct {
		getenv                         func(string) string
		homeDir                        func() (string, error)
		lookPath                       func(string) (string, error)
		procRoot, etcDir, osRelease    string
		run                            func(time.Duration, string, ...string) (result, error)
		atomicCopy                     func(string, string) error
		rename                         func(string, string) error
		writeFile                      func(string, []byte) error
		getuid                         func() int
		sleep                          func(time.Duration)
		interactive                    func() bool
		ask                            func(string) (string, error)
		runInteractive                 func([]string) (int, error)
		warn                           func(string, ...any)
		passwdFile, groupFile, machine any
	}{getenv, homeDir, lookPath, procRoot, etcDir, osReleasePath, run, atomicCopy, rename, writeFile, getuid, sleep,
		interactive, ask, runInteractive, warn, passwdFile, groupFile, machine}
	f.t.Cleanup(func() {
		stdout, stderr = os.Stdout, os.Stderr
		getenv, homeDir, lookPath, procRoot, etcDir, osReleasePath = saved.getenv, saved.homeDir, saved.lookPath, saved.procRoot, saved.etcDir, saved.osRelease
		run, atomicCopy, rename, writeFile, getuid, sleep = saved.run, saved.atomicCopy, saved.rename, saved.writeFile, saved.getuid, saved.sleep
		interactive, ask, runInteractive, warn = saved.interactive, saved.ask, saved.runInteractive, saved.warn
		passwdFile, groupFile = saved.passwdFile.(string), saved.groupFile.(string)
		machine = saved.machine.(func() string)
	})
	f.env = map[string]string{}
	getenv = func(k string) string { return f.env[k] }
	stdout, stderr = &f.out, &f.errOut
	other := filepath.Join(f.root, "someone-else")
	os.Mkdir(other, 0o755)
	homeDir = func() (string, error) { return other, nil }
	lookPath = func(name string) (string, error) { return "", errNoProgram }
	procRoot = filepath.Join(f.root, "proc")
	os.Mkdir(procRoot, 0o755)
	etcDir = filepath.Join(f.root, "etc")
	os.Mkdir(etcDir, 0o755)
	osReleasePath = filepath.Join(etcDir, "os-release")
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		f.calls = append(f.calls, strings.Join(append([]string{name}, args...), " "))
		return result{Code: -1}, errNoProgram
	}
	sleep = func(time.Duration) {}
	interactive = func() bool { return false }
	warn = func(format string, a ...any) { f.warnings = append(f.warnings, format) }
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) rehash() {
	f.t.Helper()
	files := map[string]string{}
	filepath.WalkDir(f.bundle, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "release.json" {
			return nil
		}
		h, err := digest(p)
		must(f.t, err)
		files[rel(f.bundle, p)] = h
		return nil
	})
	f.release.Files = files
	f.saveRelease()
}

func (f *fixture) saveRelease() {
	b, err := json.Marshal(f.release)
	must(f.t, err)
	must(f.t, os.WriteFile(filepath.Join(f.bundle, "release.json"), b, 0o644))
}

// put 在套件放一個檔案並更新 release.json。
func (f *fixture) put(name, content string) {
	path := filepath.Join(f.bundle, name)
	must(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(f.t, os.WriteFile(path, []byte(content), 0o644))
	f.rehash()
}

// drop 從套件拿掉一個檔案並更新 release.json。
func (f *fixture) drop(name string) {
	must(f.t, os.Remove(filepath.Join(f.bundle, name)))
	f.rehash()
}

func (f *fixture) install() string {
	f.t.Helper()
	backup, err := Install(f.bundle, f.home, f.release)
	if err != nil {
		f.t.Fatalf("install：%v", err)
	}
	return backup
}

func (f *fixture) rollback(backup string) {
	f.t.Helper()
	if _, err := Rollback(f.home, backup, false); err != nil {
		f.t.Fatalf("rollback：%v", err)
	}
}

func (f *fixture) uninstall() []string {
	f.t.Helper()
	retained, err := Uninstall(realpath(f.home))
	if err != nil {
		f.t.Fatalf("uninstall：%v", err)
	}
	return retained
}

func (f *fixture) path(relative string) string { return filepath.Join(f.home, relative) }

func (f *fixture) read(relative string) string {
	f.t.Helper()
	b, err := os.ReadFile(f.path(relative))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) write(relative, content string) {
	f.t.Helper()
	p := f.path(relative)
	must(f.t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(f.t, os.WriteFile(p, []byte(content), 0o644))
}

func (f *fixture) exists(relative string) bool { return exists(f.path(relative)) }

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// snapshot 是家目錄裡備份以外每個檔案的內容（Python 測試的 before = {p: p.read_bytes() ...}）。
func (f *fixture) snapshot() map[string]string {
	out := map[string]string{}
	filepath.WalkDir(f.home, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == "backups" {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			out[rel(f.home, p)] = string(b)
		}
		return nil
	})
	return out
}

func (f *fixture) assertSnapshot(before map[string]string) {
	f.t.Helper()
	after := f.snapshot()
	var diff []string
	for k, v := range before {
		if after[k] != v {
			diff = append(diff, k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			diff = append(diff, "+"+k)
		}
	}
	sort.Strings(diff)
	if len(diff) > 0 {
		f.t.Fatalf("檔案與先前不同：%v", diff)
	}
}

func assertErr(t *testing.T, err error, pattern string) {
	t.Helper()
	if err == nil {
		t.Fatalf("預期錯誤 %q，卻成功了", pattern)
	}
	if !regexp.MustCompile(pattern).MatchString(err.Error()) {
		t.Fatalf("錯誤 %q 不符 %q", err, pattern)
	}
}

// failingCopy 讓 atomicCopy 在 fail 回傳 true 時失敗（Python 測試以 patch.object(installer, "atomic_copy") 注入）。
func failingCopy(t *testing.T, fail func(src, dst string) bool) {
	real := atomicCopy
	t.Cleanup(func() { atomicCopy = real })
	atomicCopy = func(src, dst string) error {
		if fail(src, dst) {
			return errors.New("disk full")
		}
		return real(src, dst)
	}
}

// stubRuntimeCheck 讓 RuntimeCheck 通過（Python 以 patch.object(installer, "runtime_check") 略過）：架構相符、
// 有 fcitx5、套件裡的程式與 ldd 都成功。其他外部程式照舊執行不了。
func stubRuntimeCheck(f *fixture) {
	f.release.Machine = machine()
	f.saveRelease()
	fallbackLook, fallbackRun := lookPath, run
	lookPath = func(name string) (string, error) {
		if name == "fcitx5" {
			return "/usr/bin/fcitx5", nil
		}
		return fallbackLook(name)
	}
	bundle := realpath(f.bundle)
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		if strings.HasPrefix(name, bundle+"/") || name == "ldd" && len(args) == 2 && args[0] == "-r" && strings.HasPrefix(args[1], bundle+"/") {
			f.calls = append(f.calls, strings.Join(append([]string{name}, args...), " "))
			return result{}, nil
		}
		return fallbackRun(timeout, name, args...)
	}
}
