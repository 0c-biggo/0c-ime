//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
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
