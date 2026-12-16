//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func requirePhoneticPreview(t *testing.T, snap proto.Snapshot, original, target string, start int) {
	t.Helper()
	if snap.Text() != original || snap.Candidates != nil || snap.SuggestionEdit == nil || snap.SuggestionEdit.Start != start || snap.SuggestionEdit.Text != target || snap.Suggestion != string([]rune(original)[start:])+" → "+target {
		t.Fatalf("unexpected preview: %+v", snap)
	}
}

func TestPhoneticTabPreviewAcceptAndLiteralEnter(t *testing.T) {
	for _, before := range []bool{false, true} {
		for _, accept := range []bool{false, true} {
			s := navBox(t, splitTypoWords, before, false)
			snap := fzType(s, typoReading)
			requirePhoneticPreview(t, snap, "一年難盡", "一言難盡", 0)
			want := "一年難盡"
			if accept {
				snap = s.key(proto.KeyTab)
				want = "一言難盡"
				if !snap.Handled || snap.Text() != want || snap.Commit != "" || snap.Candidates != nil || fzStyled(snap, proto.StyleLocked) != want || snap.Cursor.Rune != 4 {
					t.Fatalf("Tab did not accept exactly once: %+v", snap)
				}
			}
			if got := s.key(proto.KeyEnter).Commit; got != want {
				t.Fatalf("commit %q, want %q", got, want)
			}
			if accept {
				st := fzLearning(t, s)
				if st.Uni[want] != 0 || st.Uses[want] != 0 || strings.Contains(strings.Join(st.PhraseOrder, ","), want) {
					t.Fatal("assisted repair learned as independent evidence")
				}
			}
		}
	}
}

func TestPhoneticTabCompatibleManualChoiceAndUndo(t *testing.T) {
	for _, undoKey := range []string{proto.KeyBackspace, proto.KeyEscape} {
		s := splitTypoSession(t)
		fzType(s, typoReading)
		fzSelect(t, s, 3, 1, "盡")
		snap := s.send(proto.Request{Type: proto.Cursor, To: 4})
		requirePhoneticPreview(t, snap, "一年難盡", "一言難盡", 0)
		original := slices.Clone(snap.Preedit)
		if got := s.key(proto.KeyTab).Text(); got != "一言難盡" {
			t.Fatalf("Tab did not accept the repair: %q", got)
		}
		s.send(proto.Request{Type: proto.Display, Columns: 1})
		if got := s.key(undoKey).Text(); got != "一年難盡" || !slices.Equal(s.last.Preedit, original) || s.last.Cursor.Rune != 4 {
			t.Fatalf("undo lost original/locks: %q %+v", got, s.last.Preedit)
		}
		if got := s.key(proto.KeyEnter).Commit; got != "一年難盡" {
			t.Fatal(got)
		}
	}
}

func TestPhoneticTabProtectsManualTextAndUnrelatedPrefix(t *testing.T) {
	s := splitTypoSession(t)
	fzType(s, "ㄨㄛˇ "+typoReading)
	fzSelect(t, s, 0, 1, "我")
	snap := s.send(proto.Request{Type: proto.Cursor, To: 5})
	requirePhoneticPreview(t, snap, "我一年難盡", "一言難盡", 1)
	if got := s.send(proto.Request{Type: proto.Accept}).Text(); got != "我一言難盡" || len(s.last.Preedit) == 0 || s.last.Preedit[0].Style != proto.StyleLocked || s.last.Preedit[0].Text != "我" {
		t.Fatal(got, s.last.Preedit)
	}
	s = splitTypoSession(t)
	fzType(s, typoReading)
	fzSelect(t, s, 0, 2, "一年")
	s.send(proto.Request{Type: proto.Cursor, To: 4})
	if s.last.SuggestionEdit != nil || s.key(proto.KeyTab).Text() != "一年難盡" {
		t.Fatal("Tab overwrote manually chosen 一年")
	}
	s = typoSession(t)
	fzType(s, "ㄊㄞˋ ㄆㄧㄥˊ ㄕㄥˋ ㄕˋ")
	fzSelect(t, s, 0, 4, "泰平盛世")
	s.send(proto.Request{Type: proto.Cursor, To: 4})
	if s.key(proto.KeyTab).Text() != "泰平盛世" || s.key(proto.KeyEnter).Commit != "泰平盛世" {
		t.Fatal("deliberate name overwritten")
	}
}

