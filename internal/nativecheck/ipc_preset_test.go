//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

const ipcAutocomplete = 1 << 2

func styleBox(t *testing.T, name string, flags int) *sessionBox {
	t.Helper()
	p, ok := inputstyle.Get(name)
	if !ok {
		t.Fatal(name)
	}
	return openStyledBox(t, sessiontest.Basic, flags, p)
}

func TestOriginalStylePreservesLegacySequences(t *testing.T) {
	for _, sequence := range [][]string{
		{"j", "i", "3", "<", proto.KeyDown, " ", proto.KeyEnter, proto.KeyEnter},
		{"w", "u", "/", "3", proto.KeyTab, proto.KeyBackTab, proto.KeyEscape},
		{"`", proto.KeyPageDown, proto.KeyEnter, proto.KeyEnter},
	} {
		p, _ := inputstyle.Get("0c")
		a := openStyledBox(t, sessiontest.Basic, 0, p)
		p.Rules = inputstyle.Rules{}
		b := openStyledBox(t, sessiontest.Basic, 0, p)
		for _, k := range sequence {
			sa, sb := a.key(k), b.key(k)
			if !reflect.DeepEqual(sa, sb) {
				t.Fatalf("0c changed at %q: %+v != %+v", k, sa, sb)
			}
		}
	}
}

func TestMcBopomofoCycleInSecondWordAndCaps(t *testing.T) {
	s := styleBox(t, "mcbopomofo", 0)
	s.reading("ㄨㄛˇ")
	s.reading("ㄐㄧㄥˇ")
	if a := s.key(proto.KeyTab); a.Text() != "我井" {
		t.Fatalf("second word cycle: %+v", a)
	}
	s.key(proto.KeyEnter)
	s.send(proto.Request{Type: proto.CapsLock, On: true})
	if a := s.key("a"); !a.Handled || a.Commit != "a" {
		t.Fatalf("shell-translated lowercase must be committed: %+v", a)
	}
	if a := s.key("A"); !a.Handled || a.Commit != "A" {
		t.Fatalf("shell-normalized Caps+Shift must commit uppercase: %+v", a)
	}
}

func TestCustomCandidateSelectionAndCommit(t *testing.T) {
	p, _ := inputstyle.Get("0c")
	p.Rules.CandidateSpace = "select"
	p.Rules.CandidateEnter = "commit"
	s := openStyledBox(t, sessiontest.Basic, 0, p)
	s.reading("ㄐㄧㄥˇ")
	s.key(proto.KeyDown)
	s.key(proto.KeyDown)
	if a := s.key(" "); a.Text() != "井" || a.Candidates != nil || a.Commit != "" {
		t.Fatalf("Space select: %+v", a)
	}
	s.key(proto.KeyDown)
	if a := s.key(proto.KeyEnter); a.Commit == "" || a.Text() != "" {
		t.Fatalf("Enter select and commit: %+v", a)
	}
}

func TestMicrosoftWidthIsStateAndIncludesEnglish(t *testing.T) {
	s := styleBox(t, "microsoft", 0)
	if a := s.key(proto.KeyShiftSpace); !a.FullWidth || a.Text() != "" || a.Commit != "" {
		t.Fatalf("toggle: %+v", a)
	}
	s.send(proto.Request{Type: proto.Mode, On: true})
	for _, c := range []struct{ k, w string }{{"a", "ａ"}, {"A", "Ａ"}, {"1", "１"}, {" ", "　"}} {
		if a := s.key(c.k); !a.Handled || a.Commit != c.w {
			t.Fatalf("%q: %+v", c.k, a)
		}
	}
	if a := s.key(proto.KeyShiftSpace); a.FullWidth {
		t.Fatal("width did not toggle back")
	}
	if a := s.key("a"); a.Handled {
		t.Fatal("halfwidth idle English should pass through")
	}
	s.send(proto.Request{Type: proto.Mode, On: false})
	s.reading("ㄨㄛˇ")
	if a := s.key(proto.KeyShiftSpace); a.Text() != "我" || a.Commit != "" {
		t.Fatalf("toggle touched composition: %+v", a)
	}
	if a := s.key(proto.KeyEnter); a.Commit != "我" || !a.FullWidth {
		t.Fatalf("commit should retain width: %+v", a)
	}
}

