//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #161：候選窗開著時，目前詞長的候選後面接著列游標那個字的單字，翻頁就看得到，不必先按 Tab。

// shiwuWords 是回報裡的「如果事物」：ㄕˋ 有十個單字，詞與單字合起來超過一頁。
func shiwuWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		word, reading string
		p             float64
	}{
		{"如果", "ㄖㄨˊ ㄍㄨㄛˇ", .01}, {"如", "ㄖㄨˊ", .001}, {"果", "ㄍㄨㄛˇ", .001},
		{"事物", "ㄕˋ ㄨˋ", .002}, {"事務", "ㄕˋ ㄨˋ", .001}, {"飾物", "ㄕˋ ㄨˋ", .0001},
		{"是", "ㄕˋ", .01}, {"事", "ㄕˋ", .005}, {"試", "ㄕˋ", .004}, {"視", "ㄕˋ", .003},
		{"室", "ㄕˋ", .002}, {"式", "ㄕˋ", .002}, {"飾", "ㄕˋ", .001}, {"士", "ㄕˋ", .001},
		{"世", "ㄕˋ", .001}, {"市", "ㄕˋ", .001},
		{"物", "ㄨˋ", .003}, {"務", "ㄨˋ", .002}, {"誤", "ㄨˋ", .001},
	} {
		lex.Add(lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
		sys.SetUni(e.word, e.p)
	}
	return lex, sys
}

func typeRuguoShiwu(t *testing.T, s *sessionBox) {
	t.Helper()
	for _, y := range []string{"ㄖㄨˊ", "ㄍㄨㄛˇ", "ㄕˋ", "ㄨˋ"} {
		s.reading(y)
	}
	if got := s.last.Text(); got != "如果事物" {
		t.Fatalf("fixture decodes %q", got)
	}
}

// allItems 收集整張清單（所有頁），之後回到第一頁第一項。
func allItems(s *sessionBox) []proto.CandidateItem {
	var items []proto.CandidateItem
	for p := range s.last.Candidates.Pages {
		items = append(items, s.send(proto.Request{Type: proto.Page, Index: p}).Candidates.Items...)
	}
	s.send(proto.Request{Type: proto.Page, Index: 0})
	for i := range items {
		items[i].ID, items[i].Key = 0, "" // 兩張清單的 ID 起點與頁內位置不同，比對內容就好
	}
	return items
}

// 後方模式單字取詞的第一個字，前方模式取最後一個字（都是緊貼游標的那個字）；單字那一段與按 Tab
// 換到單字時的清單完全相同：排序、顯示原因、原樣注音都一樣。
func TestMixedListAppendsSinglesOfTheCaretCharacter(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before bool
		at     int
		single int
		char   string
	}{
		{"後方模式", false, 2, 2, "事"},
		{"前方模式", true, 4, 3, "物"},
		{"後方模式在句尾", false, 4, 3, "物"}, // 句尾改用前方的錨點（candidateBefore）
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := navBox(t, shiwuWords, tc.before, false)
			typeRuguoShiwu(t, s)
			s.send(proto.Request{Type: proto.Cursor, To: tc.at})
			snap := s.key(proto.KeyDown)
			cursorRange(t, snap, 2, 2)
			if snap.Candidates.Title != "修改「事物」 · Tab 切換詞長" {
				t.Fatalf("title %q", snap.Candidates.Title)
			}
			split := navSplit(s.last)
			mixed := allItems(s)
			if got := navTexts(mixed[:split]); !slices.Equal(got, []string{"事物", "事務", "飾物"}) {
				t.Fatalf("words first: %v", navTexts(mixed))
			}
			// 反白走進單字：範圍與標題都換成游標那個字。
			for range split {
				snap = s.key(proto.KeyDown)
			}
			cursorRange(t, snap, tc.single, 1)
			if want := "修改「" + tc.char + "」 · Tab 切換詞長"; snap.Candidates.Title != want {
				t.Fatalf("title %q, want %q", snap.Candidates.Title, want)
			}
			if snap.Text() != "如果事物" || snap.Commit != "" {
				t.Fatal("moving the highlight must not change the composition")
			}
			// Tab 照舊換到下一種詞長；這裡只有單字，清單與混合清單的單字段相同。
			snap = s.key(proto.KeyTab)
			cursorRange(t, snap, tc.single, 1)
			if navSplit(s.last) != 0 {
				t.Fatal("a single-character list stays as it was")
			}
			singles := allItems(s)
			if !slices.Equal(mixed[split:], singles) {
				t.Fatalf("singles differ\nmixed %+v\nalone %+v", mixed[split:], singles)
			}
			if last := singles[len(singles)-1].Text; !strings.HasPrefix(last, "ㄕ") && !strings.HasPrefix(last, "ㄨ") {
				t.Fatalf("raw zhuyin must stay last: %q", last)
			}
			// 再按 Tab 回到兩個字的混合清單。
			cursorRange(t, s.key(proto.KeyTab), 2, 2)
			if navSplit(s.last) != split {
				t.Fatal("Tab back must reopen the mixed list")
			}
		})
	}
}

