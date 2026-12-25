// Package releasenotes 讀官網清單（feeds/<feed>-site.json）裡各版的公開摘要，整理成設定程式更新頁列的
// 「新版內容」（#410）：依項目開頭的平台前綴分成「所有系統」與「這個系統」兩組，別的系統的項目不列。
//
// 平台前綴只是 CHANGELOG 公開摘要的寫作慣例，清單裡沒有欄位。認前綴的規則只有這一份：0c-update 顯示時用它，
// 發布檢查（0c-release notes-lint，由 scripts/site_manifest.py 呼叫）也用它，所以寫了認不得的變體會在發布前被擋下，
// 不會到了使用者那裡才被當成通用項目列給所有系統。
//
// 官網清單沒有簽章：內容只當純文字，限制版本數、每版項目數、每項長度與總大小，去掉控制字元。更新的判斷與下載
// 仍然只看簽署過的索引，這裡的任何失敗都只是「不顯示」。
package releasenotes

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 平台以 GOOS 的寫法識別。
const (
	Windows = "windows"
	MacOS   = "darwin"
	Linux   = "linux"
)

// SystemName 是分組標題用的系統名稱；不認得的平台回空字串（只列通用項目）。
func SystemName(goos string) string {
	switch goos {
	case Windows:
		return "Windows"
	case MacOS:
		return "macOS"
	case Linux:
		return "Linux"
	}
	return ""
}

// platformNames 是前綴裡的平台名稱（不分大小寫；長的先比，macOS 不會被當成 Mac 加 OS）。
var platformNames = []struct{ text, os string }{
	{"windows", Windows}, {"macos", MacOS}, {"linux", Linux}, {"mac", MacOS},
}

// bareQualifiers 是平台名稱後面不加括號就能寫的限定詞。只有已經發布過的寫法（Linux GNOME、Linux KDE Plasma（Wayland）、
// Linux 系統安裝）；新的限定詞一律寫在全形括號裡（Linux（IBus）：），括號裡的字不限。
var bareQualifiers = []string{"KDE Plasma", "GNOME", "系統安裝"}

// separators 是一個項目同時標兩個以上平台時的分隔：Windows、Linux：／Linux／Windows：／Windows 與 Mac：。
var separators = []string{"、", "／", "/", "與", "和", "及"}

// maxQualifier 是括號裡限定詞的長度上限（字）。
const maxQualifier = 30

// Term 是前綴裡的一個平台，以及只適用於它的限定詞（Linux（IBus）的 IBus；沒有時是空字串）。
type Term struct {
	OS        string
	Qualifier string
}

// Scope 是一個項目的適用範圍。Terms 為空表示所有系統，Body 是整個項目；否則 Body 是前綴之後的內容。
type Scope struct {
	Terms []Term
	Body  string
}

// For 回報這個項目在 goos 上要不要列、列在哪一組、顯示什麼字。
// 通用項目：system 為 false、text 是原文。這個系統的項目：system 為 true，text 去掉平台名稱（已經在組名裡），
// 只留限定詞（「IBus：在 VS Code 的終端機…」）。別的系統的項目：show 為 false。
func (s Scope) For(goos string) (text string, system, show bool) {
	if len(s.Terms) == 0 {
		return s.Body, false, true
	}
	for _, t := range s.Terms {
		if t.OS != goos {
			continue
		}
		if t.Qualifier != "" {
			return t.Qualifier + "：" + s.Body, true, true
		}
		return s.Body, true, true
	}
	return "", false, false
}

// Classify 認項目開頭的平台前綴。前綴的寫法（[] 是可省略的部分）：
//
//	平台[ 限定詞][（說明）][、平台…]：內容
//
// 平台是 Windows、macOS、Mac、Linux；分隔是 、 ／ 與 和 及；冒號是全形「：」（半形也認）。不符合的一律是通用項目。
func Classify(item string) Scope {
	if terms, body, ok := parsePrefix(item); ok {
		return Scope{Terms: terms, Body: body}
	}
	return Scope{Body: item}
}

func parsePrefix(item string) ([]Term, string, bool) {
	rest := item
	var terms []Term
	for {
		rest = strings.TrimLeft(rest, " \u3000")
		os, after, ok := cutName(rest)
		if !ok {
			return nil, "", false
		}
		rest = after
		var parts []string
		if trimmed := strings.TrimLeft(rest, " \u3000"); trimmed != rest {
			for _, q := range bareQualifiers {
				if strings.HasPrefix(trimmed, q) {
					parts, rest = append(parts, q), trimmed[len(q):]
					break
				}
			}
		}
		trimmed := strings.TrimLeft(rest, " \u3000")
		for _, pair := range [][2]string{{"（", "）"}, {"(", ")"}} {
			if !strings.HasPrefix(trimmed, pair[0]) {
				continue
			}
			inner, after, found := strings.Cut(trimmed[len(pair[0]):], pair[1])
			inner = strings.TrimSpace(inner)
			if !found || inner == "" || utf8.RuneCountInString(inner) > maxQualifier || strings.ContainsAny(inner, "（）()：:\n") {
				return nil, "", false
			}
			if len(parts) > 0 { // KDE Plasma（Wayland）：照原樣留著括號
				parts[0] += "（" + inner + "）"
			} else {
				parts = append(parts, inner)
			}
			rest = after
			break
		}
		term := Term{OS: os, Qualifier: strings.Join(parts, "")}
		if !hasOS(terms, os) {
			terms = append(terms, term)
		}
		rest = strings.TrimLeft(rest, " \u3000")
		if body, ok := cutAny(rest, "：", ":"); ok {
			body = strings.TrimLeft(body, " \u3000")
			if body == "" {
				return nil, "", false
			}
			return terms, body, true
		}
		after, ok = cutAny(rest, separators...)
		if !ok {
			return nil, "", false
		}
		rest = after
	}
}

