//go:build linux

package linuxinstall

// 安裝時一併修改的桌面設定：Kimpanel 的留白修正、Fcitx5 介面的圖示偏好、addon 設定與舊版的搜尋路徑。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type change struct {
	path    string
	content []byte // nil：移除
}

func decodeUTF8(b []byte, what string) (string, error) {
	if !utf8.Valid(b) {
		return "", fmt.Errorf("%s 不是 UTF-8 文字", what)
	}
	return string(b), nil
}

func kimpanelBlock(content string) (string, bool) {
	if strings.Count(content, kimpanelStart) != 1 || strings.Count(content, kimpanelEnd) != 1 {
		return "", false
	}
	start := strings.Index(content, kimpanelStart)
	end := strings.Index(content, kimpanelEnd) + len(kimpanelEnd)
	if end <= start {
		return "", false
	}
	return content[start:end], true
}

// kimpanelRecordBody 是 make upgrade 與完整套件共用的修正片段紀錄（內容與舊版 install.py 逐位元組相同）。
func kimpanelRecordBody(snippet []byte) []byte {
	return []byte(fmt.Sprintf("{\n  \"schema\": 1,\n  \"snippet_sha256\": \"%s\"\n}\n", digestBytes(snippet)))
}

// pyEqualsOne：Python 的 metadata.get("schema") == 1（1、1.0 與 true 都算）。
func pyEqualsOne(v any) bool {
	switch x := v.(type) {
	case float64:
		return x == 1
	case bool:
		return x
	}
	return false
}

// ownedKimpanelSnippet：家目錄裡的修正片段確實是我們放的（雜湊與共用紀錄或舊收據相符）時回傳它的內容。
func ownedKimpanelSnippet(home string, installed map[string]any) (string, bool, error) {
	source, err := destination(home, optionalDst(kimpanelSpacing))
	if err != nil {
		return "", false, err
	}
	if !isFile(source) {
		return "", false, nil
	}
	record, err := destination(home, kimpanelRecord)
	if err != nil {
		return "", false, err
	}
	var expected any
	if isFile(record) {
		raw, err := os.ReadFile(record)
		if err != nil {
			return "", false, err
		}
		var metadata any
		if !utf8.Valid(raw) || json.Unmarshal(raw, &metadata) != nil {
			return "", false, nil
		}
		if m, ok := metadata.(map[string]any); ok && pyEqualsOne(m["schema"]) {
			expected = m["snippet_sha256"]
		}
	} else if files, ok := installed["files"].(map[string]any); ok {
		// 共用紀錄出現以前安裝的完整套件。
		expected = files[optionalDst(kimpanelSpacing)]
	}
	d, err := digest(source)
	if err != nil {
		return "", false, err
	}
	if s, ok := expected.(string); !ok || s != d {
		return "", false, nil
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		return "", false, err
	}
	text, err := decodeUTF8(raw, source)
	if err != nil {
		return "", false, err
	}
	return text, true, nil
}

// restoreKimpanelBlock 撤回一次加入或移除，保留無關的修改與延伸套件不明的更新。current 為 nil 表示檔案不存在。
func restoreKimpanelBlock(current, before, after []byte) ([]byte, error) {
	if current == nil {
		return nil, nil
	}
	content, err := decodeUTF8(current, kimpanelIndicator)
	if err != nil {
		return nil, err
	}
	b, err := decodeUTF8(before, kimpanelIndicator)
	if err != nil {
		return nil, err
	}
	a, err := decodeUTF8(after, kimpanelIndicator)
	if err != nil {
		return nil, err
	}
	beforeBlock, hasBefore := kimpanelBlock(b)
	afterBlock, hasAfter := kimpanelBlock(a)
	currentBlock, hasCurrent := kimpanelBlock(content)
	if hasAfter && afterBlock != "" && hasCurrent && currentBlock == afterBlock {
		return []byte(strings.Replace(content, afterBlock, beforeBlock, 1)), nil
	}
	if hasBefore && beforeBlock != "" && !(hasAfter && afterBlock != "") && !hasCurrent {
		if !strings.Contains(content, "0c compact brand icons") && strings.Count(content, kimpanelHook) == 1 &&
			strings.Contains(content, "this.mainIcon") && strings.Contains(content, "property.icon") {
			return []byte(strings.Replace(content, kimpanelHook, kimpanelHook+beforeBlock, 1)), nil
		}
	}
	return current, nil
}

func snippetBlock(snippet string) string {
	var b strings.Builder
	b.WriteString(kimpanelStart)
	for _, line := range splitLines(snippet, false) {
		b.WriteString("        " + line + "\n")
	}
	b.WriteString(kimpanelEnd)
	return b.String()
}

