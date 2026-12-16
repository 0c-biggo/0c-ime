//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/symbols"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestQuoteVariantsStayEditable(t *testing.T) {
	s := newSession(t)
	for _, c := range []struct{ key, want string }{{"[", "『"}, {"]", "』"}} {
		snap := s.key(c.key)
		if snap.Commit != "" {
			t.Fatal("符號鍵不應直接提交")
		}
		s.key(proto.KeyDown)
		snap = pickSymbol(t, s, c.want)
		if snap.Commit != "" || snap.Candidates != nil {
			t.Fatalf("選符號應關候選而不提交：%+v", snap)
		}
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "『』" || snap.Text() != "" {
		t.Fatalf("Enter 應一次提交兩個符號：%+v", snap)
	}
	if symbolStore(s).Total != 0 {
		t.Fatal("符號不能學成詞")
	}
}

// issue #46：中文狀態輸入 & 是全形的＆，與其他標點一樣留在組字區；要半形時按 ↓ 重選。
func TestAmpersandIsFullWidthInChineseMode(t *testing.T) {
	s := newSession(t)
	snap := s.key("&")
	if !snap.Handled || snap.Text() != "＆" || snap.Commit != "" {
		t.Fatalf("空組字時 & 應成為組字區的 ＆：%+v", snap)
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "＆" {
		t.Fatalf("Enter 應提交全形 ＆：%+v", snap)
	}

	s.reading("ㄨㄛˇ")
	s.key("&")
	s.reading("ㄔ")
	if snap = s.key(proto.KeyEnter); snap.Commit != "我＆吃" {
		t.Fatalf("中文之間的 & 應是全形：%+v", snap)
	}
	if symbolStore(s).Uni["＆"] != 0 {
		t.Fatal("符號不能學成詞")
	}

	s.key("&")
	s.key(proto.KeyDown)
	if snap = pickSymbol(t, s, "&"); snap.Text() != "&" || snap.Commit != "" {
		t.Fatalf("在 ＆ 上按 ↓ 應能換回半形 &：%+v", snap)
	}
}

// issue #148：標準排列的 / 是 ㄥ，打不出斜線；Shift＋/ 的「？」按 ↓ 可換全形「／」與半形「/」，符號選單也有「／」。
func TestQuestionMarkGroupOffersSlash(t *testing.T) {
	for _, want := range []string{"／", "/"} {
		s := newSession(t)
		if snap := s.key("?"); snap.Text() != "？" {
			t.Fatalf("Shift＋/ 應是全形問號：%+v", snap)
		}
		s.key(proto.KeyDown)
		if snap := pickSymbol(t, s, want); snap.Text() != want || snap.Commit != "" {
			t.Fatalf("在 ？ 上按 ↓ 應能換成 %q：%+v", want, snap)
		}
		if snap := s.key(proto.KeyEnter); snap.Commit != want {
			t.Fatalf("Enter 應提交 %q：%+v", want, snap)
		}
	}
	if !symbols.Contains("／") {
		t.Fatal("符號選單應列出全形斜線")
	}
}

func TestAmpersandStaysHalfWidthInEnglishMode(t *testing.T) {
	s := newSession(t)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if snap := s.key("&"); snap.Handled {
		t.Fatalf("英文模式沒有組字時 & 應交還應用程式：%+v", snap)
	}
	s.send(proto.Request{Type: proto.Mode, On: false})
	s.reading("ㄨㄛˇ")
	s.send(proto.Request{Type: proto.Mode, On: true})
	s.key("&")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我&" {
		t.Fatalf("英文模式組字中的 & 維持半形：%+v", snap)
	}
}

func TestLiteralEditsAndLearningBoundaries(t *testing.T) {
	// IPC 存檔前會做每日清理。降低「我」的系統詞頻，讓一次被動學習的計數留在檔案裡。
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		sys.SetUni("我", 2e-3)
		return lex, sys
	}, 0)
	s.reading("ㄨㄛˇ")
	s.key("]")
	s.reading("ㄔ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.key(proto.KeyDown)
	if snap := pickSymbol(t, s, "』"); snap.Text() != "我』吃" || snap.Cursor.Rune != 2 {
		t.Fatalf("中段替換符號：%+v", snap)
	}
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	if snap := s.key("["); snap.Text() != "「我』吃" {
		t.Fatalf("符號插入後應保留右方內容：%+v", snap)
	}
	s.key(proto.KeyBackspace)
	if snap := s.key(proto.KeyEnter); snap.Commit != "我』吃" {
		t.Fatalf("刪除前方符號後的位置應正確：%+v", snap)
	}
	st := s.learning()
	if st.Uni["我"] == 0 || st.Uni["吃"] == 0 || st.Uni["』"] != 0 || st.Bi["我\t吃"] != 0 || st.Bi[lm.BOS+"\t我"] == 0 || st.Bi[lm.BOS+"\t吃"] == 0 {
		t.Fatalf("兩側中文可學習，但不可跨越符號：Uni=%v Bi=%v", st.Uni, st.Bi)
	}
}

