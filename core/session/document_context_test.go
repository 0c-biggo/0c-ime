package session

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func documentSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, x := range []struct {
		w, r string
		p    float64
	}{{"風", "ㄈㄥ", .01}, {"景", "ㄐㄧㄥˇ", .001}, {"井", "ㄐㄧㄥˇ", .01}} {
		lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
		sys.SetUni(x.w, x.p)
	}
	sys.SetBi("風", "景", .9)
	s := New(personal.NewModel(lex, sys))
	s.Opt.PrefixAware = false
	s.Handle(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}
func contextCommit(s *Session) uint64 {
	typeSyl(s, "ㄈㄥ")
	return key(s, proto.KeyEnter).ContextID
}
func TestDocumentContextFeedsExplanation(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		s := documentSession()
		lex := s.model.Lex.(*lexicon.Mem)
		sys := s.model.LM.(*lm.Mem)
		for _, x := range []struct {
			w, r string
			p    float64
		}{{"景色", "ㄐㄧㄥˇ ㄙㄜˋ", .001}, {"景點", "ㄐㄧㄥˇ ㄉㄧㄢˇ", .01}} {
			lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
			sys.SetUni(x.w, x.p)
		}
		sys.SetBi("風", "景色", .9)
		sys.SetBi("風", "景", .1)
		// 固定目前已顯示的字，單獨測前文對補全的影響。
		sys.SetUni("景", .002)
		sys.SetUni("井", .0001)
		id := contextCommit(s)
		if confirm {
			s.Handle(proto.Request{Type: proto.Context, On: true, ContextID: id})
		}
		typeSyl(s, "ㄐㄧㄥˇ")
		explanation := s.dec.ExplainBest(s.lattice(), s.locks, false)
		left := lm.BOS
		if confirm && (explanation.DocumentContext == nil || explanation.DocumentContext.Left != "風") {
			t.Fatal("missing context mixture explanation")
		}
		if explanation.Segments[0].Left != left {
			t.Fatal("explanation used a different context")
		}
	}
}

// Go 的轉接評分器必須略過無效權重和標點邊界，且不改寫 Store。
func TestDocumentScorerBypassKeepsStore(t *testing.T) {
	s := documentSession()
	m := s.model
	before, _ := json.Marshal(m.Store)
	s.documentLeft = "風"
	for _, weight := range []float64{0, -1, 2, math.NaN(), math.Inf(1)} {
		s.Opt.DocumentContextWeight = weight
		s.configureDocumentContext(0)
		if s.dec.Score != m {
			t.Fatalf("invalid/zero weight %v must bypass adapter", weight)
		}
	}
	s.Opt.DocumentContextWeight = .1
	s.configureDocumentContext(1)
	if s.dec.Score != m {
		t.Fatal("context crossed punctuation boundary")
	}
	after, _ := json.Marshal(m.Store)
	if string(before) != string(after) {
		t.Fatal("mixture changed store")
	}
}
