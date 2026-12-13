package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// #406：符號上按 ↓ 的同組寫法對齊微軟注音全形模式的清單（2026-12-09 在 Windows 11 25H2 實測）。
// 以前 = + @ # $ % * | 不屬於任何一組，↓ 只列它自己；用微軟標點操作的人開不了符號選單，≠ ± 沒有按法打得出來。

var microsoftVariants = []struct {
	key  string
	full []string // 微軟注音全形模式的順序
}{
	{"=", []string{"＝", "≒", "≠", "≡", "≦", "≧", "﹦"}},
	{"+", []string{"＋", "±", "﹢"}},
	{"@", []string{"＠", "⊕", "⊙", "㊣", "﹫"}},
	{"#", []string{"＃", "﹟"}},
	{"$", []string{"＄", "€", "﹩", "￠", "￡", "￥"}},
	{"%", []string{"％", "﹪"}},
	{"*", []string{"＊", "×", "※", "╳", "﹡"}},
	{"|", []string{"｜", "↑", "↓", "∣", "∥", "︱", "︳", "︴"}},
}

// 組字中打的半形符號：↓ 第一個是它自己，接著是微軟的全形清單；選了之後再按 ↓ 回同一組，換得回半形。
func TestHalfwidthSymbolListsVariants(t *testing.T) {
	for _, c := range microsoftVariants {
		s := newSession()
		s.EmojiShortcut = "off"
		typeSyl(s, "ㄨㄛˇ")
		if snap := key(s, c.key); snap.Text() != "我"+c.key {
			t.Fatalf("%q 應照字面進組字區：%+v", c.key, snap)
		}
		key(s, proto.KeyDown)
		want := append([]string{c.key}, c.full...)
		if got := candidateTexts(s); !slices.Equal(got, want) {
			t.Fatalf("%q 上按 ↓ 應列出 %q，實際 %q", c.key, want, got)
		}
		pick := c.full[len(c.full)-1]
		if snap := pickText(t, s, pick); snap.Text() != "我"+pick || snap.Commit != "" {
			t.Fatalf("選 %q：%+v", pick, snap)
		}
		key(s, proto.KeyDown)
		if got := candidateTexts(s); len(got) != len(want) || got[0] != pick {
			t.Fatalf("%q 上按 ↓ 應回到同一組：%q", pick, got)
		}
		if snap := pickText(t, s, c.key); snap.Text() != "我"+c.key {
			t.Fatalf("應能換回半形 %q：%+v", c.key, snap)
		}
		if snap := key(s, proto.KeyEnter); snap.Commit != "我"+c.key {
			t.Fatalf("送出：%+v", snap)
		}
	}
}

// 微軟標點操作的全形模式（Shift＋空白）：全形字元在前、順序與選字鍵的號碼跟微軟注音一樣，半形原字元排最後。
func TestFullWidthSymbolVariantsMatchMicrosoftOrder(t *testing.T) {
	for _, c := range microsoftVariants {
		s := styleSession("microsoft")
		key(s, proto.KeyShiftSpace)
		typeSyl(s, "ㄨㄛˇ")
		if snap := key(s, c.key); snap.Text() != "我"+c.full[0] {
			t.Fatalf("全形模式 %q 應是 %q：%+v", c.key, c.full[0], snap)
		}
		key(s, proto.KeyDown)
		want := append(slices.Clone(c.full), c.key)
		if got := candidateTexts(s); !slices.Equal(got, want) {
			t.Fatalf("全形 %q 上按 ↓ 應列出 %q，實際 %q", c.full[0], want, got)
		}
	}
	// 回報的例子：全形模式打 = 後 ↓ 3 是 ≠（微軟注音同一個號碼）。
	s := styleSession("microsoft")
	key(s, proto.KeyShiftSpace)
	typeSyl(s, "ㄨㄛˇ")
	key(s, "=")
	key(s, proto.KeyDown)
	if snap := key(s, "3"); snap.Text() != "我≠" {
		t.Fatalf("↓ 3 應選 ≠：%+v", snap)
	}
}

