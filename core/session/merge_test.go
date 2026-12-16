package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func mergeSession(toneless bool, opt SpatialOptions) *Session {
	lex, sys := sessiontest.Merge()
	s := New(personal.NewModel(lex, sys))
	s.Toneless, s.Abbreviation = toneless, toneless
	s.Spatial = opt
	return s
}

var mergeOn = SpatialOptions{Weight: 1, Penalty: 2, Swap: 3}

// touch types one key; near lists the neighbours the touch model gave it.
func touch(s *Session, sym string, near ...proto.NearKey) proto.Snapshot {
	return s.Handle(proto.Request{Type: proto.Symbol, Symbol: sym, Near: near})
}

func touchKeys(s *Session, keys string) {
	for _, k := range keys {
		touch(s, string(k))
	}
}

// APP#36：只打首音時一串只打一鍵的音節（ㄏ ㄧ ㄙ）不放換鍵的合併弧（ㄏ 按到 ㄋ 時的 ㄋㄧ）；後面接著打兩鍵以上的音節時
// （不打聲調的 ㄙㄨ）照樣放。
func TestRejoinSkipsARunOfOneKeySyllables(t *testing.T) {
	opt := mergeOn
	opt.Rejoin = 3
	rejoins := func(s *Session) int {
		w0, units := s.mergeTail()
		n := 0
		for _, c := range s.mergeCandidates(w0, splitMerged(units)) {
			if c.kind == mergeRejoin {
				n++
			}
		}
		return n
	}
	s := mergeSession(true, opt)
	touch(s, "ㄏ", proto.NearKey{Symbol: "ㄋ", Cost: loneSubstituteMax + 1})
	touchKeys(s, "ㄧㄙ")
	if n := rejoins(s); n != 0 {
		t.Errorf("ㄏ ㄧ ㄙ: %d rejoin candidates", n)
	}
	touch(s, "ㄨ")
	if n := rejoins(s); n == 0 {
		t.Errorf("ㄏ ㄧ ㄙㄨ: no rejoin candidates")
	}
}