func TestPendingZhuyinCanBeSelectedAsLiteral(t *testing.T) {
	s := newSession(t)
	s.key(".") // ㄡ 尚未按聲調
	snap := s.key(proto.KeyDown)
	if !snap.Handled || snap.Candidates == nil || snap.Candidates.Items[0].Text != "ㄡ" {
		t.Fatalf("單獨注音應可選：%+v", snap)
	}
	s.key(proto.KeyEscape)
	if snap = s.key(proto.KeyBackspace); snap.Text() != "" {
		t.Fatal("取消候選後注音仍應可退格")
	}
	s.key(".")
	s.key(proto.KeyDown)
	if snap = s.key(proto.KeyEnter); snap.Text() != "ㄡ" || snap.Commit != "" || unfinished(snap) != "" {
		t.Fatalf("第一次 Enter 選取注音而不提交：%+v", snap)
	}
	if snap = s.reading("ㄨㄛˇ"); snap.Text() != "ㄡ我" {
		t.Fatalf("選取後可接著輸入中文：%+v", snap)
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄡ我" || symbolStore(s).Uni["ㄡ"] != 0 {
		t.Fatalf("注音不應被學成漢字讀音：%+v", snap)
	}
}

func TestConvertedSyllableCanReturnToLiteral(t *testing.T) {
	s := newSession(t)
	s.reading("ㄐㄧㄥˇ")
	s.key(proto.KeyDown)
	snap := pickSymbol(t, s, "ㄐㄧㄥˇ")
	if snap.Text() != "ㄐㄧㄥˇ" || snap.Cursor.Rune != 4 || snap.Cursor.UTF16 != 4 || snap.Commit != "" {
		t.Fatalf("多字元注音應逐字保留：%+v", snap)
	}
	if snap = s.key(proto.KeyBackspace); snap.Text() != "ㄐㄧㄥ" {
		t.Fatalf("原樣注音應可逐字刪除：%+v", snap)
	}
}

func TestSymbolPaletteAndCancel(t *testing.T) {
	s := newSession(t)
	snap := s.key("`")
	if !snap.Handled || snap.Candidates == nil || snap.Candidates.Pages < 2 || snap.Commit != "" {
		t.Fatalf("反引號應開符號選單：%+v", snap)
	}
	s.key(proto.KeyPageDown)
	s.key(proto.KeyBackTab) // 注音是最後一個分頁（#290）
	if snap = pickSymbol(t, s, "ㄡ"); snap.Text() != "ㄡ" || snap.Commit != "" {
		t.Fatalf("符號選單應包含注音：%+v", snap)
	}
	s.key(proto.KeyDown)
	s.key(proto.KeyUp) // 符號組內反向循環，不進入中文字詞候選
	s.key(proto.KeyEscape)
	if snap = s.key(proto.KeyEscape); snap.Text() != "" || snap.Commit != "" {
		t.Fatalf("Esc 應能放棄符號組字：%+v", snap)
	}
}

func TestPunctuationPreservesPendingAndPrefix(t *testing.T) {
	s := openBox(t, strongPrefix, 0)
	before := s.reading("ㄇㄚˊ").Text()
	if snap := s.key(">"); snap.Text() != before+"。" || snap.Commit != "" {
		t.Fatalf("加標點不能把前綴換字：%q → %+v", before, snap)
	}
	s.key("v") // ㄒ 尚未完成
	if snap := s.key("]"); snap.Text() != before+"。ㄒ」" {
		t.Fatalf("標點前的未完成注音不能消失或先送出：%+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != before+"。ㄒ」" {
		t.Fatalf("提交所見文字：%+v", snap)
	}
}

func TestSuggestionAndLocksAfterLiteral(t *testing.T) {
	s := openBox(t, strongPrefix, 0)
	s.key("[")
	snap := s.reading("ㄇㄚˊ")
	if snap.Suggestion != "煩" {
		t.Fatalf("符號後仍應補全：%+v", snap)
	}
	if snap = s.key(proto.KeyTab); snap.Text() != "「麻煩" {
		t.Fatalf("補全鎖定位置應含符號位移：%+v", snap)
	}
	s.key("]")
	if snap = s.key(proto.KeyEnter); snap.Commit != "「麻煩」" {
		t.Fatalf("混合補全、標點提交：%+v", snap)
	}
}

func strongPrefix() (*lexicon.Mem, *lm.Mem) {
	lex, sys := sessiontest.Basic()
	sys.SetUni("麻煩", 0.01)
	return lex, sys
}