// 中英混打：單獨一個符號鍵是待定的英數，↓ 原本只列它自己；現在跟沒開混打時一樣列同組符號。
// 字母、數字、注音鍵與兩鍵以上的待定按鍵照舊走混打的候選。沒在組字時 = + * % $ # @ | 交還應用程式（#408），只驗組字中。
func TestMixedLoneSymbolListsVariants(t *testing.T) {
	for _, c := range microsoftVariants {
		for _, before := range []string{"", "我"} {
			s := mixedSession()
			s.EmojiShortcut = "off"
			if before != "" {
				typeSyl(s, "ㄨㄛˇ")
			}
			if before == "" && mixedIdleSymbolKey(layout.Standard, []rune(c.key)[0]) {
				// #408：沒在組字的 = + * % $ # @ | 交還應用程式（Google 試算表的公式要它立刻送出），不留在組字區，也就沒有 ↓ 可按。
				if snap := key(s, c.key); snap.Handled || s.Composing() {
					t.Fatalf("混打沒在組字的 %q 應交還應用程式：%+v", c.key, snap)
				}
				continue
			}
			if snap := key(s, c.key); snap.Text() != before+c.key || snap.Commit != "" {
				t.Fatalf("混打 %q＋%q：%+v", before, c.key, snap)
			}
			key(s, proto.KeyDown)
			want := append([]string{c.key}, c.full...)
			if got := candidateTexts(s); !slices.Equal(got, want) {
				t.Fatalf("混打 %q＋%q 上按 ↓ 應列出 %q，實際 %q", before, c.key, want, got)
			}
			pick := c.full[1]
			if snap := pickText(t, s, pick); snap.Text() != before+pick || snap.Commit != "" {
				t.Fatalf("混打選 %q：%+v", pick, snap)
			}
			if snap := key(s, proto.KeyEnter); snap.Commit != before+pick {
				t.Fatalf("混打送出 %q：%+v", before+pick, snap)
			}
		}
	}
	// Esc 關掉候選後符號還在，接著打的字照常。
	s := mixedSession()
	s.EmojiShortcut = "off"
	typeSyl(s, "ㄨㄛˇ")
	key(s, "+")
	key(s, proto.KeyDown)
	key(s, proto.KeyEscape)
	typeSyl(s, "ㄨㄛˇ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "我+我" {
		t.Fatalf("關掉候選後接著打字：%+v", snap)
	}
	// 不是單獨的符號：照舊是混打的候選。
	for _, keys := range []string{"a", "/", "a=", "=a", "1+"} {
		s := mixedSession()
		s.EmojiShortcut = "off"
		for _, k := range keys {
			key(s, string(k))
		}
		key(s, proto.KeyDown)
		if s.cand != nil && !s.cand.mixed {
			t.Fatalf("%q 上按 ↓ 應照舊是混打的候選：%q", keys, candidateTexts(s))
		}
	}
}

// _ 的清單補上微軟有的 … ‥ 等寫法，原本九項的號碼不變；「…」「‥」的本組仍是刪節號組。
func TestDashListsEllipsisButKeepsHome(t *testing.T) {
	s := newSession()
	key(s, "_")
	key(s, proto.KeyDown)
	got := candidateTexts(s)
	if !slices.Equal(got[:9], []string{"——", "—", "―", "─", "－", "＿", "←", "→", "_"}) {
		t.Fatalf("原本九項的順序不能變：%q", got)
	}
	for _, want := range []string{"…", "‥", "–", "￣"} {
		if !slices.Contains(got, want) {
			t.Fatalf("_ 的清單應有 %q：%q", want, got)
		}
	}
	for _, sym := range []string{"…", "‥"} {
		if snap := pickText(t, s, sym); snap.Text() != sym {
			t.Fatalf("選 %q：%+v", sym, snap)
		}
		key(s, proto.KeyDown)
		if got := candidateTexts(s); got[0] != sym || !slices.Contains(got, "……") || slices.Contains(got, "——") {
			t.Fatalf("%q 上按 ↓ 應列刪節號組：%q", sym, got)
		}
		pickText(t, s, "……")
		key(s, proto.KeyEscape)
		key(s, proto.KeyBackspace)
		key(s, "_")
		key(s, proto.KeyDown)
	}
}

// 新增的各組排在最前面：同時列在舊組裡的符號，↓ 仍列原本那一組。
func TestSymbolHomesUnchangedByMicrosoftGroups(t *testing.T) {
	for _, c := range []struct{ sym, mate, not string }{
		{"↑", "←", "｜"},
		{"↓", "→", "｜"},
		{"〈", "（", "＜"},
		{"》", "）", "＞"},
		{"︿", "……", "＜"},
		{"—", "——", "～"},
		{"×", "＊", ""},
		{"↖", "＼", ""},
	} {
		alts := symbolAlternatives(c.sym)
		if alts[0] != c.sym || !slices.Contains(alts, c.mate) || c.not != "" && slices.Contains(alts, c.not) {
			t.Errorf("%q 的同組：%q", c.sym, alts)
		}
	}
}

// 括號組補了微軟清單裡的直排與小寫括號；改選時另一半照 #386 跟著換。
func TestAddedBracketsFollowPair(t *testing.T) {
	for _, c := range []struct{ pick, want string }{{"︵", "︵我︶"}, {"﹙", "﹙我﹚"}, {"︹", "︹我︺"}, {"﹛", "﹛我﹜"}} {
		s := pairSession(t, 1, "(", "我", ")")
		key(s, proto.KeyDown)
		if got := candidateTexts(s); !slices.Equal(got[:7], []string{"（", "〔", "【", "〈", "《", "［", "｛"}) {
			t.Fatalf("原本七項的順序不能變：%q", got)
		}
		if snap := pickText(t, s, c.pick); snap.Text() != c.want {
			t.Fatalf("選 %q 應是 %q：%+v", c.pick, c.want, snap)
		}
	}
}

