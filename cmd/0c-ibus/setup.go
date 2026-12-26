//go:build linux

package main

// register／unregister：把 0c-ibus 接到目前使用者的 IBus，不需要 root。
//
// ibus-daemon 只讀 IBUS_COMPONENT_PATH（未設定時只有 /usr/share/ibus/component），而且優先使用
// ~/.cache/ibus/bus/registry 快取；快取只核對它當初看過的目錄，所以新增使用者目錄後要刪掉快取。
// 輸入來源、X11 工作階段的環境與重新啟動 ibus-daemon 見 desktop.go；GTK／Qt 改用 IBus 自己的輸入模組見 toolkit.go。

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/product"
)

const (
	componentFile = ".local/share/ibus/component/" + product.ID + ".xml"
	componentEnv  = ".config/environment.d/91-" + product.ID + "-ibus.conf"
	gtkModuleEnv  = ".config/environment.d/92-" + product.ID + "-ibus-gtk.conf"
	qtModuleEnv   = ".config/environment.d/93-" + product.ID + "-ibus-qt.conf"
	registryCache = ".cache/ibus/bus/registry"
)

func inputSource(engine string) string { return "('ibus', '" + engine + "')" }

func componentPath(home string) string {
	return "/usr/share/ibus/component:" + filepath.Join(home, ".local/share/ibus/component")
}

// writeFile 寫入內容不同的檔案；回報是否真的改了。
func writeFile(path, content string) (bool, error) {
	if old, err := os.ReadFile(path); err == nil && string(old) == content {
		return false, nil
	}
	return true, replaceFile(path, content)
}

func replaceFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var xkbName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// systemLayout 是系統的 X11 鍵盤配置（localectl），格式同 GNOME 的 xkb 來源 ID：配置或「配置+變體」。
func systemLayout() string {
	out, _ := exec.Command("localectl", "status").Output()
	layout, variant := "us", ""
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		v = strings.TrimSpace(strings.Split(v, ",")[0])
		switch {
		case !ok || !xkbName.MatchString(v):
		case k == "X11 Layout":
			layout = v
		case k == "X11 Variant":
			variant = v
		}
	}
	if variant != "" {
		return layout + "+" + variant
	}
	return layout
}

// withSource 把靈犀注音加到 GNOME 輸入來源清單最後，已經有就不動。
func withSource(cur, layout string) string {
	return withEngine(cur, layout, product.InputMethods[0].IBus)
}

// withEngine 把 engine 加到清單最後，已經有就不動。清單是空的時候 GNOME 以系統鍵盤配置為唯一來源，
// 先把它放進清單，才能切回原本的鍵盤。
func withEngine(cur, layout, engine string) string {
	source := inputSource(engine)
	if strings.Contains(cur, source) {
		return cur
	}
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(cur, "@a(ss) "), "["), "]"))
	if body == "" {
		return "[('xkb', '" + layout + "'), " + source + "]"
	}
	return "[" + body + ", " + source + "]"
}

func withoutSource(cur string) string {
	for _, m := range product.InputMethods {
		cur = withoutItem(cur, inputSource(m.IBus))
	}
	return cur
}

func withoutItem(cur, item string) string {
	for _, old := range []string{", " + item, item + ", ", item} {
		cur = strings.ReplaceAll(cur, old, "")
	}
	return cur
}

func register(want map[string]bool) error {
	home := os.Getenv("HOME")
	if home == "" {
		return errors.New("沒有 HOME")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("ibus-daemon"); err != nil {
		return errors.New("找不到 ibus-daemon；請先安裝 IBus")
	}
	_, statErr := os.Stat(filepath.Join(home, componentFile))
	registered := statErr == nil
	changed, err := writeFile(filepath.Join(home, componentFile), component(exe, home))
	if err != nil {
		return err
	}
	env := "# 讓 ibus-daemon 也讀使用者目錄的" + product.Name + "元件（系統元件仍在 /usr/share/ibus/component）。\n" +
		"IBUS_COMPONENT_PATH=/usr/share/ibus/component:${HOME}/.local/share/ibus/component\n"
	envChanged, err := writeFile(filepath.Join(home, componentEnv), env)
	if err != nil {
		return err
	}
	sessionChanged, err := syncSessionRC(home, true)
	if err != nil {
		return err
	}
	cacheChanged, err := syncCacheDropIns(home, true)
	if err != nil {
		return err
	}
	relogin, err := syncToolkits(home, want)
	if err != nil {
		return err
	}
	if registered && !changed && !envChanged && !sessionChanged && !cacheChanged {
		// 重跑安裝（修復排程）：已登錄且沒有變更時不重啟 IBus（會丟掉各程式正在組的字），
		// 也不把使用者自己移掉的輸入來源加回去。
		fmt.Println(product.Name + "已登錄在 IBus。")
		reloginNote(relogin)
		return nil
	}
	// 快取只核對當初看過的目錄，不刪掉就看不到新加入的使用者目錄。
	os.Remove(filepath.Join(home, registryCache))
	for _, n := range restartIBus(home, true) {
		fmt.Println(n)
	}
	if !product.Zigen { // 靈犀字根由使用者在設定程式選要加哪一種
		addSource()
	}
	fmt.Print("已登錄" + product.Name + "到 IBus。")
	if sourceSchema() != "" && !product.Zigen {
		fmt.Print("以 Super+空白鍵切換輸入來源。")
	}
	fmt.Println()
	if !gnome() && !needsSessionRC() {
		// 不是 Debian 系的 Xsession：不知道桌面從哪裡取得環境，請使用者自己加。
		fmt.Println("若重新登入後切換不到" + product.Name + "，請在登入時的環境設定 IBUS_COMPONENT_PATH=" + componentPath(home) + "（例如 ~/.xprofile）。")
	}
	reloginNote(relogin)
	return nil
}

// unregister 撤銷 register。與安裝器移除時的 ibusUnregister（internal/linuxinstall）做同樣的事：
// 只刪內容是靈犀注音的元件檔；GTK／Qt 的輸入設定只清我們設的（removeToolkits）。
func unregister() error {
	home := os.Getenv("HOME")
	component := filepath.Join(home, componentFile)
	if b, err := os.ReadFile(component); err == nil && !strings.Contains(string(b), "<name>"+componentName+"</name>") {
		return fmt.Errorf("%s 不是"+product.Name+"的元件檔，保留不動", component)
	}
	removeSource()
	if err := removeToolkits(home); err != nil {
		return err
	}
	if _, err := syncSessionRC(home, false); err != nil {
		return err
	}
	if _, err := syncCacheDropIns(home, false); err != nil {
		return err
	}
	for _, p := range []string{componentFile, componentEnv} {
		if err := os.Remove(filepath.Join(home, p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	os.Remove(filepath.Join(home, registryCache))
	for _, n := range restartIBus(home, false) {
		fmt.Println(n)
	}
	fmt.Println("已從 IBus 移除" + product.Name + "；GTK／Qt 輸入設定在重新登入後還原。")
	return nil
}
