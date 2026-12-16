package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func allPairs() fuzzy.Config {
	var c fuzzy.Config
	for _, p := range fuzzy.Pairs() {
		c = c.With(p, fuzzy.Select)
	}
	return c
}

type word struct {
	w, r string
	p    float64
}

func fuzzyLexicon(extra ...word) (*lexicon.Mem, *lm.Mem) {
	entries := make([]sessiontest.FuzzyWord, len(extra))
	for i, e := range extra {
		entries[i] = sessiontest.FuzzyWord{Surface: e.w, Reading: e.r, Probability: e.p}
	}
	return sessiontest.FuzzyLexicon(entries...)
}

func fillers(typed string) []word {
	var out []word
	for _, e := range sessiontest.FuzzyFillers(typed) {
		out = append(out, word{e.Surface, e.Reading, e.Probability})
	}
	return out
}

func fuzzySession(cfg fuzzy.Config, extra ...word) *Session {
	lex, sys := fuzzyLexicon(extra...)
	s := New(personal.NewModel(lex, sys))
	s.Fuzzy = cfg
	return s
}

func fzType(s *Session, syls string) proto.Snapshot {
	var snap proto.Snapshot
	for _, y := range strings.Fields(syls) {
		snap = typeSyl(s, y)
	}
	return snap
}

// listCandidates 在 from 開啟長度為 length 的候選並收集所有頁；視窗停在最後一頁。
func listCandidates(s *Session, from, length int) []proto.CandidateItem {
	s.Handle(proto.Request{Type: proto.Cursor, To: from})
	snap := s.Handle(proto.Request{Type: proto.Candidates, Length: length})
	if snap.Candidates == nil {
		return nil
	}
	items := slices.Clone(snap.Candidates.Items)
	for p := 1; p < snap.Candidates.Pages; p++ {
		items = append(items, s.Handle(proto.Request{Type: proto.Page, Index: p}).Candidates.Items...)
	}
	if s.cand.split > 0 {
		items = items[:s.cand.split] // 只比對這個詞長的候選；混合清單接在後面的單字另有測試（#161）
	}
	return items
}

func find(items []proto.CandidateItem, text string) (proto.CandidateItem, bool) {
	for _, it := range items {
		if it.Text == text {
			return it, true
		}
	}
	return proto.CandidateItem{}, false
}

func fzSelect(t *testing.T, s *Session, from, length int, text string) {
	t.Helper()
	it, ok := find(listCandidates(s, from, length), text)
	if !ok {
		t.Fatalf("候選沒有 %q", text)
	}
	s.Handle(proto.Request{Type: proto.Select, Index: it.ID})
	s.Handle(proto.Request{Type: proto.Cursor, To: len(s.syls)}) // 回到句尾繼續輸入
}

// 鎖定存在，近音路徑就存在：之後關閉設定，已選的字不會消失；新輸入恢復原音通道。
func TestFuzzyLockSurvivesDisablingAndNewInputIsExact(t *testing.T) {
	s := fuzzySession(allPairs())
	fzType(s, "ㄗ")
	fzSelect(t, s, 0, 1, "知")
	s.Fuzzy = fuzzy.Config{}
	snap := typeSyl(s, "ㄕˋ")
	if snap.Text() != "知識" {
		t.Fatalf("關閉設定後已選的字不得消失：%q", snap.Text())
	}
	typeSyl(s, "ㄗ")
	if _, ok := find(listCandidates(s, 2, 1), "知"); ok {
		t.Error("關閉設定後新輸入不應再有近音候選")
	}
}