// 半形的 = + 等列進符號選單的目錄（每個同組符號都要在選單裡），所以在它上面按 ↑ 會開選單、停在它的分頁。
func TestUpOnHalfwidthSymbolOpensItsTab(t *testing.T) {
	for _, c := range []struct{ key, tab string }{{"+", "數學"}, {"@", "標點"}} {
		s := newSession()
		typeSyl(s, "ㄨㄛˇ")
		key(s, c.key)
		if snap := key(s, proto.KeyUp); snap.Candidates == nil || symbolTab(s) != c.tab {
			t.Fatalf("%q 上按 ↑ 應開在 %s：%q %+v", c.key, c.tab, symbolTab(s), snap.Candidates)
		}
		if got := s.cand.items[s.cand.cursor].Entry.Surface; got != c.key {
			t.Fatalf("應反白 %q：%q", c.key, got)
		}
	}
}

// 微軟標點操作的全形模式：有同組寫法的符號鍵沒在組字時也留在組字區（跟微軟注音一樣），↓ 才換得到同組符號；
// Enter 送出。沒有同組寫法的全形數字、字母，以及新酷音參考的全形模式，照舊直接送出。
func TestMicrosoftFullWidthIdleSymbolStaysInComposition(t *testing.T) {
	for _, c := range microsoftVariants {
		s := styleSession("microsoft")
		key(s, proto.KeyShiftSpace)
		if snap := key(s, c.key); !snap.Handled || snap.Text() != c.full[0] || snap.Commit != "" {
			t.Fatalf("全形模式沒在組字時 %q 應留在組字區：%+v", c.key, snap)
		}
		key(s, proto.KeyDown)
		if got := candidateTexts(s); !slices.Equal(got, append(slices.Clone(c.full), c.key)) {
			t.Fatalf("%q 上按 ↓：%q", c.full[0], got)
		}
		pick := c.full[1]
		if snap := pickText(t, s, pick); snap.Text() != pick || snap.Commit != "" {
			t.Fatalf("選 %q：%+v", pick, snap)
		}
		if snap := key(s, proto.KeyEnter); snap.Commit != pick || snap.Text() != "" {
			t.Fatalf("Enter 送出 %q：%+v", pick, snap)
		}
	}
	// 不選字直接 Enter 送出全形字元；接著打字則一起留在組字區。
	s := styleSession("microsoft")
	key(s, proto.KeyShiftSpace)
	key(s, "=")
	if snap := key(s, proto.KeyEnter); snap.Commit != "＝" {
		t.Fatalf("Enter 送出：%+v", snap)
	}
	key(s, "+")
	typeSyl(s, "ㄨㄛˇ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "＋我" {
		t.Fatalf("接著打字一起送出：%+v", snap)
	}
	// 半形模式照舊交還應用程式。
	s = styleSession("microsoft")
	if snap := key(s, "+"); snap.Handled || snap.Text() != "" || snap.Commit != "" {
		t.Fatalf("半形模式沒在組字時 + 交還應用程式：%+v", snap)
	}
	// 新酷音參考的全形模式照舊直接送出。
	s = styleSession("chewing")
	key(s, proto.KeyShiftSpace)
	if snap := key(s, "+"); snap.Commit != "＋" || snap.Text() != "" {
		t.Fatalf("新酷音參考的全形模式照舊直接送出：%+v", snap)
	}
}

// 0.2.17 的 symbolGroups 原文。#406 只能在既有清單尾端補字：每個原本就有同組的符號，
// 按 ↓ 的清單要以 0.2.17 的清單開頭，號碼才不會變（閘門發現「–」換了組，在 ～ 上選了 – 換不回 ～）。
var symbolGroups0217 = [][]string{
	runes("「『﹁﹃“‘"), runes("」』﹂﹄”’"),
	runes("（〔【〈《［｛"), runes("）〕】〉》］｝"),
	runes("，、﹐､"), runes("。．｡⋯…"), runes("？！﹖﹗／/"), runes("：；﹕﹔"), runes("～〜—–－"), runes("＆&﹠"),
	{"……", "⋯⋯", "…", "⋯", "︿", "^"},
	{"——", "—", "―", "─", "－", "＿", "←", "→", "_"},
	runes("←→↑↓"),
	runes("ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄐㄑㄒㄓㄔㄕㄖㄗㄘㄙㄧㄨㄩㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥㄦˉˊˇˋ˙"),
}

func TestSymbolListsKeep0217ListsAsPrefix(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range symbolGroups0217 {
		for _, sym := range g {
			if seen[sym] {
				continue
			}
			seen[sym] = true
			var home []string
			for i := len(symbolGroups0217) - 1; i >= 0; i-- {
				if slices.Contains(symbolGroups0217[i], sym) {
					home = symbolGroups0217[i]
					break
				}
			}
			old := []string{sym}
			for _, item := range home {
				if item != sym {
					old = append(old, item)
				}
			}
			if got := symbolAlternatives(sym); len(got) < len(old) || !slices.Equal(got[:len(old)], old) {
				t.Errorf("%q 的清單要以 0.2.17 的 %q 開頭：%q", sym, old, got)
			}
		}
	}
}
