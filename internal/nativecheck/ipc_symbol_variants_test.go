//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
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
		s := openBox(t, sessiontest.Basic, ipcNoEmoji)
		s.reading("ㄨㄛˇ")
		if snap := s.key(c.key); snap.Text() != "我"+c.key {
			t.Fatalf("%q 應照字面進組字區：%+v", c.key, snap)
		}
		s.key(proto.KeyDown)
		want := append([]string{c.key}, c.full...)
		if got := symbolChoices(s); !slices.Equal(got, want) {
			t.Fatalf("%q 上按 ↓ 應列出 %q，實際 %q", c.key, want, got)
		}
		pick := c.full[len(c.full)-1]
		if snap := pickSymbol(t, s, pick); snap.Text() != "我"+pick || snap.Commit != "" {
			t.Fatalf("選 %q：%+v", pick, snap)
		}
		s.key(proto.KeyDown)
		if got := symbolChoices(s); len(got) != len(want) || got[0] != pick {
			t.Fatalf("%q 上按 ↓ 應回到同一組：%q", pick, got)
		}
		if snap := pickSymbol(t, s, c.key); snap.Text() != "我"+c.key {
			t.Fatalf("應能換回半形 %q：%+v", c.key, snap)
		}
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+c.key {
			t.Fatalf("送出：%+v", snap)
		}
	}
}

// 微軟標點操作的全形模式（Shift＋空白）：全形字元在前、順序與選字鍵的號碼跟微軟注音一樣，半形原字元排最後。
func TestFullWidthSymbolVariantsMatchMicrosoftOrder(t *testing.T) {
	for _, c := range microsoftVariants {
		s := styleBox(t, "microsoft", 0)
		s.key(proto.KeyShiftSpace)
		s.reading("ㄨㄛˇ")
		if snap := s.key(c.key); snap.Text() != "我"+c.full[0] {
			t.Fatalf("全形模式 %q 應是 %q：%+v", c.key, c.full[0], snap)
		}
		s.key(proto.KeyDown)
		want := append(slices.Clone(c.full), c.key)
		if got := symbolChoices(s); !slices.Equal(got, want) {
			t.Fatalf("全形 %q 上按 ↓ 應列出 %q，實際 %q", c.full[0], want, got)
		}
	}
	// 回報的例子：全形模式打 = 後 ↓ 3 是 ≠（微軟注音同一個號碼）。
	s := styleBox(t, "microsoft", 0)
	s.key(proto.KeyShiftSpace)
	s.reading("ㄨㄛˇ")
	s.key("=")
	s.key(proto.KeyDown)
	if snap := s.key("3"); snap.Text() != "我≠" {
		t.Fatalf("↓ 3 應選 ≠：%+v", snap)
	}
}

// 中英混打：單獨一個符號鍵是待定的英數，↓ 原本只列它自己；現在跟沒開混打時一樣列同組符號。
// 字母、數字、注音鍵與兩鍵以上的待定按鍵照舊走混打的候選。沒在組字時 = + * % $ # @ | 交還應用程式（#408），只驗組字中。
func TestMixedLoneSymbolListsVariants(t *testing.T) {
	for _, c := range microsoftVariants {
		for _, before := range []string{"", "我"} {
			s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcNoEmoji)
			if before != "" {
				s.reading("ㄨㄛˇ")
			}
			if before == "" {
				// #408：沒在組字的 = + * % $ # @ | 交還應用程式（Google 試算表的公式要它立刻送出），不留在組字區，也就沒有 ↓ 可按。
				if snap := s.key(c.key); snap.Handled || s.composing() {
					t.Fatalf("混打沒在組字的 %q 應交還應用程式：%+v", c.key, snap)
				}
				continue
			}
			if snap := s.key(c.key); snap.Text() != before+c.key || snap.Commit != "" {
				t.Fatalf("混打 %q＋%q：%+v", before, c.key, snap)
			}
			s.key(proto.KeyDown)
			want := append([]string{c.key}, c.full...)
			if got := symbolChoices(s); !slices.Equal(got, want) {
				t.Fatalf("混打 %q＋%q 上按 ↓ 應列出 %q，實際 %q", before, c.key, want, got)
			}
			pick := c.full[1]
			if snap := pickSymbol(t, s, pick); snap.Text() != before+pick || snap.Commit != "" {
				t.Fatalf("混打選 %q：%+v", pick, snap)
			}
			if snap := s.key(proto.KeyEnter); snap.Commit != before+pick {
				t.Fatalf("混打送出 %q：%+v", before+pick, snap)
			}
		}
	}
	// Esc 關掉候選後符號還在，接著打的字照常。
	s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcNoEmoji)
	s.reading("ㄨㄛˇ")
	s.key("+")
	s.key(proto.KeyDown)
	s.key(proto.KeyEscape)
	s.reading("ㄨㄛˇ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我+我" {
		t.Fatalf("關掉候選後接著打字：%+v", snap)
	}
	// 不是單獨的符號：照舊是混打的候選。
	for _, keys := range []string{"a", "/", "a=", "=a", "1+"} {
		s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcNoEmoji)
		for _, k := range keys {
			s.key(string(k))
		}
		s.key(proto.KeyDown)
		if c := s.last.Candidates; c != nil && (c.Length != 0 || len(c.Items) == 0 || !strings.HasSuffix(keys, c.Items[0].Text)) {
			t.Fatalf("%q 上按 ↓ 應照舊是混打的候選：%q", keys, symbolChoices(s))
		}
	}
}

