package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
)

func vocabAutocompleteSession(t *testing.T, words ...string) *Session {
	t.Helper()
	s := autocompleteSession()
	s.Preview02 = true
	var entries []vocab.Entry
	for _, w := range words {
		entries = append(entries, vocab.Entry{Text: w})
	}
	if _, err := s.model.VocabAdd(entries, vocab.SourceManual); err != nil {
		t.Fatal(err)
	}
	return s
}

func snapCandidates(snap proto.Snapshot) []string {
	if snap.Candidates == nil {
		return nil
	}
	var out []string
	for _, c := range snap.Candidates.Items {
		out = append(out, c.Text)
	}
	return out
}

// Go 參考實作特有的預覽開關與直接注入組字保護狀態。
func TestEnglishAutocompleteVocabPreviewAndLocalBlock(t *testing.T) {
	s := vocabAutocompleteSession(t, "pCloud")
	s.Preview02 = false
	if got := snapCandidates(mixedType(s, "pc")); got != nil {
		t.Errorf("Preview02 關閉：%q", got)
	}
	s = vocabAutocompleteSession(t, "pCloud")
	s.localBlocked = true
	if got := s.vocabEnglishWords("pc", 6); got != nil {
		t.Errorf("這段組字進過保護狀態：%q", got)
	}
}