// warn 寫到標準錯誤；Command 換成它的輸出。
var warn = func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }

// kimpanelSpacingChanges 只修改認得的使用者 Kimpanel 接線；不認得的版本原樣保留。
func kimpanelSpacingChanges(home string, snippet *string, enabled bool) ([]change, error) {
	if snippet == nil {
		return nil, nil
	}
	path, err := destination(home, kimpanelIndicator)
	if err != nil {
		return nil, err
	}
	if !isFile(path) {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content, err := decodeUTF8(raw, path)
	if err != nil {
		return nil, err
	}
	old, hasOld := kimpanelBlock(content)
	block := snippetBlock(*snippet)
	if !enabled {
		if hasOld && old == block {
			return []change{{path, []byte(strings.Replace(content, block, "", 1))}}, nil
		}
		return nil, nil
	}
	if hasOld && old == block {
		return nil, nil
	}
	// 不覆蓋改過的修正，也不猜測別的延伸套件實作。
	if hasOld || strings.Contains(content, "0c compact brand icons") || strings.Count(content, kimpanelHook) != 1 {
		warn("警告：Kimpanel 結構或既有留白修正已變更，保留原檔。")
		return nil, nil
	}
	if !strings.Contains(content, "this.mainIcon") || !strings.Contains(content, "property.icon") {
		return nil, nil
	}
	return []change{{path, []byte(strings.Replace(content, kimpanelHook, kimpanelHook+block, 1))}}, nil
}

var preferLine = regexp.MustCompile(`^[\s\v\x1c-\x1f]*PreferTextIcon[\s\v\x1c-\x1f]*=`)
var preferValue = regexp.MustCompile(`^[\s\v\x1c-\x1f]*PreferTextIcon[\s\v\x1c-\x1f]*=(.*)`)

// textIconPreference 是頂層的 PreferTextIcon 值；沒有時 ok 為 false。
func textIconPreference(content string) (string, bool) {
	value, ok := "", false
	for _, line := range splitLines(content, false) {
		if strings.HasPrefix(pyLstrip(line), "[") {
			break
		}
		if m := preferValue.FindStringSubmatch(line); m != nil {
			value, ok = pyStrip(m[1]), true
		}
	}
	return value, ok
}

// withTextIconPreference 只修改頂層圖示偏好；保留其他設定、區段、註解及換行。value 為 nil 表示移除。
func withTextIconPreference(content string, value *string) string {
	lines := splitLines(content, true)
	var output []string
	found, root := false, true
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	for _, line := range lines {
		if root && strings.HasPrefix(pyLstrip(line), "[") {
			if !found && value != nil {
				output = append(output, "PreferTextIcon="+*value+newline)
				found = true
			}
			root = false
		}
		if root && preferLine.MatchString(line) {
			found = true
			if value != nil {
				ending := ""
				if strings.HasSuffix(line, "\r\n") {
					ending = "\r\n"
				} else if strings.HasSuffix(line, "\n") {
					ending = "\n"
				}
				output = append(output, "PreferTextIcon="+*value+ending)
			}
		} else {
			output = append(output, line)
		}
	}
	if !found && value != nil {
		if n := len(output); n > 0 && !strings.HasSuffix(output[n-1], "\n") && !strings.HasSuffix(output[n-1], "\r") {
			output[n-1] += newline
		}
		output = append(output, "PreferTextIcon="+*value+newline)
	}
	return strings.Join(output, "")
}

func strPtr(s string) *string { return &s }

func statusIconConfigChanges(home string) ([]change, error) {
	var changes []change
	for _, relative := range uiConfigs {
		path, err := destination(home, relative)
		if err != nil {
			return nil, err
		}
		before := []byte{}
		if exists(path) {
			if before, err = os.ReadFile(path); err != nil {
				return nil, err
			}
		}
		text, err := decodeUTF8(before, path)
		if err != nil {
			return nil, err
		}
		after := []byte(withTextIconPreference(text, strPtr("False")))
		if string(before) != string(after) {
			changes = append(changes, change{path, after})
		}
	}
	return changes, nil
}

var libraryLine = regexp.MustCompile(`^[\s\v\x1c-\x1f]*Library[\s\v\x1c-\x1f]*=`)

// addonConf 把 addon 設定的 Library 改成家目錄裡外殼的絕對路徑，Fcitx5 不必設定 FCITX_ADDON_DIRS 就找得到。
//
// 相對的 Library 只在 FCITX_ADDON_DIRS（未設定時是編譯時的系統目錄）裡找；絕對路徑則直接載入：5.1.7～5.1.12 的
// StandardPath::locateAll 先判斷 isAbsolutePath，5.1.13 起 StandardPaths 的 scanDirectories 遇到絕對路徑只看它本身。
// 原本的 FCITX_ADDON_DIRS 寫的是建置機的系統目錄，在 Fedora 等發行版會讓 Fcitx5 連自己的 addon 都找不到（#92）；
// D-Bus 啟動的 Fcitx5 也拿不到登入環境的變數（#93）。
func addonConf(content []byte, home string) ([]byte, error) {
	library := filepath.Join(home, addonLibrary)
	// Fcitx5 的 Library 以分號分隔多個函式庫，設定值的反斜線、引號與前後空白另有意義。
	if strings.ContainsAny(library, ";\"\\\n\r") || library != pyStrip(library) {
		return nil, fmt.Errorf("家目錄路徑含有 Fcitx5 設定無法表示的字元：%s", home)
	}
	text, err := decodeUTF8(content, addonConfSrc)
	if err != nil {
		return nil, err
	}
	lines := splitLines(text, true)
	var found []int
	for i, line := range lines {
		if libraryLine.MatchString(line) {
			found = append(found, i)
		}
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("外殼的 addon 設定應有一行 Library")
	}
	line := lines[found[0]]
	lines[found[0]] = "Library=" + library + line[len(strings.TrimRight(line, "\r\n")):]
	return []byte(strings.Join(lines, "")), nil
}

// userAddonDirs 是 FCITX_ADDON_DIRS 裡指向家目錄外殼目錄的寫法。家目錄可能是符號連結（例如 Fedora Silverblue 的
// /home → /var/home），兩種都認。
func userAddonDirs(home string) map[string]bool {
	return map[string]bool{"${HOME}/.local/lib/fcitx5": true, "$HOME/.local/lib/fcitx5": true,
		filepath.Join(home, ".local/lib/fcitx5"): true, filepath.Join(realpath(home), ".local/lib/fcitx5"): true}
}

func addonDirsParts(value string) []string {
	var out []string
	for _, part := range strings.Split(strings.Trim(pyStrip(value), "\"'"), ":") {
		if part == "" {
			continue
		}
		if trimmed := strings.TrimRight(part, "/"); trimmed != "" {
			part = trimmed
		}
		out = append(out, part)
	}
	return out
}

// obsoleteAddonDirs：FCITX_ADDON_DIRS 是舊版安裝器寫的（外殼的使用者目錄加上系統 addon 目錄），不是使用者自己加的目錄。
func obsoleteAddonDirs(value, home string) bool {
	user := userAddonDirs(home)
	parts := addonDirsParts(value)
	any, all := false, true
	for _, p := range parts {
		if user[p] {
			any = true
		} else if !systemAddonDirPattern.MatchString(p) {
			all = false
		}
	}
	return any && all
}

// addonEnvCleanup 移除舊版寫入的 FCITX_ADDON_DIRS 與它的註解；使用者自己的其他設定（含自訂 addon 目錄）保留。
func addonEnvCleanup(content, home string) string {
	lines := splitLines(content, true)
	ours := func(line string) bool {
		key, sep, value := partition(strings.TrimPrefix(pyStrip(line), "export "), "=")
		return sep != "" && pyStrip(key) == "FCITX_ADDON_DIRS" && obsoleteAddonDirs(value, home)
	}
	hit := false
	for _, line := range lines {
		if ours(line) {
			hit = true
			break
		}
	}
	if !hit {
		return content
	}
	var kept []string
	for _, line := range lines {
		if ours(line) {
			continue
		}
		comment := false
		for _, c := range oldAddonEnvComments {
			if strings.HasPrefix(pyLstrip(line), c) {
				comment = true
			}
		}
		if !comment {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}

// addonEnvChange：舊版的 90-0c.conf 要怎麼處理。不必改時回傳 nil；只剩空行與註解時 content 為 nil（移除）。
func addonEnvChange(home string) (*change, error) {
	if addonEnv == "" {
		return nil, nil
	}
	path, err := destination(home, addonEnv)
	if err != nil {
		return nil, err
	}
	if !isFile(path) {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content := string(raw) // surrogateescape：原樣保留不是 UTF-8 的位元組
	cleaned := addonEnvCleanup(content, home)
	if cleaned == content {
		return nil, nil
	}
	for _, line := range splitLines(cleaned, false) {
		if pyStrip(line) != "" && !strings.HasPrefix(pyLstrip(line), "#") {
			return &change{path, []byte(cleaned)}, nil
		}
	}
	return &change{path, nil}, nil
}