// _ 的清單補上微軟有的 … ‥ 等寫法，原本九項的號碼不變；「…」「‥」的本組仍是刪節號組。
func TestDashListsEllipsisButKeepsHome(t *testing.T) {
	s := newSession(t)
	s.key("_")
	s.key(proto.KeyDown)
	got := symbolChoices(s)
	if !slices.Equal(got[:9], []string{"——", "—", "―", "─", "－", "＿", "←", "→", "_"}) {
		t.Fatalf("原本九項的順序不能變：%q", got)
	}
	for _, want := range []string{"…", "‥", "–", "￣"} {
		if !slices.Contains(got, want) {
			t.Fatalf("_ 的清單應有 %q：%q", want, got)
		}
	}
	for _, sym := range []string{"…", "‥"} {
		if snap := pickSymbol(t, s, sym); snap.Text() != sym {
			t.Fatalf("選 %q：%+v", sym, snap)
		}
		s.key(proto.KeyDown)
		if got := symbolChoices(s); got[0] != sym || !slices.Contains(got, "……") || slices.Contains(got, "——") {
			t.Fatalf("%q 上按 ↓ 應列刪節號組：%q", sym, got)
		}
		pickSymbol(t, s, "……")
		s.key(proto.KeyEscape)
		s.key(proto.KeyBackspace)
		s.key("_")
		s.key(proto.KeyDown)
	}
}

// 括號組補了微軟清單裡的直排與小寫括號；改選時另一半照 #386 跟著換。
func TestAddedBracketsFollowPair(t *testing.T) {
	for _, c := range []struct{ pick, want string }{{"︵", "︵我︶"}, {"﹙", "﹙我﹚"}, {"︹", "︹我︺"}, {"﹛", "﹛我﹜"}} {
		s := pairSession(t, 1, "(", "我", ")")
		s.key(proto.KeyDown)
		if got := symbolChoices(s); !slices.Equal(got[:7], []string{"（", "〔", "【", "〈", "《", "［", "｛"}) {
			t.Fatalf("原本七項的順序不能變：%q", got)
		}
		if snap := pickSymbol(t, s, c.pick); snap.Text() != c.want {
			t.Fatalf("選 %q 應是 %q：%+v", c.pick, c.want, snap)
		}
	}
}

// 半形的 = + 等列進符號選單的目錄（每個同組符號都要在選單裡），所以在它上面按 ↑ 會開選單、停在它的分頁。
func TestUpOnHalfwidthSymbolOpensItsTab(t *testing.T) {
	for _, c := range []struct{ key, tab string }{{"+", "數學"}, {"@", "標點"}} {
		s := newSession(t)
		s.reading("ㄨㄛˇ")
		s.key(c.key)
		if snap := s.key(proto.KeyUp); snap.Candidates == nil || symbolTab(s) != c.tab {
			t.Fatalf("%q 上按 ↑ 應開在 %s：%q %+v", c.key, c.tab, symbolTab(s), snap.Candidates)
		}
		if got := s.last.Candidates.Items[s.last.Candidates.Highlight].Text; got != c.key {
			t.Fatalf("應反白 %q：%q", c.key, got)
		}
	}
}

