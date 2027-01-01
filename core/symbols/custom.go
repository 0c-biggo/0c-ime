package symbols

import (
	"strings"
	"unicode/utf8"
)

// Common 是 Shift＋' 開符號選單時的預設第一頁：原始定義的「；」打頭，後面是方向鍵符號。
// 反引號入口不列這一頁，照舊從「最近」或「標點」開。項目都在 Tabs 裡，ID 照目錄。
var Common = Tab{"常用", []string{"；", "←", "→", "↑", "↓", "↖", "↗", "↘", "↙"}}

// CustomIDBase 是 symbols.txt 自訂項目的候選 ID 起點，與目錄 ID（IDBase）分開。
// 自訂項目依它在檔案裡的序號（跨分頁累計）編號；同一份檔案重開選單 ID 不變。
const CustomIDBase = 4 << 20

// symbols.txt 的上限：超過就整份不用，退回內建目錄（同格式壞掉）。
const (
	maxCustomTabs  = 64
	maxCustomItems = 4096
	maxCustomRunes = 128 // 單一項目（慣用詞句）的字元數上限
	maxCustomName  = 32  // 分類名的字元數上限
)

// Parse 解析 symbols.txt 的內容：一行一個分類，「分類名: 項目 項目」，
// 項目以半形空格（U+0020）分隔；全形空白（U+3000）是文字的一部分，不切分，
// 所以項目可以是含全形空白的慣用詞句。# 開頭的行是註解，空白行略過。
// 分類順序就是選單分頁順序，項目順序就是選單順序。
//
// 檔案空白、只有註解，或任何一行格式不對（沒有冒號、沒有項目、分類名重複或
// 與「最近」同名、含控制字元、不是有效的 UTF-8、超過上限），都回傳 ok=false，
// 呼叫端退回內建目錄。分隔只認半形空格，不用 strings.Fields：
// 那會把全形空白也切掉。
func Parse(data []byte) (tabs []Tab, ok bool) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	if !utf8.ValidString(text) {
		return nil, false
	}
	total := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.Trim(line, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		name, rest, found := cutCategory(line)
		if !found {
			return nil, false
		}
		name = strings.Trim(name, " ")
		if name == "" || name == Recent || utf8.RuneCountInString(name) > maxCustomName || hasControl(name) {
			return nil, false
		}
		for _, tab := range tabs {
			if tab.Name == name {
				return nil, false
			}
		}
		var items []string
		for _, item := range strings.Split(rest, " ") {
			if item == "" {
				continue // 連續半形空格與行尾半形空格不產生空項目
			}
			if utf8.RuneCountInString(item) > maxCustomRunes || hasControl(item) {
				return nil, false
			}
			items = append(items, item)
		}
		if len(items) == 0 {
			return nil, false
		}
		total += len(items)
		if len(tabs) >= maxCustomTabs || total > maxCustomItems {
			return nil, false
		}
		tabs = append(tabs, Tab{name, items})
	}
	if len(tabs) == 0 {
		return nil, false
	}
	return tabs, true
}

// cutCategory 切出分類名與項目區：冒號可以是半形「:」或全形「：」，取先出現的那個。
func cutCategory(line string) (name, rest string, ok bool) {
	half := strings.Index(line, ":")
	full := strings.Index(line, "：")
	switch {
	case half < 0 && full < 0:
		return "", "", false
	case full < 0 || half >= 0 && half < full:
		return line[:half], line[half+1:], true
	default:
		return line[:full], line[full+len("："):], true
	}
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// LocateIn 在自訂分頁裡找項目所在的分頁與位置；不在裡面時 ok 為 false。
func LocateIn(tabs []Tab, text string) (tab, index int, ok bool) {
	for t, tb := range tabs {
		for i, item := range tb.Items {
			if item == text {
				return t, i, true
			}
		}
	}
	return 0, 0, false
}

// CustomID 是自訂分頁裡第 tab 頁第 index 項的候選 ID。
func CustomID(tabs []Tab, tab, index int) int {
	n := index
	for _, tb := range tabs[:tab] {
		n += len(tb.Items)
	}
	return CustomIDBase + n
}