func TestMicrosoftPrefixAndInlineUp(t *testing.T) {
	s := styleBox(t, "microsoft", 0)
	if a := s.key("`"); a.Text() != "`" || a.Candidates != nil {
		t.Fatalf("prefix: %+v", a)
	}
	if a := s.key(","); a.Text() != "，" {
		t.Fatalf("prefixed punctuation: %+v", a)
	}
	s.key(proto.KeyEnter)
	s.reading("ㄐㄧㄥˇ")
	if a := s.key(proto.KeyUp); a.Text() != "井" || a.Candidates != nil || a.Commit != "" {
		t.Fatalf("inline Up: %+v", a)
	}
	s.key(proto.KeyDown)
	if a := s.key(proto.KeyTab); a.Candidates == nil || a.Candidates.Columns != 5 {
		t.Fatalf("expand grid: %+v", a)
	}
}

func TestMicrosoftPrefixCancellationPreservesComposition(t *testing.T) {
	s := styleBox(t, "microsoft", 0)
	s.reading("ㄨㄛˇ")
	s.key("`")
	if a := s.key(proto.KeyEscape); a.Text() != "我" || a.Commit != "" {
		t.Fatalf("Escape must cancel just the prefix: %+v", a)
	}
	s.key("`")
	if a := s.key(proto.KeyEnter); a.Commit != "我`" || a.Text() != "" {
		t.Fatalf("Enter must preserve the displayed raw prefix: %+v", a)
	}
	s.key("`")
	// Navigation does not reinterpret a named key as a printable symbol.
	if a := s.key(proto.KeyLeft); a.Text() != "`" {
		t.Fatalf("named key discarded prefix: %+v", a)
	}
	if a := s.key(","); a.Text() != "，" {
		t.Fatalf("prefix was not consumed once: %+v", a)
	}
	s.key(proto.KeyEnter)
	if a := s.key(","); a.Text() != "ㄝ" {
		t.Fatalf("prefix survived commit: %+v", a)
	}
}

func TestMicrosoftObservedRawAndPrefixPunctuation(t *testing.T) {
	for _, tc := range []struct{ key, wide, prefix string }{
		{"\\", "＼", "＼"}, {"'", "’", "、"}, {"\"", "＂", "＂"}, {"<", "＜", "＜"}, {">", "＞", "＞"}, {"?", "？", "？"},
	} {
		s := styleBox(t, "microsoft", 0)
		if a := s.key(tc.key); a.Handled || a.Commit != "" || a.Text() != "" {
			t.Fatalf("halfwidth idle %q must reach app: %+v", tc.key, a)
		}
		s.key(proto.KeyShiftSpace)
		if a := s.key(tc.key); a.Text() != tc.wide || a.Commit != "" {
			t.Fatalf("Chinese fullwidth %q: %+v", tc.key, a)
		}
		s.key(proto.KeyEscape)
		s.send(proto.Request{Type: proto.Mode, On: true})
		if a := s.key(tc.key); a.Text() != tc.wide || a.Commit != "" {
			t.Fatalf("English fullwidth %q: %+v", tc.key, a)
		}
		s.key(proto.KeyEscape)
		s.send(proto.Request{Type: proto.Mode, On: false})
		s.key(proto.KeyShiftSpace)
		s.key("`")
		if a := s.key(tc.key); a.Text() != tc.prefix {
			t.Fatalf("prefix %q: %+v", tc.key, a)
		}
	}
}

