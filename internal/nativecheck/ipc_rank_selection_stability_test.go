//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func stabilityBox(t *testing.T, extra ...fzWord) *sessionBox {
	t.Helper()
	words := []fzWord{{"必", "ㄅㄧˋ", .1}, {"壁", "ㄅㄧˋ", .002}, {"檢", "ㄐㄧㄢˇ", .1}, {"剪", "ㄐㄧㄢˇ", .05}}
	lex, sys := sessiontest.FuzzyLexicon(append(words, extra...)...)
	sys.SetBi("必", "檢", 1)
	sys.SetBi("壁", "剪", .1)
	sys.SetBi("必", "剪", 1e-10)
	return openBox(t, func() (*lexicon.Mem, *lm.Mem) { return lex, sys }, 0)
}

func TestSelectPreservesUnselectedSuffix(t *testing.T) {
	s := stabilityBox(t)
	s.reading("ㄅㄧˋ ㄐㄧㄢˇ")
	pickAt(t, s, 0, "壁")
	if got := s.last.Text(); got != "壁檢" {
		t.Fatal("selecting the first character changed the suffix", got)
	}
}

func TestSelectInsideWordWithoutFragmentEntries(t *testing.T) {
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		return sessiontest.FuzzyLexicon(fzWord{"必檢", "ㄅㄧˋ ㄐㄧㄢˇ", .2}, fzWord{"剪", "ㄐㄧㄢˇ", .1})
	}, 0)
	if got := s.reading("ㄅㄧˋ ㄐㄧㄢˇ").Text(); got != "必檢" {
		t.Fatal(got)
	}
	pickAt(t, s, 1, "剪")
	if got := s.last.Text(); got != "必剪" {
		t.Fatal("word fragment disappeared", got)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "必剪" {
		t.Fatal(got)
	}
	if symbolStore(s).Uni["必"] != 0 {
		t.Fatal("unselected fragment must not be learned as a complete word")
	}
}

func TestSelectDoesNotFreezeFutureInput(t *testing.T) {
	s := stabilityBox(t, fzWord{"都", "ㄉㄨ", .1})
	s.reading("ㄅㄧˋ ㄐㄧㄢˇ")
	pickAt(t, s, 1, "剪")
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	got := s.reading("ㄉㄨ").Text()
	if !strings.HasSuffix(got, "剪都") || got == "必剪" {
		t.Fatal("new input must still decode", got)
	}
}
