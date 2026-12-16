package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func newSession() *Session {
	lex, sys := sessiontest.Basic()
	return New(personal.NewModel(lex, sys))
}

func typeSyl(s *Session, syl string) proto.Snapshot {
	var snap proto.Snapshot
	for _, k := range layout.Standard.Keys(zhuyin.Syllable(syl)) {
		snap = s.Handle(proto.Request{Type: proto.Key, Key: string(k)})
	}
	return snap
}

func key(s *Session, k string) proto.Snapshot {
	return s.Handle(proto.Request{Type: proto.Key, Key: k})
}

// pick 在音節位置 pos 開一字候選並選 word。
func pick(t *testing.T, s *Session, pos int, word string) {
	t.Helper()
	s.Handle(proto.Request{Type: proto.Cursor, To: pos})
	snap := s.Handle(proto.Request{Type: proto.Candidates, Length: 1})
	for _, it := range snap.Candidates.Items {
		if it.Text == word {
			s.Handle(proto.Request{Type: proto.Select, Index: it.ID})
			return
		}
	}
	t.Fatalf("候選沒有 %q：%+v", word, snap.Candidates.Items)
}

func commitText(s *Session) string {
	return s.Handle(proto.Request{Type: proto.Commit}).Commit
}
