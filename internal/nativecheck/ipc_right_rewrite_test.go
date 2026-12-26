//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// GitHub #121。需先按 Tab 叫出同音替換，→ 本身不能叫出預覽，也不能跳過預覽。
func TestRightArrowAcceptsHomophoneRewriteWhenEnabled(t *testing.T) {
	for _, flags := range []int{0, ipcRightRewrite} {
		s := openBox(t, homophoneWords, flags)
		typeXiaolong(s)
		if snap := s.key(proto.KeyRight); snap.Text() != "小龍" || snap.Suggestion != "" {
			t.Fatalf("未顯示預覽就改字：%+v", snap)
		}
		s.key(proto.KeyLeft)
		if snap := s.key(proto.KeyRight); snap.Text() != "小龍" || snap.Cursor.Rune != 2 {
			t.Fatalf("非句尾應移動游標：%+v", snap)
		}
		preview := s.key(proto.KeyTab)
		if preview.Text() != "小龍" || preview.SuggestedText() != "小籠包" {
			t.Fatalf("同音替換預覽：%+v", preview)
		}
		want, locked := "小龍", ""
		if flags != 0 {
			want, locked = "小籠包", "小籠包"
		}
		if snap := s.key(proto.KeyRight); !snap.Handled || snap.Text() != want || snap.Commit != "" || snap.Suggestion != "" || fzStyled(snap, proto.StyleLocked) != locked {
			t.Fatalf("flags=%d，預期 %q：%+v", flags, want, snap)
		}
		if got := s.key(proto.KeyEnter).Commit; got != want {
			t.Fatal(got)
		}
	}
}

// 次佳提示需沿用 Tab 的選字與鎖定。Tab 另作他用的輸入習慣只能用 → 接受，不看這個設定。
func TestRightArrowAcceptsNeuralHintWhenEnabled(t *testing.T) {
	for _, tc := range []struct {
		style  string
		flags  int
		accept bool
	}{
		{"0c", 0, false}, {"0c", ipcRightRewrite, true}, {"chewing", 0, true},
		{"chewing", ipcRightRewrite, true}, {"mcbopomofo", 0, true}, {"mcbopomofo", ipcRightRewrite, true},
	} {
		p, ok := inputstyle.Get(tc.style)
		if !ok {
			t.Fatal(tc.style)
		}
		s := styledModelBox(t, sessiontest.Basic, tc.flags, rankModel{HintGap: 100}, p)
		s.reading("ㄨㄛˇ")
		before := s.reading("ㄐㄧㄥˇ")
		if before.SuggestionEdit == nil || before.SuggestedText() == before.Text() ||
			(before.SuggestionKey == proto.KeyRight) != (tc.style != "0c") {
			t.Fatalf("%+v 的次佳提示：%+v", tc, before)
		}
		want := before.Text()
		if tc.accept {
			want = before.SuggestedText()
		}
		after := s.key(proto.KeyRight)
		if !after.Handled || after.Text() != want || after.Commit != "" || (fzStyled(after, proto.StyleLocked) != "") != tc.accept || tc.accept && after.Suggestion != "" {
			t.Fatalf("%+v，預期 %q：%+v", tc, want, after)
		}
		if got := s.key(proto.KeyEnter).Commit; got != want {
			t.Fatal(got)
		}
	}
}

func TestRightArrowAcceptsPhoneticFixWhenEnabled(t *testing.T) {
	for _, flags := range []int{0, ipcRightRewrite} {
		s := openBox(t, splitTypoWords, flags)
		requirePhoneticPreview(t, fzType(s, typoReading), "一年難盡", "一言難盡", 0)
		want := "一年難盡"
		if flags != 0 {
			want = "一言難盡"
		}
		if snap := s.key(proto.KeyRight); snap.Text() != want || snap.Commit != "" {
			t.Fatalf("flags=%d，預期 %q：%+v", flags, want, snap)
		}
		if got := s.key(proto.KeyEnter).Commit; got != want {
			t.Fatal(got)
		}
	}
	s := openBox(t, splitTypoWords, ipcRightRewrite)
	fzType(s, typoReading)
	s.key(proto.KeyLeft)
	if snap := s.key(proto.KeyRight); snap.Text() != "一年難盡" || snap.Cursor.Rune != 4 {
		t.Fatalf("非句尾不應改字：%+v", snap)
	}
}

func TestMixedRightArrowAcceptsSpellingFixWhenEnabled(t *testing.T) {
	s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcRightRewrite)
	if snap := s.typeKeys("ji3recieve"); snap.SuggestedText() != "我receive" {
		t.Fatalf("缺少拼字修正：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); !snap.Handled || snap.Text() != "我receive" || snap.Commit != "" {
		t.Fatalf("未接受拼字修正：%+v", snap)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "我receive" {
		t.Fatal(got)
	}
}

// 游標後面只剩右括號時同句尾。
func TestMixedRightArrowAcceptsSpellingFixBeforeCloser(t *testing.T) {
	s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcRightRewrite)
	s.typeKeys("ji3()")
	s.key(proto.KeyLeft)
	if snap := s.typeKeys("recieve"); snap.SuggestedText() != "我（receive）" {
		t.Fatalf("缺少拼字修正：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); !snap.Handled || snap.Text() != "我（receive）" || snap.Commit != "" {
		t.Fatalf("未接受拼字修正：%+v", snap)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "我（receive）" {
		t.Fatal(got)
	}
}

// 九宮格尚有按鍵待定，新的音節完成前不可沿用前一段的改字建議。
func TestRightArrowDoesNotRewriteWhileNineKeysPend(t *testing.T) {
	s := modelBox(t, sessiontest.Basic, ipcRightRewrite, rankModel{HintGap: 100})
	s.reading("ㄨㄛˇ")
	before := s.reading("ㄐㄧㄥˇ")
	if before.SuggestionEdit == nil || before.SuggestedText() == before.Text() {
		t.Fatalf("缺少次佳提示：%+v", before)
	}
	if snap := s.send(proto.Request{Type: proto.Symbol, Group: groups[7]}); snap.NineReadings == nil || !snap.NineReadings.Pending {
		t.Fatalf("缺少九宮格待定按鍵：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); fzStyled(snap, proto.StyleLocked) != "" || snap.Text() == before.SuggestedText() {
		t.Fatalf("待定的九宮格按鍵不應接受改字：%+v", snap)
	}
}
