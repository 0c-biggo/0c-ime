//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func cursorWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct{ word, reading string }{
		{"他", "ㄊㄚ"}, {"她", "ㄊㄚ"}, {"它", "ㄊㄚ"},
		{"好", "ㄏㄠˇ"}, {"郝", "ㄏㄠˇ"}, {"我", "ㄨㄛˇ"},
		{"風", "ㄈㄥ"}, {"景", "ㄐㄧㄥˇ"}, {"井", "ㄐㄧㄥˇ"},
		{"風景", "ㄈㄥ ㄐㄧㄥˇ"}, {"風井", "ㄈㄥ ㄐㄧㄥˇ"},
	} {
		lex.Add(lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
		sys.SetUni(e.word, .001)
	}
	// 記憶體詞庫依加入順序列出同音詞，編譯後依詞面排序，井會先於景。
	// 明確指定初始組字，選「風」拆詞後也應保留「景」。
	sys.SetUni("風景", .00101)
	sys.SetUni("景", .00101)
	return lex, sys
}

func cursorChoose(t *testing.T, s *sessionBox, snap proto.Snapshot, text string) proto.Snapshot {
	t.Helper()
	if snap.Candidates != nil {
		for _, it := range snap.Candidates.Items {
			if it.Text == text {
				return s.send(proto.Request{Type: proto.Select, Index: it.ID})
			}
		}
	}
	t.Fatalf("missing %q: %+v", text, snap.Candidates)
	return snap
}

func cursorRange(t *testing.T, snap proto.Snapshot, start, length int) {
	t.Helper()
	if c := snap.Candidates; c == nil || c.Start != start || c.Length != length {
		t.Fatalf("range want %d/%d, got %+v", start, length, c)
	}
}

func TestCandidateCursorSingleCharacterDirectionAndEdges(t *testing.T) {
	for _, before := range []bool{false, true} {
		for _, at := range []int{0, 1, 2} {
			s := navBox(t, cursorWords, before, false)
			s.reading("ㄊㄚ")
			s.reading("ㄏㄠˇ")
			s.key(proto.KeyLeft)
			s.key(proto.KeyLeft)
			for range at {
				s.key(proto.KeyRight)
			}
			snap := s.key(proto.KeyDown)
			start := min(at, 1)
			if before {
				start = max(0, at-1)
			}
			cursorRange(t, snap, start, 1)
			want, chosen := "她好", "她"
			if start == 1 {
				want, chosen = "他郝", "郝"
			}
			snap = cursorChoose(t, s, snap, chosen)
			if snap.Text() != want || snap.Cursor.Rune != at || snap.Commit != "" {
				t.Fatalf("before=%v at=%d: %+v", before, at, snap)
			}
			if s.key(proto.KeyEnter).Commit != want {
				t.Fatal("commit changed selected text")
			}
		}
	}
}

func TestCandidateBeforeCursorWholeWordAndLengthAnchor(t *testing.T) {
	s := navBox(t, cursorWords, true, false)
	for _, syl := range []string{"ㄨㄛˇ", "ㄈㄥ", "ㄐㄧㄥˇ", "ㄏㄠˇ"} {
		s.reading(syl)
	}
	// Lock the fixture's segmentation explicitly, without depending on scores.
	s.send(proto.Request{Type: proto.Cursor, To: 3})
	cursorChoose(t, s, s.send(proto.Request{Type: proto.Candidates, Length: 2}), "風景")
	s.send(proto.Request{Type: proto.Cursor, To: 3})
	snap := s.key(proto.KeyDown)
	cursorRange(t, snap, 1, 2)
	// Tab wraps to the single character immediately before the original caret.
	snap = s.key(proto.KeyTab)
	cursorRange(t, snap, 2, 1)
	// Walking beyond the first single-character candidate returns to the word,
	// keeping its right edge at the caret instead of extending into 好.
	snap = s.key(proto.KeyUp)
	cursorRange(t, snap, 1, 2)
	snap = cursorChoose(t, s, snap, "風井")
	if snap.Text() != "我風井好" || snap.Cursor.Rune != 3 {
		t.Fatalf("%+v", snap)
	}
	// Continue at the unchanged caret: the new character belongs before 好.
	snap = s.reading("ㄨㄛˇ")
	if snap.Text() != "我風井我好" || snap.Cursor.Rune != 4 {
		t.Fatalf("%+v", snap)
	}
}