func TestPhoneticTabContinuedTypingExpiresUndo(t *testing.T) {
	s := splitTypoSession(t)
	fzType(s, typoReading)
	s.key(proto.KeyTab)
	if got := s.reading("ㄨㄛˇ").Text(); got != "一言難盡我" {
		t.Fatal(got)
	}
	if snap := s.key(proto.KeyBackspace); snap.Text() != "一言難盡" || fzStyled(snap, proto.StyleLocked) != "一言難盡" {
		t.Fatalf("ordinary Backspace undid the repair instead of new input: %+v", snap)
	}
	// 重新開啟候選，原始讀音仍在，手選的修正仍列為近音。
	if it, ok := fzFind(fzList(s, 0, 4), "一言難盡"); !ok || it.Note != "近音 "+repairReading {
		t.Fatalf("repair lost its physical reading: %+v", it)
	}
}

func TestPhoneticTabScopeAndBoundaries(t *testing.T) {
	for _, tc := range []struct {
		typed, target, reading string
		want                   bool
	}{
		{typoReading, "一言難盡", repairReading, true},
		{typoReading + " ㄚ", "一言難盡啊", repairReading + " ㄚ", true},
		{"ㄧ ㄋㄧㄢˊ ㄋㄢˊ ㄐㄧㄥˋ", "一言難盡", repairReading, false},
		{"ㄧ ㄋㄧㄢˇ ㄋㄢˊ ㄐㄧㄣˋ", "一言難盡", repairReading, false},
		{"ㄏㄢˋ ㄏㄨㄚˋ", "漫畫", "ㄇㄢˋ ㄏㄨㄚˋ", false},
		{"ㄌㄧㄣˊ ㄒㄧㄢ ㄕㄥ", "劉先生", "ㄌㄧㄡˊ ㄒㄧㄢ ㄕㄥ", false},
	} {
		s := fuzzySession(t, fuzzy.Config{}, append(sessiontest.FuzzyFillers(tc.typed), fzWord{tc.target, tc.reading, .1})...)
		fzType(s, tc.typed)
		if got := s.last.SuggestionEdit != nil && s.last.SuggestionEdit.Text == tc.target; got != tc.want {
			t.Fatalf("%s: preview %v, want %v", tc.typed, got, tc.want)
		}
	}
	s := splitTypoSession(t)
	fzType(s, typoReading)
	s.key("r") // unfinished ㄐ hides the preview; Tab cannot accept stale text
	if s.last.SuggestionEdit != nil || s.key(proto.KeyTab).Text() == "一言難盡" {
		t.Fatal("accepted with pending phonetics")
	}
	s.key(proto.KeyBackspace)
	if snap := s.key(proto.KeyDown); snap.Candidates == nil || snap.SuggestionEdit != nil {
		t.Fatalf("expected picker without preview: %+v", snap)
	} else if _, ok := fzFind(snap.Candidates.Items, "一言難盡"); ok {
		t.Fatal("whole-word row still inserted in short-word picker")
	}
	s.key(proto.KeyEscape)
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	if s.last.SuggestionEdit != nil {
		t.Fatal("preview visible while editing middle")
	}
	s.send(proto.Request{Type: proto.Cursor, To: 4})
	s.key(",")
	if s.last.SuggestionEdit != nil {
		t.Fatal("repair crossed punctuation boundary")
	}
}

func TestPhoneticTabPrivateTransitionCannotAcceptStalePreview(t *testing.T) {
	s := splitTypoSession(t)
	fzType(s, typoReading)
	snap := s.send(proto.Request{Type: proto.Key, Key: proto.KeyTab, Private: true})
	if snap.Text() != "一年難盡" || snap.SuggestionEdit != nil {
		t.Fatalf("private transition: %+v", snap)
	}
}

func TestPhoneticTabSurvivesPassiveTypoCommits(t *testing.T) {
	lex, sys := sessiontest.SplitTypo(.001)
	s := fuzzyBox(t, fuzzy.Config{}, lex, sys)
	for range 4 {
		snap := fzType(s, typoReading)
		requirePhoneticPreview(t, snap, "一年難盡", "一言難盡", 0)
		s.key(proto.KeyEnter)
	}
}