// 微軟標點操作的全形模式：有同組寫法的符號鍵沒在組字時也留在組字區（跟微軟注音一樣），↓ 才換得到同組符號；
// Enter 送出。沒有同組寫法的全形數字、字母，以及新酷音參考的全形模式，照舊直接送出。
func TestMicrosoftFullWidthIdleSymbolStaysInComposition(t *testing.T) {
	for _, c := range microsoftVariants {
		s := styleBox(t, "microsoft", 0)
		s.key(proto.KeyShiftSpace)
		if snap := s.key(c.key); !snap.Handled || snap.Text() != c.full[0] || snap.Commit != "" {
			t.Fatalf("全形模式沒在組字時 %q 應留在組字區：%+v", c.key, snap)
		}
		s.key(proto.KeyDown)
		if got := symbolChoices(s); !slices.Equal(got, append(slices.Clone(c.full), c.key)) {
			t.Fatalf("%q 上按 ↓：%q", c.full[0], got)
		}
		pick := c.full[1]
		if snap := pickSymbol(t, s, pick); snap.Text() != pick || snap.Commit != "" {
			t.Fatalf("選 %q：%+v", pick, snap)
		}
		if snap := s.key(proto.KeyEnter); snap.Commit != pick || snap.Text() != "" {
			t.Fatalf("Enter 送出 %q：%+v", pick, snap)
		}
	}
	// 不選字直接 Enter 送出全形字元；接著打字則一起留在組字區。
	s := styleBox(t, "microsoft", 0)
	s.key(proto.KeyShiftSpace)
	s.key("=")
	if snap := s.key(proto.KeyEnter); snap.Commit != "＝" {
		t.Fatalf("Enter 送出：%+v", snap)
	}
	s.key("+")
	s.reading("ㄨㄛˇ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "＋我" {
		t.Fatalf("接著打字一起送出：%+v", snap)
	}
	// 半形模式照舊交還應用程式。
	s = styleBox(t, "microsoft", 0)
	if snap := s.key("+"); snap.Handled || snap.Text() != "" || snap.Commit != "" {
		t.Fatalf("半形模式沒在組字時 + 交還應用程式：%+v", snap)
	}
	// 新酷音參考的全形模式照舊直接送出。
	s = styleBox(t, "chewing", 0)
	s.key(proto.KeyShiftSpace)
	if snap := s.key("+"); snap.Commit != "＋" || snap.Text() != "" {
		t.Fatalf("新酷音參考的全形模式照舊直接送出：%+v", snap)
	}
}

// #472：微軟全形英文的標點也能留在組字區，移回標點再按 ↓ 換同組符號。
func TestMicrosoftFullWidthEnglishPunctuation(t *testing.T) {
	s := styleBox(t, "microsoft", 0)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if a := s.key(","); a.Handled || a.Commit != "" {
		t.Fatalf("半形英文逗號應交給應用程式：%+v", a)
	}
	s.key(proto.KeyShiftSpace)
	for _, c := range []struct{ k, wide, pick string }{{",", "，", "、"}, {".", "．", "。"}} {
		if a := s.key(c.k); a.Text() != c.wide || a.Commit != "" {
			t.Fatalf("全形英文 %q 應可編輯：%+v", c.k, a)
		}
		if a := s.press(proto.KeyLeft, proto.KeyDown); a.Candidates == nil || len(a.Candidates.Items) < 2 || a.Candidates.Items[1].Text != c.pick {
			t.Fatalf("← ↓ 應可選 %q：%+v", c.pick, a.Candidates)
		}
		if a := s.key("2"); a.Text() != c.pick || a.Commit != "" || a.Candidates != nil {
			t.Fatalf("選 %q：%+v", c.pick, a)
		}
		if a := s.key(proto.KeyEnter); a.Commit != c.pick || a.Text() != "" {
			t.Fatalf("送出 %q：%+v", c.pick, a)
		}
	}
	if a := s.press(",", proto.KeyEscape); a.Text() != "" || a.Commit != "" {
		t.Fatalf("Esc 應取消標點：%+v", a)
	}
	if a := s.key("KP."); a.Text() != "" || a.Commit != "．" {
		t.Fatalf("數字鍵盤小數點仍直接送出：%+v", a)
	}
	s.press(",", "a")
	if a := s.send(proto.Request{Type: proto.Commit}); a.Commit != "，ａ" || a.Text() != "" {
		t.Fatalf("失焦時照順序提交：%+v", a)
	}
	s = styleBox(t, "chewing", 0)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if a := s.press(proto.KeyShiftSpace, ","); a.Text() != "" || a.Commit != "，" {
		t.Fatalf("新酷音參考仍直接送出：%+v", a)
	}
}