func TestMicrosoftRawPunctuationInComposition(t *testing.T) {
	for _, r := range []string{"\\", "'", "<"} {
		s := styleBox(t, "microsoft", 0)
		s.key("s")
		s.key("u")
		if a := s.key(r); a.Commit != r || a.Text() != "" {
			t.Fatalf("unfinished reading + raw %q: %+v", r, a)
		}
		s.reading("ㄨㄛˇ")
		if a := s.key(r); a.Commit != "" || a.Text() != "我"+r {
			t.Fatalf("completed word + raw %q: %+v", r, a)
		}
		if a := s.key(proto.KeyEscape); a.Commit != "" || a.Text() != "" {
			t.Fatalf("Esc should clear marked raw punctuation: %+v", a)
		}
		s.reading("ㄨㄛˇ")
		s.key(proto.KeyDown)
		if a := s.key(r); a.Candidates == nil || a.Text() != "我" || a.Commit != "" {
			t.Fatalf("candidate raw must be ignored: %+v", a)
		}
	}
}

func TestStyleLiteralPreservesPendingEnglishOrder(t *testing.T) {
	for _, word := range []string{"h", "he"} {
		s := styleBox(t, "microsoft", ipcAutocomplete)
		s.send(proto.Request{Type: proto.Mode, On: true})
		for _, r := range word {
			s.key(string(r))
		}
		s.key(proto.KeyShiftSpace)
		// Wide English has no completions: the pending word ends as typed, in
		// order, instead of keeping every later wide key marked (#233).
		if a := s.key("x"); a.Commit != word+"ｘ" || a.Text() != "" || a.Candidates != nil {
			t.Fatalf("%q + wide x reordered or accepted completion: %+v", word, a)
		}
		if a := s.key("y"); a.Commit != "ｙ" || a.Text() != "" {
			t.Fatalf("later wide key stayed marked: %+v", a)
		}
	}
}

func TestStyleLiteralPreservesMixedRunAndShiftCommit(t *testing.T) {
	for _, tc := range []struct {
		style, key, suffix string
		width, commit      bool
	}{
		{"microsoft", "A", "Ａ", true, false},
		{"mcbopomofo", "\\", "\\", false, false}, // 打到一半的英文收下 \（C:\Users，#233）
		{"mcbopomofo", "A", "A", false, true},
	} {
		s := styleBox(t, tc.style, ipcMixedInput)
		var before proto.Snapshot
		for _, r := range "hello" {
			before = s.key(string(r))
		}
		if tc.width {
			s.key(proto.KeyShiftSpace)
		}
		a := s.key(tc.key)
		want := before.Text() + tc.suffix
		if tc.commit {
			if a.Commit != want || a.Text() != "" {
				t.Fatalf("Shift commit: got %+v want %q", a, want)
			}
		} else {
			if a.Text() != want || a.Commit != "" {
				t.Fatalf("style literal: got %+v want %q", a, want)
			}
			if a = s.key(proto.KeyEnter); a.Commit != want {
				t.Fatalf("commit: got %+v want %q", a, want)
			}
		}
	}
}

func TestMcBopomofoCycleAndShiftSpace(t *testing.T) {
	s := styleBox(t, "mcbopomofo", 0)
	s.reading("ㄐㄧㄥˇ")
	if a := s.key(proto.KeyTab); a.Text() != "井" || a.Candidates != nil || a.Cursor.Rune != 1 {
		t.Fatalf("next: %+v", a)
	}
	if a := s.key(proto.KeyBackTab); a.Text() != "景" || a.Candidates != nil {
		t.Fatalf("previous: %+v", a)
	}
	if a := s.key(proto.KeyEscape); a.Text() != "景" {
		t.Fatalf("Esc cleared completed word: %+v", a)
	}
	if a := s.key(proto.KeyShiftSpace); a.Commit != "景 " || a.FullWidth {
		t.Fatalf("ShiftSpace: %+v", a)
	}
	s.reading("ㄨㄛˇ")
	s.reading("ㄔ")
	s.key(proto.KeyLeft)
	if a := s.key(proto.KeyShiftSpace); a.Text() != "我 吃" || a.Commit != "" {
		t.Fatalf("middle space: %+v", a)
	}
	if a := s.key("A"); a.Commit != "我 吃A" || a.Text() != "" {
		t.Fatalf("ShiftLetter: %+v", a)
	}
	if a := s.key("\\"); a.Text() != "＼" {
		t.Fatalf("backslash: %+v", a)
	}
	if a := s.key(proto.KeyTab); a.Text() != "／" {
		t.Fatalf("slash cycle: %+v", a)
	}
}

