//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// GitHub 0c-ime#147：多排時英文補字候選要能照畫面用方向鍵移動。
func TestEnglishAutocompleteGridArrows(t *testing.T) {
	var words []english.Word
	for i, w := range []string{"hello", "help", "helmet", "helium", "helix", "held", "helper", "helm", "helot", "helical", "helpful", "heliport"} {
		words = append(words, english.Word{Text: w, Weight: float64(100 - i)})
	}
	lex, sys := sessiontest.Basic()
	p := basicStyle()
	p.Behavior.CandidateLayout = "grid"
	flags := ipcAutocomplete | ipcNoErrorHint
	user := filepath.Join(t.TempDir(), "user.json")
	e := connectEngine(t, startStyledIPC(t, mixedData(t, lex, sys, words), flags, user, p, styleBits(p.Behavior, flags)))
	s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
	s.send(proto.Request{Type: proto.Mode, On: true})
	snap := s.typeKeys("hel")
	if snap.Candidates == nil || snap.Candidates.Columns != 5 || len(snap.Candidates.Items) != 10 {
		t.Fatal(snap)
	}
	for _, step := range []struct {
		key  string
		want int
	}{{proto.KeyRight, 1}, {proto.KeyRight, 2}, {proto.KeyLeft, 1}, {proto.KeyLeft, 0},
		{proto.KeyDown, 5}, {proto.KeyRight, 6}, {proto.KeyLeft, 5}, {proto.KeyUp, 0}} {
		snap = s.key(step.key)
		if !snap.Handled || snap.Commit != "" || snap.Candidates == nil || snap.Candidates.Highlight != step.want {
			t.Fatalf("%s: want %d, got %+v", step.key, step.want, snap)
		}
	}
	if snap := s.key(proto.KeyLeft); snap.Handled || snap.Commit != "hel" {
		t.Fatal("Left on the first item must stay with the application", snap)
	}
}

// ← → 逐項走完兩排；頭尾的 ← → 交給程式，不能吃掉沒作用的鍵。
func TestEnglishAutocompleteGridArrowsCrossRows(t *testing.T) {
	all := []string{"hello", "help", "helmet", "helium", "helix", "held", "helper"}
	for _, navigation := range []string{"0c", "horizontal"} {
		for _, n := range []int{1, len(all)} {
			var words []english.Word
			for i, w := range all[:n] {
				words = append(words, english.Word{Text: w, Weight: float64(100 - i)})
			}
			lex, sys := sessiontest.Basic()
			p := basicStyle()
			p.Behavior.CandidateLayout = "grid"
			p.Rules.CandidateNavigation = navigation
			flags := ipcAutocomplete | ipcNoErrorHint
			user := filepath.Join(t.TempDir(), "user.json")
			e := connectEngine(t, startStyledIPC(t, mixedData(t, lex, sys, words), flags, user, p, styleBits(p.Behavior, flags)))
			s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
			s.send(proto.Request{Type: proto.Mode, On: true})
			snap := s.typeKeys("hel")
			if snap.Candidates == nil || len(snap.Candidates.Items) != n {
				t.Fatal(navigation, n, snap)
			}
			for want := 1; want < n; want++ {
				if snap = s.key(proto.KeyRight); !snap.Handled || snap.Candidates.Highlight != want {
					t.Fatalf("%s Right to %d: %+v", navigation, want, snap)
				}
			}
			for want := n - 2; want >= 0; want-- {
				if snap = s.key(proto.KeyLeft); !snap.Handled || snap.Candidates.Highlight != want {
					t.Fatalf("%s Left to %d: %+v", navigation, want, snap)
				}
			}
			for range n - 1 {
				s.key(proto.KeyRight)
			}
			if snap = s.key(proto.KeyRight); snap.Handled || snap.Commit != "hel" {
				t.Fatalf("%s n=%d: Right on the last item must reach the application: %+v", navigation, n, snap)
			}
		}
	}
}

// Shift＋←／→ 是程式的選取文字；水平導覽的設定下第一項的 ← 也交給程式。
func TestEnglishAutocompleteArrowsLeftToTheApplication(t *testing.T) {
	words := []english.Word{{Text: "hello", Weight: 100}, {Text: "help", Weight: 50}, {Text: "held", Weight: 10}}
	for _, c := range []struct {
		navigation string
		keys       []string
	}{{"0c", []string{proto.KeyShiftRight}}, {"0c", []string{proto.KeyRight, proto.KeyShiftLeft}},
		{"horizontal", []string{proto.KeyLeft}}, {"horizontal", []string{proto.KeyShiftRight}}} {
		lex, sys := sessiontest.Basic()
		p := basicStyle()
		p.Behavior.CandidateLayout = "horizontal"
		p.Rules.CandidateNavigation = c.navigation
		flags := ipcAutocomplete | ipcNoErrorHint
		user := filepath.Join(t.TempDir(), "user.json")
		e := connectEngine(t, startStyledIPC(t, mixedData(t, lex, sys, words), flags, user, p, styleBits(p.Behavior, flags)))
		s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
		s.send(proto.Request{Type: proto.Mode, On: true})
		snap := s.typeKeys("hel")
		for _, k := range c.keys {
			snap = s.key(k)
		}
		if snap.Handled || snap.Commit != "hel" {
			t.Fatalf("%+v: %+v", c, snap)
		}
	}
}

// GitHub 0c-ime#148：直排維持 6 筆，多排才跟著每頁候選數。
func TestEnglishAutocompleteCountFollowsLayout(t *testing.T) {
	var words []english.Word
	for i := range 20 {
		words = append(words, english.Word{Text: "hel" + string(rune('a'+i)) + "o", Weight: float64(100 - i)})
	}
	for _, c := range []struct {
		layout     string
		size, want int
	}{{"", 10, 6}, {"grid", 10, 10}, {"grid", 9, 9}, {"horizontal", 10, 10}} {
		lex, sys := sessiontest.Basic()
		p := basicStyle()
		if c.layout != "" {
			p.Behavior.CandidateLayout = c.layout
		}
		p.Rules.CandidatePageSize = c.size
		flags := ipcAutocomplete | ipcNoErrorHint
		user := filepath.Join(t.TempDir(), "user.json")
		e := connectEngine(t, startStyledIPC(t, mixedData(t, lex, sys, words), flags, user, p, styleBits(p.Behavior, flags)))
		s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
		s.send(proto.Request{Type: proto.Mode, On: true})
		snap := s.typeKeys("hel")
		if snap.Candidates == nil || len(snap.Candidates.Items) != c.want || snap.Candidates.Pages != 1 {
			t.Fatalf("%+v: %+v", c, snap.Candidates)
		}
	}
}
