package session

import (
	"strings"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// IdleKeys 回報沒在組字、在注音模式時輸入法會處理的可見 ASCII 按鍵（0x21–0x7e，不含空白）：
// 注音鍵、標點、` 符號選單、= Emoji 選單，以及聲調鍵（沒開混打時單按＋空白是聲調符號，#135；混打時照字面留數字，#175）；
// 中英混打時另外加上 Shift＋字母（收進待定按鍵）。不是注音鍵也不是標點的符號（= + * % $ # @ |）混打開關都交還應用程式（#408）。
// 其餘按鍵（不是注音鍵的數字、沒開混打時的 Shift＋字母、@ 等）回 handled=false 交還應用程式。
//
// 給自己先決定閒置按鍵要不要交給核心的外殼（Windows 的 TestKeyDown）：答案依鍵盤排列與設定而不同（#183 許氏的
// 數字、- / 交還應用程式），由引擎回報，外殼不必各自維護每一種排列的按鍵表。session 的測試逐鍵比對實際的處理結果。
// 只看設定不看個別輸入框：敏感欄位不開 Emoji 選單，那時 = 照舊交還應用程式（外殼以前也是只看設定）。
func IdleKeys(l layout.Layout, mixedInput bool, emojiShortcut string) string {
	return IdleKeysFor(l, mixedInput, emojiShortcut, "both")
}

// IdleKeysFor 同 IdleKeys，另外看符號選單按鍵設定：設成只有 Shift＋' 時，
// 反引號沒在組字交還應用程式，不列入（微軟標點習慣的反引號前導不受影響，由引擎的風格清單處理）。
// Shift＋' 本身是標點鍵，各排列本來就列入。
func IdleKeysFor(l layout.Layout, mixedInput bool, emojiShortcut, symbolMenuKey string) string {
	if l == nil {
		l = layout.Standard
	}
	mixed := mixedInputActive(mixedInput, mixedLayout(l))
	_, equalsPhonetic := l.Symbol('=')
	var b strings.Builder
	for r := rune(0x21); r <= 0x7e; r++ {
		sym, phonetic := l.Symbol(r)
		_, punct := l.Punct(r)
		switch {
		case r == '`' && symbolMenuKey != "shift_apostrophe", punct:
		case layout.PinyinFamily(l) && zhuyin.PinyinLetter(r): // 漢語拼音的字母（#324）；數字只在拼音後面是聲調
		case r == '=' && emojiShortcut == "equals" && !equalsPhonetic:
		case mixed && mixedIdleSymbolKey(l, r): // #408：= + * % $ # @ | 跟混打關著時一樣交還應用程式（mixedKey）
			continue
		case mixed: // Shift＋字母收進待定按鍵（Google、API）
		case phonetic && (zhuyin.ClassOf(sym) != zhuyin.Tone || sym != zhuyin.Tone1):
		default:
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// FullWidthIdleKeys 回報全形（Shift＋空白切的字寬，#278）時沒在組字、注音模式會處理的可見 ASCII 按鍵。
// 全形時不是注音鍵也不是標點的鍵（@ # $ * + 數字，許氏的數字與 q）與 Shift＋字母打成全形字元（styleKey），
// 注音鍵與標點照半形時的規則（IdleKeys）。「Shift＋符號打半形」與微軟參考風格的半形原字元在全形時不適用，
// 所以從沒拿掉這些鍵的 IdleKeys 算起。數字鍵盤全形時一律打成全形字元，不在這份清單（外殼看字寬自己判斷）。
// 字寬是 session 的狀態：外殼依快照的 full_width 在這份與 IdleKeys 之間選。
func FullWidthIdleKeys(l layout.Layout, mixedInput bool, emojiShortcut string) string {
	if l == nil {
		l = layout.Standard
	}
	idle := IdleKeys(l, mixedInput, emojiShortcut)
	var b strings.Builder
	for r := rune(0x21); r <= 0x7e; r++ {
		_, phonetic := l.Symbol(r)
		_, punct := l.Punct(r)
		if r >= 'A' && r <= 'Z' || !phonetic && !punct || strings.ContainsRune(idle, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mixedIdleSymbolKey：可見 ASCII 符號裡不是注音鍵、不是標點、也不是字母數字的鍵（標準排列的 = + * % $ # @ |）。
// 混打下沒在組字時交還應用程式（mixedIdleSymbol，#408）。
func mixedIdleSymbolKey(l layout.Layout, r rune) bool {
	if r <= ' ' || r > '~' || r == '`' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
		return false
	}
	if _, phonetic := l.Symbol(r); phonetic {
		return false
	}
	_, punct := l.Punct(r)
	return !punct
}
