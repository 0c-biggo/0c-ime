package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func englishVocabSession(t *testing.T, preview bool, words ...string) *Session {
	t.Helper()
	lex, sys, dict := sessiontest.EnglishVocab()
	m := personal.NewModel(lex, sys)
	s := New(m)
	s.MixedInput = true
	s.Preview02 = preview
	s.English = english.New(dict)
	if len(words) > 0 {
		var entries []vocab.Entry
		for _, w := range words {
			entries = append(entries, vocab.Entry{Text: w})
		}
		if _, err := m.VocabAdd(entries, vocab.SourceManual); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// 舊版 Go 參考實作仍可關閉 0.2.0 功能。
func TestMixedVocabEnglishPreviewOff(t *testing.T) {
	for _, c := range []struct{ keys, shown, commit string }{
		{"ls", "ㄋㄠ", "ㄋㄠ"},
		{"ls ", "孬", "孬"},
		{"rm ", "居", "居"},
		{"ls3", "腦", "腦"},
	} {
		s := englishVocabSession(t, false, "ls", "rm")
		if got := mixedType(s, c.keys).Text(); got != c.shown {
			t.Errorf("%q 顯示 %q，要 %q", c.keys, got, c.shown)
		}
		if got := key(s, proto.KeyEnter).Commit; got != c.commit {
			t.Errorf("%q 送出 %q，要 %q", c.keys, got, c.commit)
		}
	}
}