func TestChewingWidthAndHorizontalNavigation(t *testing.T) {
	s := styleBox(t, "chewing", 0)
	s.key(proto.KeyShiftSpace)
	if a := s.key("["); a.Text() != "「" {
		t.Fatalf("Chinese punctuation unaffected by width: %+v", a)
	}
	s.key(proto.KeyEnter)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if a := s.key("["); a.Commit != "〔" {
		t.Fatalf("English width table: %+v", a)
	}
	s.send(proto.Request{Type: proto.Mode, On: false})
	s.reading("ㄐㄧㄥˇ")
	s.key(proto.KeyDown)
	if a := s.key(proto.KeyRight); a.Candidates == nil || a.Candidates.Highlight != 1 {
		t.Fatalf("horizontal right: %+v", a)
	}
	if a := s.key(proto.KeyEnter); a.Candidates != nil || a.Text() != "井" || a.Commit != "" {
		t.Fatalf("Enter selects only: %+v", a)
	}
}

func TestAppleShiftDeleteReopensTone(t *testing.T) {
	for _, deleteKey := range []string{proto.KeyShiftDelete, proto.KeyShiftBackspace} {
		s := styleBox(t, "macos", 0)
		s.reading("ㄐㄧㄥˇ")
		if a := s.key(deleteKey); a.Text() != "ㄐㄧㄥ" {
			t.Fatalf("%s remove tone: %+v", deleteKey, a)
		}
		if a := s.key("3"); a.Text() != "景" {
			t.Fatalf("retype tone: %+v", a)
		}
	}
}

func TestStyleCandidatePageSizeAndSpace(t *testing.T) {
	p, _ := inputstyle.Get("mcbopomofo")
	p.Behavior = basicStyle().Behavior
	s := openStyledBox(t, sessiontest.Many, 0, p)
	s.reading("ㄕˋ")
	a := s.key(proto.KeyDown)
	if a.Candidates == nil {
		t.Fatal("no candidates")
	}
	if len(a.Candidates.Items) != 9 {
		t.Fatalf("page size: %+v", a.Candidates)
	}
	if a = s.key("0"); a.Candidates == nil {
		t.Fatal("0 should not select tenth item in 9-item page")
	}
	if a = s.key(" "); a.Candidates == nil || a.Candidates.Page != 1 {
		t.Fatalf("Space pages: %+v", a)
	}
	if a = s.key(proto.KeyEnter); a.Candidates != nil || a.Commit != "" {
		t.Fatalf("Enter selects: %+v", a)
	}
}

// 候選窗的 Tab 設為展開多排時，左右鍵仍依目前排列操作（GitHub #135）。
func TestCandidateTabGridKeepsArrowNavigation(t *testing.T) {
	p, _ := inputstyle.Get("microsoft")
	s := openStyledBox(t, sessiontest.Many, 0, p)
	s.reading("ㄕˋ")
	check := func(key string, page, cols, highlight int) *proto.CandidateList {
		t.Helper()
		c := s.key(key).Candidates
		if c == nil || c.Page != page || c.Columns != cols || c.Highlight != highlight {
			t.Fatalf("%s 預期頁索引 %d、欄數 %d、反白 %d，得到 %+v", key, page, cols, highlight, c)
		}
		return c
	}
	first := check(proto.KeyDown, 0, 0, 0)
	check(proto.KeyRight, 1, 0, 0)
	check(proto.KeyLeft, 0, 0, 0)
	expanded := check(proto.KeyTab, 0, 5, 0)
	if first.Title != "修改「是」 · Tab 展開多排" || expanded.Title != "修改「是」" {
		t.Errorf("展開前後的提示 %q / %q", first.Title, expanded.Title)
	}
	check(proto.KeyRight, 0, 5, 1)
	check(proto.KeyLeft, 0, 5, 0)
	check(proto.KeyPageDown, 1, 5, 0)
	check(proto.KeyPageUp, 0, 5, 0)
	s.key(proto.KeyEscape)
	check(proto.KeyDown, 0, 0, 0)
}
