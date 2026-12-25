//go:build linux

package linuxinstall

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// withoutIBusSource 把靈犀注音從 GNOME 輸入來源清單（gsettings 的文字形式）拿掉；其他來源與順序不動。
func withoutIBusSource(sources string) string {
	for _, source := range ibusSources {
		for _, old := range []string{", " + source, source + ", ", source} {
			sources = strings.ReplaceAll(sources, old, "")
		}
	}
	return sources
}

// readReplace 讀文字檔，不是 UTF-8 的位元組換成 U+FFFD（Python 的 errors="replace"）。
func readReplace(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.ToValidUTF8(string(raw), "�"), nil
}

// assigns：environment 檔案有沒有設定 name。
func assigns(path, name string) bool {
	text, err := readReplace(path)
	if err != nil {
		return false
	}
	for _, line := range splitLines(text, false) {
		if strings.HasPrefix(pyLstrip(strings.TrimPrefix(pyStrip(line), "export ")), name+"=") {
			return true
		}
	}
	return false
}

// userAssigns：使用者或系統自己在 environment.d／/etc/environment 指定了 name（不算我們的檔案）。
func userAssigns(home, name string) (bool, error) {
	ours := map[string]bool{}
	for _, p := range ibusToolkitEnv {
		d, err := destination(home, p.src)
		if err != nil {
			return false, err
		}
		ours[d] = true
	}
	files := []string{filepath.Join(etcDir, "environment")}
	system, _ := filepath.Glob(filepath.Join(etcDir, "environment.d", "*.conf"))
	sort.Strings(system)
	user, _ := filepath.Glob(filepath.Join(home, ".config/environment.d", "*.conf"))
	sort.Strings(user)
	files = append(append(files, system...), user...)
	for _, f := range files {
		if !ours[f] && assigns(f, name) {
			return true, nil
		}
	}
	return false, nil
}

// withoutSessionBlock 去掉 ~/.xsessionrc 裡 0c-ibus register 寫的那一段；找不到完整的開頭、結尾標記時不動。
func withoutSessionBlock(text string) string {
	start := strings.Index(text, ibusSessionBegin)
	if start < 0 {
		return text
	}
	rel := strings.Index(text[start:], ibusSessionEnd)
	if rel < 0 {
		return text
	}
	end := start + rel + len(ibusSessionEnd)
	if strings.HasPrefix(text[end:], "\n") {
		end++
	}
	return text[:start] + text[end:]
}

func removeSessionBlock(home string) error {
	path := filepath.Join(home, ibusSessionRC)
	real := realpath(path) // 使用者把設定檔連到別處時改那個檔案，連結保留
	raw, err := os.ReadFile(real)
	if err != nil || !utf8.Valid(raw) {
		return nil
	}
	text := string(raw)
	rest := withoutSessionBlock(text)
	if rest == text {
		return nil
	}
	if pyStrip(rest) == "" {
		return os.Remove(real)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(real), filepath.Base(real)+".0c-new")
	if err = os.WriteFile(tmp, []byte(rest), 0o666); err != nil {
		return err
	}
	if err = os.Chmod(tmp, fi.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp, real)
}

// removeCacheDropIns 移除 0c-ibus 讓 IBus 略過系統登錄快取的 systemd 設定（cmd/0c-ibus/cache.go），只動帶標記的檔案。
func removeCacheDropIns(home string) error {
	for _, unit := range ibusUnits {
		d, err := destination(home, ".config/systemd/user/"+unit+".d/"+product.ID+"-ibus.conf")
		if err != nil {
			return err
		}
		if b, err := os.ReadFile(d); err != nil || !strings.HasPrefix(string(b), "# "+product.ID+"-ibus：") {
			continue
		}
		if err = os.Remove(d); err != nil && !os.IsNotExist(err) {
			return err
		}
		os.Remove(filepath.Dir(d)) // 還有別的 drop-in 時刪不掉，留著
	}
	return nil
}

