//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestStyleHotkeyClearsImmediatelyPreviousKeyState(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0")
	s.query("observe\tstyle\tmicrosoft")
	s.key("3")
	if s.state("tone") == "0" {
		t.Fatal("fixture needs an idle tone key")
	}
	s.key(proto.KeyShiftSpace)
	if s.state("tone") != "0" {
		t.Fatal("style shortcut left the previous tone key active")
	}
}

func TestMcBopomofoCycleReversesWithManyCandidates(t *testing.T) {
	s := openProbe(t, sessiontest.Many, "s\t0\t0,1")
	s.query("observe\tstyle\tmcbopomofo")
	before := s.typeKeys("g4").Text()
	after := s.key(proto.KeyTab).Text()
	back := s.key(proto.KeyBackTab).Text()
	if before == after || before != back {
		t.Fatalf("before=%q tab=%q backtab=%q", before, after, back)
	}
	s.key(proto.KeyLeft)
	if s.state("cycle") != "0" {
		t.Fatal("cursor movement must invalidate the inline cycle")
	}
}

func TestChewingTabChangesSegmentation(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0")
	s.query("observe\tstyle\tchewing")
	s.typeKeys("z/ ")
	s.typeKeys("ru/3")
	s.key(proto.KeyHome)
	s.key(proto.KeyRight)
	if len(s.Path) != 1 {
		t.Fatalf("fixture should be joined: %+v", s.Path)
	}
	if a := s.key(proto.KeyTab); a.Text() != "風景" || a.Candidates != nil || len(s.Path) != 2 {
		t.Fatalf("split: %+v path=%+v", a, s.Path)
	}
	if a := s.key(proto.KeyTab); a.Text() != "風景" || len(s.Path) != 1 {
		t.Fatalf("join: %+v path=%+v", a, s.Path)
	}
	s.key(proto.KeyEnd)
	s.key(proto.KeyTab)
	if len(s.Path) != 2 {
		t.Fatalf("end cycle: %+v", s.Path)
	}
	s.key(proto.KeyTab)
	if len(s.Path) != 1 {
		t.Fatalf("end cycle back: %+v", s.Path)
	}
	if a := s.key(proto.KeyBackTab); a.Text() != "風景" || len(s.Path) != 1 {
		t.Fatalf("ShiftTab is not reverse cycle: %+v", a)
	}
}

// 標示範圍時按操作習慣自己處理的鍵：標示要跟著結束。以前錨點會超出組字區，快照失敗後引擎把連線關掉。
func TestStyleKeyEndsMark(t *testing.T) {
	marked := func(s proto.Segment) bool { return s.Style == "marked" }
	for _, c := range []struct{ style, mark, key string }{
		{"macos", proto.KeyShiftRight, proto.KeyShiftDelete},
		{"macos", proto.KeyShiftRight, proto.KeyShiftBackspace},
		{"macos", proto.KeyShiftLeft, proto.KeyShiftDelete},
		{"mcbopomofo", proto.KeyShiftRight, proto.KeyTab},
		{"mcbopomofo", proto.KeyShiftLeft, proto.KeyTab},
		{"chewing", proto.KeyShiftLeft, proto.KeyTab},
	} {
		for _, keys := range []string{"g4", "g4g4"} {
			t.Run(c.style+"/"+c.mark+"/"+c.key+"/"+keys, func(t *testing.T) {
				s := openProbe(t, sessiontest.Many, "s\t0\t0,1")
				s.fixture("vocab_keys", "1")
				s.query("observe\tstyle\t" + c.style)
				s.typeKeys(keys)
				if a := s.key(c.mark); !slices.ContainsFunc(a.Preedit, marked) && (c.mark == proto.KeyShiftLeft) {
					t.Fatalf("沒有開始標示：%+v", a)
				}
				a := s.key(c.key)
				if slices.ContainsFunc(a.Preedit, marked) {
					t.Fatalf("標示沒有結束：%+v", a)
				}
				if s.key(proto.KeyEscape); s.typeKeys("g4").Text() == "" {
					t.Fatal("之後打不出字")
				}
			})
		}
	}
}