// 選單字只換掉游標那個字，選詞照舊換整個詞；兩種都手選鎖定，數字鍵、Enter 與 Select 請求一致。
func TestMixedListSelection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		keys  []string
		text  string
		lock  int
		lockN int
	}{
		{"數字鍵選詞", []string{"2"}, "如果事務", 2, 2},
		{"翻到第二頁選單字", []string{proto.KeyPageDown, "1"}, "如果", 2, 1},
		// 單字段依選了之後的整句排序（#172）：「事」「飾」在「事物」「飾物」裡，排在詞頻最高的「是」前面。
		{"方向鍵走到單字按 Enter", []string{proto.KeyDown, proto.KeyDown, proto.KeyDown, proto.KeyDown, proto.KeyDown, proto.KeyEnter}, "如果是", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openBox(t, shiwuWords, 0)
			typeRuguoShiwu(t, s)
			s.send(proto.Request{Type: proto.Cursor, To: 2})
			snap := s.key(proto.KeyDown)
			for _, k := range tc.keys {
				snap = s.key(k)
			}
			if snap.Candidates != nil || snap.Commit != "" || !strings.HasPrefix(snap.Text(), tc.text) || len([]rune(snap.Text())) != 4 {
				t.Fatalf("got %+v", snap)
			}
			// 從外殼看到的 locked 樣式核對手選範圍。
			at, start, n := 0, -1, 0
			for _, seg := range snap.Preedit {
				size := utf8.RuneCountInString(seg.Text)
				if seg.Style == proto.StyleLocked {
					if start < 0 {
						start = at
					}
					n += size
				}
				at += size
			}
			if start != tc.lock || n != tc.lockN {
				t.Fatalf("locks %+v", snap.Preedit)
			}
			if snap.Cursor.Rune != 2 {
				t.Fatalf("cursor moved without advance-after-select: %d", snap.Cursor.Rune)
			}
		})
	}
}

// 選單字之後學到的是單字（下一次開窗排第一），不是被換掉的詞。
func TestMixedListSingleSelectionLearnsTheCharacter(t *testing.T) {
	s := openBox(t, shiwuWords, 0)
	typeRuguoShiwu(t, s)
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	snap := cursorChoose(t, s, s.key(proto.KeyDown), "試")
	if !strings.HasPrefix(snap.Text(), "如果試") {
		t.Fatalf("%q", snap.Text())
	}
	s.key(proto.KeyEnter)
	if !slices.Contains(navStore(t, s).Picked["ㄕˋ"], "試") {
		t.Fatal("single pick not learned")
	}
}

// 「選字後游標移到下一個字」（#133）：選單字時移到那個字後面；前方模式往後移一個字，句尾不動。
func TestMixedListAdvanceAfterSingle(t *testing.T) {
	for _, tc := range []struct {
		name       string
		before     bool
		at, cursor int
	}{
		{"後方模式", false, 2, 3},
		{"前方模式", true, 3, 4},
		{"前方模式句尾", true, 4, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := navBox(t, shiwuWords, tc.before, true)
			typeRuguoShiwu(t, s)
			s.send(proto.Request{Type: proto.Cursor, To: tc.at})
			s.key(proto.KeyDown)
			// 第二個單字
			for range navSplit(s.last) + 1 {
				s.key(proto.KeyDown)
			}
			snap := s.key(proto.KeyEnter)
			if snap.Candidates != nil || snap.Cursor.Rune != tc.cursor {
				t.Fatalf("cursor %d, want %d: %+v", snap.Cursor.Rune, tc.cursor, snap)
			}
		})
	}
}

