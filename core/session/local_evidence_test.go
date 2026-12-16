package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func selectText(t testing.TB, s *Session, at int, w string) {
	t.Helper()
	s.Handle(proto.Request{Type: proto.Cursor, To: at})
	a := s.Handle(proto.Request{Type: proto.Candidates, Length: len([]rune(w))})
	if a.Candidates != nil {
		for _, v := range a.Candidates.Items {
			if v.Text == w {
				s.Handle(proto.Request{Type: proto.Select, Index: v.ID})
				return
			}
		}
	}
	t.Fatalf("找不到 %s：%+v", w, a)
}

func typeReadingLocal(s *Session, r string) proto.Snapshot {
	var snap proto.Snapshot
	for _, y := range zhuyin.ParseReading(r) {
		snap = typeSyl(s, string(y))
	}
	return snap
}