// ibusUnregister 撤銷 0c-ibus register：刪元件檔、環境檔（含 ~/.xsessionrc 裡我們那一段）與 IBus 登錄快取，
// 並從 GNOME／Cinnamon 輸入來源移除。
//
// 與 cmd/0c-ibus 的 unregister 做同樣的事；這裡不依賴外殼程式，回復到沒有它的版本後也能清。只刪內容確認是靈犀注音的
// 元件檔；GTK_IM_MODULE／QT_IM_MODULES 只在我們的檔案有這項設定、其他 environment 檔案也沒指定時才清。
// gsettings／systemd 只在安裝的就是目前使用者時才動。
func ibusUnregister(home string) (bool, error) {
	component, err := destination(home, ibusComponent)
	if err != nil {
		return false, err
	}
	if !isFile(component) {
		return false, nil
	}
	text, err := readReplace(component)
	if err != nil {
		return false, err
	}
	if !strings.Contains(text, ibusComponentName) {
		return false, nil
	}
	var ours []string
	for _, p := range ibusToolkitEnv {
		d, err := destination(home, p.src)
		if err != nil {
			return false, err
		}
		if !assigns(d, p.dst) {
			continue
		}
		mine, err := userAssigns(home, p.dst)
		if err != nil {
			return false, err
		}
		if !mine {
			ours = append(ours, p.dst)
		}
	}
	if err = os.Remove(component); err != nil {
		return false, err
	}
	for _, relative := range append(append([]string{}, ibusEnv...), ibusCache) {
		d, err := destination(home, relative)
		if err != nil {
			return false, err
		}
		if err = os.Remove(d); err != nil && !os.IsNotExist(err) {
			return false, err
		}
	}
	if err = removeSessionBlock(home); err != nil {
		return false, err
	}
	if err = removeCacheDropIns(home); err != nil {
		return false, err
	}
	if sameHome(home) {
		func() {
			for _, schema := range ibusSourceSchemas {
				current, err := run(10*time.Second, "gsettings", "get", schema, "sources")
				if err != nil {
					return
				}
				before := pyStrip(current.Stdout)
				if after := withoutIBusSource(before); current.Code == 0 && after != before {
					if _, err := run(10*time.Second, "gsettings", "set", schema, "sources", after); err != nil {
						return
					}
				}
			}
			// 另一套（靈犀注音或靈犀字根）還登錄在 IBus 時共用同一個元件目錄與輸入模組設定，環境變數留著。
			if !otherIBusRegistered(home) {
				for _, name := range append([]string{"IBUS_COMPONENT_PATH"}, ours...) {
					if _, err := run(10*time.Second, "systemctl", "--user", "unset-environment", name); err != nil {
						return
					}
				}
			}
			if _, err := run(10*time.Second, "systemctl", "--user", "daemon-reload"); err != nil {
				return
			}
			// 執行中的 ibus-daemon 記著啟動時讀到的元件；重新啟動才不再列出靈犀注音（沒在執行就不啟動）。
			for _, unit := range ibusUnits {
				if _, err := run(30*time.Second, "systemctl", "--user", "try-restart", unit); err != nil {
					return
				}
			}
		}() // 沒有桌面工作階段：檔案已刪，下次登入就不會再出現
	}
	return true, nil
}

// otherIBusRegistered：這位使用者也把同一份原始碼的另一套輸入法登錄到 IBus。
func otherIBusRegistered(home string) bool {
	for _, id := range product.Others() {
		if isFile(filepath.Join(home, ".local/share/ibus/component", id+".xml")) {
			return true
		}
	}
	return false
}

// ibusOrphaned：IBus 登錄還在，但外殼程式已不在（回復到沒有 IBus 外殼的版本）。
func ibusOrphaned(home string) bool {
	return isFile(filepath.Join(home, ibusComponent)) && !isFile(filepath.Join(home, optionalDst("bin/"+product.ID+"-ibus")))
}
