//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func homophoneSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, homophoneWords, 0)
}

func homophoneWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, x := range []struct {
		w, r string
		p    float64
	}{
		{"小", "ㄒㄧㄠˇ", .01}, {"龍", "ㄌㄨㄥˊ", .01}, {"小龍", "ㄒㄧㄠˇ ㄌㄨㄥˊ", .6},
		{"小籠包", "ㄒㄧㄠˇ ㄌㄨㄥˊ ㄅㄠ", .1}, {"包", "ㄅㄠ", .01}, {"我", "ㄨㄛˇ", .1},
	} {
		lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
		sys.SetUni(x.w, x.p)
	}
	return lex, sys
}

func typeXiaolong(s *sessionBox) proto.Snapshot {
	s.reading("ㄒㄧㄠˇ")
	return s.reading("ㄌㄨㄥˊ")
}

func TestHomophoneTabPreviewsThenAccepts(t *testing.T) {
	s := homophoneSession(t)
	snap := typeXiaolong(s)
	if snap.Text() != "小龍" || snap.Suggestion != "" {
		t.Fatalf("原組字不應被改寫：%+v", snap)
	}
	snap = s.key(proto.KeyTab)
	if !snap.Handled || snap.Text() != "小龍" || snap.Commit != "" || snap.Suggestion != "小龍 → 小籠包" || snap.SuggestedText() != "小籠包" {
		t.Fatalf("先預覽而不替換：%+v", snap)
	}
	snap = s.key(proto.KeyTab)
	if snap.Text() != "小籠包" || snap.Cursor.Rune != 3 || snap.SuggestionEdit != nil || snap.Commit != "" {
		t.Fatal(snap)
	}
	if got := fzStyled(snap, proto.StyleLocked); got != "小籠包" {
		t.Fatalf("接受補全後未鎖定整詞：%+v", snap.Preedit)
	}
	if s.key(proto.KeyEnter).Commit != "小籠包" {
		t.Fatal("Enter 提交須符合接受後畫面")
	}
}

func TestHomophonePreviewDoesNotChangeEnterOrIgnoredTyping(t *testing.T) {
	s := homophoneSession(t)
	typeXiaolong(s)
	s.key(proto.KeyTab)
	if got := s.key(proto.KeyEnter).Commit; got != "小龍" {
		t.Fatalf("不能提交未接受預覽：%s", got)
	}
	typeXiaolong(s)
	s.key(proto.KeyTab)
	if got := s.key(proto.KeyEscape); got.Text() != "小龍" || got.SuggestionEdit != nil {
		t.Fatal(got)
	}
	if got := s.key(proto.KeyEscape); got.Text() != "" {
		t.Fatal(got)
	}
	for _, action := range []string{proto.KeyLeft, proto.KeyBackspace, "v"} {
		s, baseline := homophoneSession(t), homophoneSession(t)
		typeXiaolong(s)
		typeXiaolong(baseline)
		s.key(proto.KeyTab)
		a, b := s.key(action), baseline.key(action)
		if a.Text() != b.Text() || a.SuggestionEdit != nil {
			t.Fatalf("忽略預覽後 %s: %+v != %+v", action, a, b)
		}
	}
}

func fixHomophone(t *testing.T, s *sessionBox, word string) {
	t.Helper()
	snap := s.send(proto.Request{Type: proto.Fix, Length: len([]rune(word)), Word: word})
	if got := fzStyled(snap, proto.StyleLocked); got != word {
		t.Fatalf("無法指定 %q：%+v", word, snap)
	}
	s.key(proto.KeyEnd)
}

func TestHomophoneCompletionNeverOverwritesManualChoice(t *testing.T) {
	for _, lockSingle := range []bool{false, true} {
		s := homophoneSession(t)
		if lockSingle {
			// Fix 要求指定範圍能獨立成詞。先固定「龍」，再在前面插入「小」。
			s.reading("ㄌㄨㄥˊ")
			fixHomophone(t, s, "龍")
			s.key(proto.KeyHome)
			s.reading("ㄒㄧㄠˇ")
			s.key(proto.KeyEnd)
		} else {
			typeXiaolong(s)
			fixHomophone(t, s, "小龍")
		}
		snap := s.key(proto.KeyTab)
		if !snap.Handled || snap.SuggestionEdit != nil || snap.Text() != "小龍" { // 組字中吃掉不動作（#106）
			t.Fatal(snap)
		}
	}
}

func TestHomophonePreviewAfterRawZhuyinUsesDisplayOffsets(t *testing.T) {
	s := homophoneSession(t)
	s.key("j")
	if snap := s.send(proto.Request{Type: proto.Literal, Word: "ㄅㄨㄛ"}); snap.Text() != "ㄅㄨㄛ" {
		t.Fatal(snap)
	}
	typeXiaolong(s)
	snap := s.key(proto.KeyTab)
	if snap.SuggestionEdit == nil || snap.SuggestionEdit.Start != 3 || snap.SuggestedText() != "ㄅㄨㄛ小籠包" {
		t.Fatal(snap)
	}
	if got := s.key(proto.KeyTab).Text(); got != "ㄅㄨㄛ小籠包" {
		t.Fatal(got)
	}
}

func TestCompletionPreservesEarlierLockAndDoesNotLearnPrivateOrPaused(t *testing.T) {
	for _, mode := range []string{"private", "pause"} {
		s := homophoneSession(t)
		if mode == "pause" {
			s.send(proto.Request{Type: proto.Pause, On: true})
		}
		s.reading("ㄨㄛˇ")
		fixHomophone(t, s, "我")
		typeXiaolong(s)
		if mode == "private" {
			s.send(proto.Request{Type: proto.Close, Private: true})
		}
		s.key(proto.KeyTab)
		snap := s.key(proto.KeyTab)
		if snap.Text() != "我小籠包" || len(snap.Preedit) == 0 || snap.Preedit[0].Style != proto.StyleLocked || snap.Preedit[0].Text != "我" {
			t.Fatal(snap)
		}
		s.key(proto.KeyEnter)
		if symbolStore(s).Total != 0 {
			t.Fatalf("%s 不應學習", mode)
		}
	}
}

func TestCommittedTextDoesNotLeakIntoAnotherComposition(t *testing.T) {
	s := homophoneSession(t)
	typeXiaolong(s)
	s.key(proto.KeyTab)
	s.key(proto.KeyTab)
	s.send(proto.Request{Type: proto.Pause, On: true})
	s.key(proto.KeyEnter)
	other := homophoneSession(t)
	a, b := typeXiaolong(s), typeXiaolong(other)
	if a.Text() != b.Text() || a.Suggestion != b.Suggestion || a.SuggestionEdit != nil {
		t.Fatal(a, b)
	}
}