func hasOS(terms []Term, os string) bool {
	for _, t := range terms {
		if t.OS == os {
			return true
		}
	}
	return false
}

func cutAny(s string, prefixes ...string) (string, bool) {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return s[len(p):], true
		}
	}
	return "", false
}

// cutName 認開頭的平台名稱；後面緊接英數字的不算（Macintosh、Windows11、LinuxMint）。
func cutName(s string) (os, rest string, ok bool) {
	for _, n := range platformNames {
		if len(s) < len(n.text) || !strings.EqualFold(s[:len(n.text)], n.text) {
			continue
		}
		rest = s[len(n.text):]
		if rest != "" && isWordByte(rest[0]) {
			continue
		}
		return n.os, rest, true
	}
	return "", "", false
}

func isWordByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// platformWords 是「看起來在說某個平台」的字（小寫、整個英數詞比對）：平台名稱與只有某個平台才有的桌面、輸入法框架。
// 項目開頭到第一個冒號之間有這些字、卻不是 Classify 認得的前綴時，發布檢查要擋下（見 Lint）。
var platformWords = map[string]bool{
	"windows": true, "win10": true, "win11": true,
	"macos": true, "mac": true, "osx": true,
	"linux": true, "ubuntu": true, "debian": true, "fedora": true,
	"gnome": true, "kde": true, "plasma": true, "wayland": true, "x11": true,
	"ibus": true, "fcitx": true, "fcitx5": true,
}

// lintHead 是檢查「像不像平台前綴」時看的範圍：項目開頭到第一個冒號，最多這麼多字。
const lintHead = 40

// looksLikePlatformPrefix：項目開頭到第一個冒號是一小段沒有標點與引號的字（也就是標題式的前綴），而且提到某個平台。
// 「Windows、Mac 選單的「自動更新」改叫「更新方式：…」」的冒號在引號裡，不算前綴。
func looksLikePlatformPrefix(item string) bool {
	head, n := "", 0
	for i, r := range item {
		if r == '：' || r == ':' {
			head = item[:i]
			break
		}
		if n++; n > lintHead {
			return false
		}
	}
	if head == "" || strings.ContainsAny(head, "，。！？「」『』\n") {
		return false
	}
	word := []byte{}
	flush := func() bool {
		hit := platformWords[strings.ToLower(string(word))]
		word = word[:0]
		return hit
	}
	for i := 0; i < len(head); i++ {
		if isWordByte(head[i]) {
			word = append(word, head[i])
		} else if flush() {
			return true
		}
	}
	return flush()
}

// LintFrom 是第一個會在設定程式裡顯示更新內容的版本。更早的版本不會被任何一版的設定程式列出來（它只列目前這一版
// 與之後的版本），已經發布的文字也不回頭改，所以 Lint 不檢查它們；Classify 照樣認得它們用過的前綴寫法。
var LintFrom = product.Since("0.2.19")

// Problem 是發布檢查擋下的一個項目。
type Problem struct {
	Version string
	Item    string
	Reason  string
}

func (p Problem) String() string {
	return fmt.Sprintf("%s：%s\n    %s", p.Version, p.Reason, p.Item)
}

// Lint 檢查公開摘要的項目，回傳要擋下的問題（沒有時為空）：
//   - 開頭像平台前綴、卻不是 Classify 認得的寫法：設定程式會把它當成通用項目列給所有系統。
//   - 超過設定程式的上限（每項 MaxItemRunes 字、每版 MaxItems 項）：會被截掉。
//
// 版本比 LintFrom 舊的不檢查；版本號不合法的（例如「未發布」）一律檢查。
func Lint(entries []Entry) []Problem {
	var out []Problem
	for _, e := range entries {
		if order, err := update.CompareVersion(e.Version, LintFrom); err == nil && order < 0 {
			continue
		}
		if len(e.Items) > MaxItems {
			out = append(out, Problem{e.Version, fmt.Sprintf("（共 %d 項）", len(e.Items)), fmt.Sprintf("公開摘要超過 %d 項，設定程式只列前 %d 項", MaxItems, MaxItems)})
		}
		for _, item := range e.Items {
			text := cleanText(item, 0) // 設定程式看到的字：行內連結只留文字
			if n := utf8.RuneCountInString(text); n > MaxItemRunes {
				out = append(out, Problem{e.Version, item, fmt.Sprintf("這一項有 %d 字，設定程式最多顯示 %d 字", n, MaxItemRunes)})
			}
			if len(Classify(text).Terms) == 0 && looksLikePlatformPrefix(text) {
				out = append(out, Problem{e.Version, item, "開頭像平台前綴，但不是認得的寫法（Windows：／macOS：／Linux：，可用「、」並列，限定詞寫在全形括號裡，例如 Linux（IBus）：）；這樣寫會被當成所有系統的項目"})
			}
		}
	}
	return out
}
