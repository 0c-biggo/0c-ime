//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// pickFromCandidates is the way to the same choice through the candidate window:
// finish the syllable, open the length at start, select the word.
func pickFromCandidates(t *testing.T, s *touchProbe, start, length int, word string) proto.Snapshot {
	t.Helper()

	s.send(proto.Request{Type: proto.Candidates})
	s.send(proto.Request{Type: proto.Close})
	s.send(proto.Request{Type: proto.Cursor, To: start})
	v := s.send(proto.Request{Type: proto.Candidates, Length: length})
	if v.Candidates == nil {
		t.Fatalf("no candidates of length %d at %d", length, start)
	}
	for _, c := range v.Candidates.Items {
		if c.Text == word {
			return s.send(proto.Request{Type: proto.Select, Index: c.ID})
		}
	}
	t.Fatalf("%q not offered: %+v", word, v.Candidates.Items)
	return proto.Snapshot{}
}

// fix gives the same result as choosing the word from the window, toned or not:
// the same composition, the same lock, the same replaced words to learn from, and
// the same text sent.
func TestFixMatchesSelect(t *testing.T) {
	for _, c := range []struct {
		name          string
		toneless      bool
		keys          string
		start, length int
		word          string
	}{
		{"word", false, "ㄈㄥˉㄐㄧㄥˇㄨㄛˇ", 0, 2, "風景"},
		{"single", false, "ㄈㄥˉㄐㄧㄥˇㄨㄛˇ", 1, 1, "井"},
		{"toneless word", true, "ㄈㄥㄐㄧㄥㄨㄛ", 0, 2, "風景"},
		{"toneless single, last syllable open", true, "ㄈㄥㄐㄧㄥ", 1, 1, "井"},
		{"first symbols only", true, "ㄈㄐㄨ", 0, 2, "風景"},
		{"first symbols only, single", true, "ㄈㄐㄨ", 1, 1, "井"},
	} {
		t.Run(c.name, func(t *testing.T) {
			open := func() *touchProbe {
				setup := "s\t0\t0"
				if c.toneless {
					setup = fmt.Sprintf("s-touch\t0\t%d", touchFlags(true))
				}
				s := openProbe(t, sessiontest.Basic, setup)
				touchKeys(s, c.keys)
				return s
			}
			a, b := open(), open()
			want := pickFromCandidates(t, a, c.start, c.length, c.word)
			got := b.send(proto.Request{Type: proto.Fix, To: c.start, Length: c.length, Word: c.word})
			if slices.Contains(got.Notices, "沒有這個候選") || got.Text() != want.Text() {
				t.Fatalf("fix %q: %q %v, select: %q", c.word, got.Text(), got.Notices, want.Text())
			}
			if !reflect.DeepEqual(a.Cells, b.Cells) || !slices.Equal(a.Path, b.Path) {
				t.Fatalf("state differs:\nselect %+v %+v\nfix    %+v %+v", a.Cells, a.Path, b.Cells, b.Path)
			}
			if x, y := a.send(proto.Request{Type: proto.Commit}).Commit, b.send(proto.Request{Type: proto.Commit}).Commit; x != y || x == "" {
				t.Fatalf("sent %q, want %q", y, x)
			}
		})
	}
}

// A word that does not fit leaves everything as it was.
func TestFixRefusesWhatDoesNotFit(t *testing.T) {
	for _, c := range []struct {
		name          string
		start, length int
		word          string
	}{
		{"wrong reading", 0, 2, "麻煩"},
		{"length differs from the word", 0, 1, "風景"},
		{"past the end", 2, 2, "我想"},
		{"negative start", -1, 1, "風"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := openProbe(t, sessiontest.Basic, "s\t0\t0")
			touchKeys(s, "ㄈㄥˉㄐㄧㄥˇㄨㄛˇ")
			before := s.last
			cells, path := s.Cells, s.Path
			got := s.send(proto.Request{Type: proto.Fix, To: c.start, Length: c.length, Word: c.word})
			if !slices.Contains(got.Notices, "沒有這個候選") {
				t.Fatalf("accepted: %+v", got)
			}
			if got.Text() != before.Text() || !reflect.DeepEqual(s.Cells, cells) || !slices.Equal(s.Path, path) {
				t.Fatalf("changed: %q, cells %+v, path %+v", got.Text(), s.Cells, s.Path)
			}
		})
	}
}
