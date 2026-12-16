package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// markSession：「是結」會贏過沒有加入的「世傑」，用來驗證加詞後立刻打得出。
func markSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"和", "ㄏㄜˊ", 1e-2}, {"是", "ㄕˋ", 1e-2}, {"世", "ㄕˋ", 4e-5}, {"結", "ㄐㄧㄝˊ", 2e-5}, {"傑", "ㄐㄧㄝˊ", 4e-5},
		{"甲乙", "ㄐㄧㄚˇ ㄧˇ", 1e-6}, {"丙丁", "ㄅㄧㄥˇ ㄉㄧㄥ", 2e-6},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	s := New(personal.NewModel(lex, sys))
	s.Preview02 = true
	return s
}

func selectAt(t *testing.T, s *Session, pos int, want string) {
	t.Helper()
	s.Handle(proto.Request{Type: proto.Cursor, To: pos})
	snap := key(s, proto.KeyDown)
	for i := 0; i < 20 && snap.Candidates != nil; i++ {
		for _, it := range snap.Candidates.Items {
			if it.Text == want {
				s.Handle(proto.Request{Type: proto.Select, Index: it.ID})
				return
			}
		}
		snap = key(s, proto.KeyTab)
	}
	t.Fatalf("候選裡沒有 %q", want)
}
