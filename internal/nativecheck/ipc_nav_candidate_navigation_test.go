//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestGridCrossesPagesInSameColumn(t *testing.T) {
	for _, cols := range []int{2, 3, 4, 5} {
		for _, tc := range []struct {
			count, at int
			key       string
			want      int
		}{
			{24, 9 / cols * cols, proto.KeyDown, 10},
			{24, 11, proto.KeyUp, min(9/cols*cols+1, 9)},
			{12, 9, proto.KeyDown, min(10+9%cols, 11)}, // missing column clamps to the last item
		} {
			t.Run(fmt.Sprintf("%d/%d/%s", cols, tc.at, tc.key), func(t *testing.T) {
				// 留最後一格給原樣注音，透過實際翻頁、移動反白到指定位置。
				s := gridSession(t, func() (*lexicon.Mem, *lm.Mem) {
					lex, sys := lexicon.NewMem(), lm.NewMem()
					for i := range tc.count - 1 {
						word := string(rune(0x4e00 + i))
						lex.Add(lexicon.Entry{Surface: word, Reading: zhuyin.ParseReading("ㄕˋ"), PRW: 1})
						sys.SetUni(word, .001)
					}
					return lex, sys
				}, "", 5)
				s.send(proto.Request{Type: proto.Display, Columns: cols})
				s.reading("ㄕˋ")
				s.key(proto.KeyDown)
				s.send(proto.Request{Type: proto.Page, Index: tc.at / 10})
				for range tc.at % 10 / cols {
					s.key(proto.KeyDown)
				}
				for range tc.at % 10 % cols {
					s.key(proto.KeyRight)
				}
				if c := s.last.Candidates; c == nil || c.Columns != cols || c.Page*10+c.Highlight != tc.at {
					t.Fatalf("grid setup: %+v", c)
				}
				c := s.key(tc.key).Candidates
				if got := c.Page*10 + c.Highlight; got != tc.want {
					t.Fatalf("cursor=%d, want %d", got, tc.want)
				}
			})
		}
	}
}

func TestGridWordLengthBoundariesPreserveAnchor(t *testing.T) {
	for _, before := range []bool{false, true} {
		p := basicStyle()
		p.Behavior.CandidateLayout = "grid"
		if before {
			p.Behavior.CandidateCursor = "before"
		}
		s := openStyledBox(t, cursorWords, 0, p)
		s.reading("ㄈㄥ")
		s.reading("ㄐㄧㄥˇ")
		if !before {
			s.key(proto.KeyLeft)
			s.key(proto.KeyLeft)
		}
		snap := s.key(proto.KeyDown)
		cursorRange(t, snap, 0, 2)
		// The single characters of the caret's character share the grid (#161):
		// moving onto one narrows the range to that character.
		single := 0
		if before {
			single = 1
		}
		for range navSplit(s.last) {
			snap = s.key(proto.KeyRight)
		}
		cursorRange(t, snap, single, 1)
		// One row holds every candidate and there is no other multi-character
		// length: down wraps to the first word, up lands on the last word.
		snap = s.key(proto.KeyDown)
		cursorRange(t, snap, 0, 2)
		if snap.Candidates.Highlight != 0 {
			t.Fatal("wrapping must start at the first candidate")
		}
		snap = s.key(proto.KeyUp)
		cursorRange(t, snap, 0, 2)
		if snap.Candidates.Highlight != navSplit(s.last)-1 {
			t.Fatal("previous length must end at its last word, not its single characters")
		}
	}
}

func navPalette(t *testing.T) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.CandidateLayout = "grid"
	return openStyledBox(t, sessiontest.Basic, ipcHideEquals, p)
}

func TestGridPaletteWrapsAndHorizontalKeysStayInRow(t *testing.T) {
	for _, kind := range []string{"emoji", "kaomoji"} {
		s := navPalette(t)
		s.key("=")
		if kind == "kaomoji" {
			s.key(proto.KeyTab)
		}
		end := s.key(proto.KeyEnd).Candidates
		if end == nil || end.Kind != kind || end.Page != end.Pages-1 || end.Highlight != len(end.Items)-1 {
			t.Fatalf("palette %s: %+v", kind, end)
		}
		if c := s.key(proto.KeyDown).Candidates; c.Page != 0 || c.Highlight != 0 {
			t.Fatal("palette must wrap to its first item")
		}
		if c := s.key(proto.KeyLeft).Candidates; c.Page != 0 || c.Highlight != 0 {
			t.Fatal("left must stay in row")
		}
		if c := s.key(proto.KeyUp).Candidates; c.Page != end.Page || c.Highlight != end.Highlight {
			t.Fatal("palette must wrap to its last item")
		}
		s.key(proto.KeyHome)
		for range end.Columns - 1 {
			s.key(proto.KeyRight)
		}
		if c := s.key(proto.KeyRight).Candidates; c.Page != 0 || c.Highlight != end.Columns-1 {
			t.Fatal("right must stay in row")
		}
	}
}

func TestCandidateTitleNamesReplacementAndWordLengthShortcut(t *testing.T) {
	for _, columns := range []int{1, 5} {
		s := gridSession(t, cursorWords, "", columns)
		s.reading("ㄈㄥ")
		s.reading("ㄐㄧㄥˇ")
		s.key(proto.KeyLeft)
		s.key(proto.KeyLeft)
		cursorChoose(t, s, s.key(proto.KeyDown), "風景")
		first := s.key(proto.KeyDown)
		if first.Candidates.Title != "修改「風景」 · Tab 切換詞長" {
			t.Fatalf("whole-word heading: %q", first.Candidates.Title)
		}
		single := s.key(proto.KeyTab)
		if single.Candidates.Title != "修改「風」 · Tab 切換詞長" {
			t.Fatalf("single-character heading: %q", single.Candidates.Title)
		}
		selected := cursorChoose(t, s, single, "風")
		if selected.Text() != first.Text() || selected.Commit != "" {
			t.Fatalf("selecting 風 changed %q to %q, commit %q", first.Text(), selected.Text(), selected.Commit)
		}
	}
}
