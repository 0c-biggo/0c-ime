package session

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newShemeSession 重現 #96：統計偏好「什麼」，評分器卻認定「ㄕㄜˊ」是「甚」，
// 每個「甚」加分乘上權重遠大於有界的個人更正成本（實際套件約 26 對 8）。
// 這組測試驗證「不推翻使用者選擇」本身，不靠 neuralKeeps 的過渡對照表，先暫時清空。
func newShemeSession(t *testing.T) *Session {
	t.Helper()
	saved := neuralKeeps
	neuralKeeps = nil
	t.Cleanup(func() { neuralKeeps = saved })
	return newShemeSessionWithKeeps(t)
}

func newShemeSessionWithKeeps(t testing.TB) *Session {
	t.Helper()
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"什", "ㄕㄜˊ", 1e-5}, {"甚", "ㄕㄜˊ", 1e-4}, {"麼", "ㄇㄜ˙", 1e-5},
		{"什麼", "ㄕㄜˊ ㄇㄜ˙", 1e-3}, {"甚麼", "ㄕㄜˊ ㄇㄜ˙", 5e-5},
		{"蛇", "ㄕㄜˊ", 1e-5}, {"蛇麼", "ㄕㄜˊ ㄇㄜ˙", 1e-8},
		{"為", "ㄨㄟˋ", 1e-3}, {"為什麼", "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", 2e-4}, {"為甚麼", "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", 1e-5},
		{"時候", "ㄕˊ ㄏㄡˋ", 1e-3}, {"時", "ㄕˊ", 1e-4}, {"候", "ㄏㄡˋ", 1e-5}, {"是", "ㄕˋ", 1e-2},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	s := New(personal.NewModel(lex, sys))
	s.Opt.PrefixAware = false
	s.Rerank = rerank.Options{Weight: 2, HintGap: 100, Scorer: rankFunc(func(r rerank.Request) ([]float64, error) {
		scores := make([]float64, len(r.Candidates))
		for i, c := range r.Candidates {
			scores[i] = 13*float64(strings.Count(c.Text, "甚")) + 12*float64(strings.Count(c.Text, "蛇"))
		}
		return scores, nil
	})}
	return s
}

func shown(s *Session, reading string) proto.Snapshot {
	s.Handle(proto.Request{Type: proto.Cancel})
	return typeReadingLocal(s, reading)
}