// Home／End（#106）：End 到整張清單最後一項（單字的原樣注音），選它只把游標那個字換成注音。
func TestMixedListEndAndRawZhuyin(t *testing.T) {
	s := openBox(t, shiwuWords, 0)
	typeRuguoShiwu(t, s)
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	s.key(proto.KeyDown)
	snap := s.key(proto.KeyEnd)
	cursorRange(t, snap, 2, 1)
	if c := snap.Candidates; c.Page != c.Pages-1 || c.Items[c.Highlight].Text != "ㄕˋ" {
		t.Fatalf("end: %+v", c)
	}
	if snap = s.key(proto.KeyHome); snap.Candidates.Page != 0 || snap.Candidates.Highlight != 0 {
		t.Fatalf("home: %+v", snap.Candidates)
	}
	s.key(proto.KeyEnd)
	snap = s.key(proto.KeyEnter)
	if got := snap.Text(); !strings.HasPrefix(got, "如果ㄕˋ") || len([]rune(got)) != 5 {
		t.Fatalf("raw zhuyin must replace only the caret character: %q", got)
	}
}

// 反悔鍵（#123）作用在反白的那一項：反白單字時說的是那個字。
func TestMixedListUndoKeyActsOnHighlightedSingle(t *testing.T) {
	s := openBox(t, shiwuWords, 0)
	typeRuguoShiwu(t, s)
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	s.key(proto.KeyDown)
	// 第一個單字
	for range navSplit(s.last) {
		s.key(proto.KeyDown)
	}
	word := s.last.Candidates.Items[s.last.Candidates.Highlight].Text
	snap := s.key(proto.KeyShiftDelete)
	if len(snap.Notices) == 0 || !strings.Contains(snap.Notices[0], "「"+word+"」") {
		t.Fatalf("notice %v", snap.Notices)
	}
	if snap.Candidates == nil || navSplit(s.last) == 0 {
		t.Fatal("the mixed list stays open")
	}
}

// 已經是單字詞長時維持原樣：游標在單字分詞上開窗，清單只有單字。
func TestMixedListSingleLengthUnchanged(t *testing.T) {
	s := openBox(t, cursorWords, 0)
	s.reading("ㄊㄚ")
	s.reading("ㄏㄠˇ")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.key(proto.KeyDown)
	cursorRange(t, snap, 0, 1)
	if navSplit(s.last) != 0 || !slices.Equal(navTexts(snap.Candidates.Items), []string{"他", "她", "它", "ㄊㄚ"}) {
		t.Fatalf("%v", navTexts(snap.Candidates.Items))
	}
}

// 模糊音（#48）：兩段的近音附註各自對齊；目前詞長只有近音時，原音的單字接在後面。
func TestMixedListKeepsNearNotesInBothParts(t *testing.T) {
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			word, reading string
			p             float64
		}{
			{"吃飯", "ㄔ ㄈㄢˋ", 1e-3}, {"吃", "ㄔ", 2e-3}, {"飯", "ㄈㄢˋ", 2e-3},
			{"疵", "ㄘ", 1e-6}, {"範", "ㄈㄢˋ", 1e-6},
		} {
			lex.Add(lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
			sys.SetUni(e.word, e.p)
		}
		return lex, sys
	}, ipcFuzzyCCh)
	s.reading("ㄘ")
	s.reading("ㄈㄢˋ")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.send(proto.Request{Type: proto.Candidates, Length: 2})
	cursorRange(t, snap, 0, 2)
	split := navSplit(s.last)
	mixed := allItems(s)
	if split != 1 || mixed[0].Text != "吃飯" || mixed[0].Note != "近音 ㄔ ㄈㄢˋ" {
		t.Fatalf("word note: %+v", mixed[:split])
	}
	s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if alone := allItems(s); !slices.Equal(mixed[split:], alone) {
		t.Fatalf("singles differ\nmixed %+v\nalone %+v", mixed[split:], alone)
	}
	near := false
	for _, it := range mixed[split:] {
		near = near || strings.HasPrefix(it.Note, "近音")
	}
	if !near {
		t.Fatalf("near singles keep their notes: %+v", mixed[split:])
	}
}

// 測試字典的詞候選都在第一頁，第一個單字的位置就是混合清單的分界。
func navSplit(snap proto.Snapshot) int {
	for i, it := range snap.Candidates.Items {
		if utf8.RuneCountInString(it.Text) == 1 {
			return i
		}
	}
	return 0
}

func navTexts(items []proto.CandidateItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Text
	}
	return out
}