func TestCandidateBeforeCursorInsideWordAndCancel(t *testing.T) {
	s := navBox(t, cursorWords, true, false)
	s.reading("ㄈㄥ")
	s.reading("ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	cursorChoose(t, s, s.send(proto.Request{Type: proto.Candidates, Length: 2}), "風景")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	before := s.last
	snap := s.key(" ")
	cursorRange(t, snap, 0, 1)
	snap = s.key(proto.KeyEscape)
	if snap.Candidates != nil || snap.Text() != before.Text() || snap.Cursor != before.Cursor {
		t.Fatalf("cancel altered composition: %+v", snap)
	}
}

func TestCandidateBeforeCursorLiteralAndMixedBoundaries(t *testing.T) {
	for _, literal := range []string{"，", "hello", "👨‍👩‍👧‍👦"} {
		s := navBox(t, cursorWords, true, false)
		s.reading("ㄊㄚ")
		navLiteral(t, s, literal)
		s.reading("ㄏㄠˇ")
		snap := s.key(proto.KeyDown)
		cursorRange(t, snap, 1+utf8.RuneCountInString(literal), 1)
		for range 5 {
			snap = s.key(proto.KeyTab)
			cursorRange(t, snap, 1+utf8.RuneCountInString(literal), 1)
		}
		snap = cursorChoose(t, s, snap, "郝")
		if snap.Text() != "他"+literal+"郝" {
			t.Fatalf("%+v", snap)
		}
		s.key(proto.KeyLeft)
		snap = s.key(proto.KeyDown)
		start, length := utf8.RuneCountInString(literal), 1
		if literal == "👨‍👩‍👧‍👦" {
			start, length = 1, utf8.RuneCountInString(literal)
		}
		if snap.Candidates == nil || snap.Candidates.Start != start || snap.Candidates.Length != length {
			t.Fatalf("literal grapheme range: %+v", snap.Candidates)
		}
	}
	// Pending mixed keys still open their own spelling candidates, even when
	// the Chinese reselection direction is before the cursor.
	p := basicStyle()
	p.Behavior.CandidateCursor = "before"
	s := openStyledBox(t, sessiontest.Basic, ipcMixedInput, p)
	s.typeKeys("hello")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || snap.Candidates.StepKeys || !slices.Contains(itemTexts(snap), "hello") {
		t.Fatalf("%+v", snap)
	}
}

// 後方模式（Linux／Windows 預設）的游標在組字尾端時，後面沒有字可選；改選結束在游標的詞，
// 換詞長也以游標為詞尾。打完一句回頭改最後一個詞是常見操作，不能只改最後一個字。
func TestCandidateAfterCursorAtTailSelectsWordEndingAtCaret(t *testing.T) {
	s := openBox(t, cursorWords, 0)
	for _, syl := range []string{"ㄨㄛˇ", "ㄈㄥ", "ㄐㄧㄥˇ"} {
		s.reading(syl)
	}
	if s.engine.info()["candidate_cursor"] != "after" {
		t.Fatal("fixture must use the after-cursor default")
	}
	snap := s.key(proto.KeyDown)
	cursorRange(t, snap, 1, 2)
	if snap.Text() != "我風景" || snap.Cursor.Rune != 3 {
		t.Fatalf("opening changed composition: %+v", snap)
	}
	// Tab 由整詞換到游標前的單字，再回到整詞；右緣固定在游標。
	cursorRange(t, s.key(proto.KeyTab), 2, 1)
	cursorRange(t, s.key(proto.KeyTab), 1, 2)
	// 詞的候選後面接著列游標前那個字的單字（#161）：往下走進單字，範圍換成那個字，往上回到詞。
	for range navSplit(s.last) {
		snap = s.key(proto.KeyDown)
	}
	cursorRange(t, snap, 2, 1)
	snap = s.key(proto.KeyUp)
	cursorRange(t, snap, 1, 2)
	// 走過清單尾端：單字已經列過，沒有其他多字詞長，回到第一個詞。
	s.key(proto.KeyEnd)
	snap = s.key(proto.KeyDown)
	cursorRange(t, snap, 1, 2)
	if snap.Candidates.Highlight != 0 {
		t.Fatalf("past the end must wrap to the first word: %+v", snap.Candidates)
	}
	s.key(proto.KeyDown) // 回到原本反白的整詞，下面照舊改選風井
	snap = s.key(proto.KeyUp)
	snap = cursorChoose(t, s, snap, "風井")
	if snap.Text() != "我風井" || snap.Cursor.Rune != 3 || snap.Candidates != nil {
		t.Fatalf("%+v", snap)
	}
	// 游標留在句尾，接著打字接在選好的詞後面。
	snap = s.reading("ㄏㄠˇ")
	if snap.Text() != "我風井好" || snap.Cursor.Rune != 4 {
		t.Fatalf("%+v", snap)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "我風井好" {
		t.Fatalf("commit %q", got)
	}
	// 手選整詞照常學習：記下這個讀音的選擇，下一次直接打出來。
	learned := navStore(t, s)
	if !learned.Readings["風井\t"+zhuyin.Key(zhuyin.ParseReading("ㄈㄥ ㄐㄧㄥˇ"))] {
		t.Fatalf("whole-word pick not learned: %v", learned.Readings)
	}
	s.engine.close(s.id)
	s.id = s.engine.open(proto.ModeZhuyin)
	s.reading("ㄈㄥ")
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "風井" {
		t.Fatalf("learned pick not reused: %q", got)
	}
}

// 句尾以外的位置維持後方模式：選游標所在的字或由游標開始的詞。
func TestCandidateAfterCursorAwayFromTailUnchanged(t *testing.T) {
	for _, tc := range []struct{ at, start, length int }{{0, 0, 1}, {1, 1, 2}, {2, 2, 1}} {
		s := openBox(t, cursorWords, 0)
		for _, syl := range []string{"ㄨㄛˇ", "ㄈㄥ", "ㄐㄧㄥˇ"} {
			s.reading(syl)
		}
		s.send(proto.Request{Type: proto.Cursor, To: tc.at})
		cursorRange(t, s.key(proto.KeyDown), tc.start, tc.length)
		if s.last.Cursor.Rune != tc.at {
			t.Fatalf("at=%d opened before the cursor", tc.at)
		}
	}
}

// 句尾是標點、英文或接在它們後面的中文時，開窗不跨越原樣片段。
func TestCandidateAfterCursorAtTailLiteralBoundaries(t *testing.T) {
	// 句尾符號仍開符號替換清單。
	s := openBox(t, cursorWords, 0)
	s.reading("ㄊㄚ")
	navLiteral(t, s, "，")
	snap := s.key(proto.KeyDown)
	cursorRange(t, snap, 1, 1)
	if !slices.Contains(itemTexts(snap), "，") || len(snap.Candidates.Items) < 2 {
		t.Fatalf("tail punctuation should open symbol alternatives: %+v", snap.Candidates)
	}
	alt := snap.Candidates.Items[1]
	snap = s.send(proto.Request{Type: proto.Select, Index: alt.ID})
	if snap.Text() != "他"+alt.Text || snap.Cursor.Rune != 2 {
		t.Fatalf("symbol replacement: %+v", snap)
	}

	// 標點後的整詞：只往左延伸到標點為止。
	s = openBox(t, cursorWords, 0)
	s.reading("ㄊㄚ")
	navLiteral(t, s, "，")
	s.reading("ㄈㄥ")
	s.reading("ㄐㄧㄥˇ")
	cursorRange(t, s.key(proto.KeyDown), 2, 2)
	for range 4 {
		c := s.key(proto.KeyTab).Candidates
		if c == nil || c.Start < 2 || c.Start+c.Length != 4 {
			t.Fatalf("Tab crossed the literal: %+v", c)
		}
	}

	// 中英混打：未完成的英文仍開拼字候選；英文後的中文在句尾選自己的詞，不碰英文。
	m := mixedSession(t)
	m.typeKeys("hello")
	if m.key(proto.KeyDown); m.last.Candidates == nil || !slices.Contains(itemTexts(m.last), "hello") {
		t.Fatalf("pending English: %+v", m.last.Candidates)
	}
	m = mixedSession(t)
	if got := m.typeKeys("ji3hellot ").Text(); got != "我hello吃" {
		t.Fatalf("fixture: %q", got)
	}
	end := m.last.Cursor.Rune
	cursorRange(t, m.key(proto.KeyDown), end-1, 1)
	for range 3 {
		c := m.key(proto.KeyTab).Candidates
		if c == nil || c.Start != end-1 || c.Length != 1 {
			t.Fatalf("Tab crossed English: %+v", c)
		}
	}
}

func navBox(t *testing.T, words sessionWords, before, advance bool) *sessionBox {
	t.Helper()
	p := basicStyle()
	if before {
		p.Behavior.CandidateCursor = "before"
	}
	p.Behavior.AdvanceAfterSelect = advance
	return openStyledBox(t, words, 0, p)
}

// 讓外殼在未完成注音時插入原樣片段。
func navLiteral(t *testing.T, s *sessionBox, literal string) {
	t.Helper()
	before := s.last.Text()
	s.key("t")
	if snap := s.send(proto.Request{Type: proto.Literal, Word: literal}); snap.Text() != before+literal {
		t.Fatalf("literal %q: %+v", literal, snap)
	}
}

type navLearning struct {
	Readings map[string]bool
	Picked   map[string][]string
}

func navStore(t *testing.T, s *sessionBox) navLearning {
	t.Helper()
	e := s.engine
	e.advance(e.conn)
	var st navLearning
	if err := json.Unmarshal(dataRead(t, filepath.Dir(e.user), "user.json"), &st); err != nil {
		t.Fatal(err)
	}
	return st
}
