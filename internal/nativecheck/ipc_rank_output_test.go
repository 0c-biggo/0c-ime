//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func punctInputs(t *testing.T, s *sessionBox) string {
	t.Helper()
	b, err := os.ReadFile(s.engine.user + ".punct")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCommitPunctuationInsertsOnlyWhenAllowed(t *testing.T) {
	s := modelBox(t, sessiontest.Basic, 0, rankModel{NoScorer: true, PunctAfter: 1})
	commit := func(private bool) string {
		s.reading("ㄨㄛˇ ㄒㄧㄤˇ ㄔ")
		return s.send(proto.Request{Type: proto.Commit, Private: private}).Commit
	}
	if got := commit(false); got != "我，想吃" || punctInputs(t, s) != "我想吃\n" {
		t.Fatalf("送出 %q，補標點收到 %q", got, punctInputs(t, s))
	}
	if got := commit(true); got != "我想吃" || punctInputs(t, s) != "我想吃\n" {
		t.Fatalf("私密送出 %q，補標點收到 %q", got, punctInputs(t, s))
	}
	s.send(proto.Request{Type: proto.Pause, On: true})
	if got := commit(false); got != "我想吃" || punctInputs(t, s) != "我想吃\n" {
		t.Fatalf("暫停送出 %q，補標點收到 %q", got, punctInputs(t, s))
	}
	for _, fixture := range []rankModel{{NoScorer: true, PunctAfter: 1, PunctFail: true}, {NoScorer: true, PunctAfter: 3}} {
		s = modelBox(t, sessiontest.Basic, 0, fixture)
		if got := commit(false); got != "我想吃" || punctInputs(t, s) != "我想吃\n" {
			t.Fatalf("模型失敗或段尾標點應保留原文 %q，補標點收到 %q", got, punctInputs(t, s))
		}
	}
}

func planWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := sessiontest.Basic()
	for _, x := range []struct {
		w, r string
		p    float64
	}{
		{"計畫", "ㄐㄧˋ ㄏㄨㄚˋ", 1e-3}, {"計", "ㄐㄧˋ", 1e-4}, {"畫", "ㄏㄨㄚˋ", 1e-4},
		{"土著", "ㄊㄨˇ ㄓㄨˋ", 1e-3}, {"土", "ㄊㄨˇ", 1e-6}, {"著", "ㄓㄨˋ", 1e-5},
	} {
		lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
		sys.SetUni(x.w, x.p)
	}
	return lex, sys
}

func TestSimplifiedOutputOnlyChangesTheCommittedText(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := modelBox(t, planWords, 0, rankModel{})
		if on {
			s.send(enableSimplified)
		}
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		if got := s.reading("ㄐㄧˋ ㄏㄨㄚˋ").Text(); got != "計畫" {
			t.Fatalf("組字區應為繁體 %q", got)
		}
		if got := itemTexts(s.key(proto.KeyDown)); len(got) == 0 || got[0] != "計畫" {
			t.Fatalf("候選應為繁體 %q", got)
		}
		s.key(proto.KeyEscape)
		want := map[bool]string{false: "計畫", true: "计划"}[on]
		commit := s.key(proto.KeyEnter)
		if commit.Commit != want || commit.ContextID == 0 {
			t.Fatalf("開關 %v，送出 %+v，預期 %q", on, commit, want)
		}
		s.send(proto.Request{Type: proto.Context, On: true, ContextID: commit.ContextID})
		s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
		if got := lastRank(s).context; got != "計畫" {
			t.Fatalf("開關 %v，確認的前文應為繁體 %q", on, got)
		}
		if bi := s.learning().Bi; bi["<s>\t計畫"] == 0 || bi["<s>\t计划"] != 0 {
			t.Fatalf("開關 %v，學習應記繁體 %v", on, bi)
		}
	}
}

func TestSimplifiedOutputAfterPunctuation(t *testing.T) {
	s := modelBox(t, planWords, 0, rankModel{NoScorer: true, PunctAfter: 2})
	s.send(enableSimplified)
	s.reading("ㄐㄧˋ ㄏㄨㄚˋ ㄊㄨˇ ㄓㄨˋ")
	if got := s.key(proto.KeyEnter).Commit; got != "计划，土著" || punctInputs(t, s) != "計畫土著\n" {
		t.Fatalf("送出 %q，補標點看到 %q", got, punctInputs(t, s))
	}
}
