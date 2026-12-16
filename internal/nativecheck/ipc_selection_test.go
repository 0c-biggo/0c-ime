//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func gridSession(t *testing.T, words sessionWords, keys string, columns int) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.SelectionKeys = keys
	if columns == 5 {
		p.Behavior.CandidateLayout = "grid"
	}
	return openStyledBox(t, words, 0, p)
}

func manySession(t *testing.T, keys string) *sessionBox {
	t.Helper()
	return gridSession(t, sessiontest.Many, keys, 1)
}

func openMany(t *testing.T, s *sessionBox) proto.Snapshot {
	t.Helper()
	s.reading("ㄕˋ")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) != 10 || snap.Candidates.Pages < 2 {
		t.Fatalf("要有兩頁候選：%+v", snap.Candidates)
	}
	return snap
}

func itemKeys(snap proto.Snapshot) string {
	var b strings.Builder
	for _, item := range snap.Candidates.Items {
		b.WriteString(item.Key)
	}
	return b.String()
}

// #112：候選的鍵標由核心給，外殼照著畫；預設是 1–0，每一頁都從頭標。
func TestSelectionKeysDefaultLabelsDigits(t *testing.T) {
	for _, keys := range []string{"", "1234567890", "abc", "1234qwera", "1123qweras", "1234QWERAS", "ㄅ234qweras"} {
		s := manySession(t, keys)
		snap := openMany(t, s)
		if got := itemKeys(snap); got != "1234567890" {
			t.Fatalf("SelectionKeys=%q 的鍵標：%q", keys, got)
		}
		if snap := s.key(proto.KeyPageDown); itemKeys(snap) != "1234567890"[:len(snap.Candidates.Items)] {
			t.Fatalf("第二頁也從 1 開始：%q", itemKeys(snap))
		}
		// 預設時 q 跟以前一樣沒有作用（候選開著時吃掉）。
		s.key(proto.KeyPageUp)
		before := s.last.Text()
		if snap := s.key("q"); !snap.Handled || snap.Candidates == nil || snap.Text() != before {
			t.Fatalf("SelectionKeys=%q 時 q 不選字：%+v", keys, snap)
		}
	}
}

func TestSelectionKeysLettersSelectByPosition(t *testing.T) {
	for _, tc := range []struct {
		keys, press string
		index       int
	}{
		{"1234qweras", "q", 4}, {"1234qweras", "w", 5}, {"1234qweras", "s", 9}, {"1234qweras", "1", 0},
		{"asdfghjkl;", "a", 0}, {"asdfghjkl;", "l", 8}, {"asdfghjkl;", ";", 9},
		// 數字照舊依位置選字（舊外殼、自己畫候選窗的程式只顯示數字），數字鍵盤也是。
		{"1234qweras", "5", 4}, {"1234qweras", "0", 9}, {"asdfghjkl;", "1", 0}, {"asdfghjkl;", "KP3", 2},
	} {
		s := manySession(t, tc.keys)
		snap := openMany(t, s)
		if got := itemKeys(snap); got != tc.keys {
			t.Fatalf("鍵標 %q，要 %q", got, tc.keys)
		}
		want := snap.Candidates.Items[tc.index].Text
		if snap := s.key(tc.press); !snap.Handled || snap.Candidates != nil || snap.Text() != want {
			t.Fatalf("%s 按 %s 選第 %d 項 %q：%+v", tc.keys, tc.press, tc.index+1, want, snap)
		}
	}
}

func TestSelectionKeysOnSecondPage(t *testing.T) {
	s := manySession(t, "1234qweras")
	openMany(t, s)
	snap := s.key(proto.KeyPageDown)
	if got := itemKeys(snap); got != "1234qweras"[:len(snap.Candidates.Items)] {
		t.Fatalf("第二頁鍵標：%q", got)
	}
	want := snap.Candidates.Items[1].Text
	if snap := s.key("2"); snap.Text() != want {
		t.Fatalf("第二頁按 2：%q，要 %q", snap.Text(), want)
	}
	// 第二頁沒有第 6 項：w 吃掉、不選字。
	s = manySession(t, "1234qweras")
	openMany(t, s)
	snap = s.key(proto.KeyPageDown)
	if len(snap.Candidates.Items) >= 6 {
		t.Fatal("第二頁項目多於預期")
	}
	if snap := s.key("w"); !snap.Handled || snap.Candidates == nil {
		t.Fatalf("沒有那一項時不選字：%+v", snap)
	}
}

// 沒有候選窗時，選字鍵就是注音鍵：q 是 ㄆ、a 是 ㄇ、; 是 ㄤ。
func TestSelectionKeysOnlyApplyWhileCandidatesOpen(t *testing.T) {
	s := manySession(t, "asdfghjkl;")
	if snap := s.key("a"); !snap.Handled || snap.Text() != "ㄇ" {
		t.Fatalf("a 是 ㄇ：%+v", snap)
	}
	if snap := s.key(";"); snap.Text() != "ㄇㄤ" {
		t.Fatalf("; 是 ㄤ：%q", snap.Text())
	}
}

// 符號選單與 Emoji 選單也用同一組選字鍵。
func TestSelectionKeysInEmojiPalette(t *testing.T) {
	p := basicStyle()
	p.Behavior.SelectionKeys = "1234qweras"
	s := openStyledBox(t, sessiontest.Basic, 0, p)
	snap := s.key("=")
	if snap.Candidates == nil || snap.Candidates.Kind == "" {
		t.Fatalf("= 開 Emoji 選單：%+v", snap)
	}
	if got := itemKeys(snap); got != "1234qweras"[:len(snap.Candidates.Items)] {
		t.Fatalf("Emoji 鍵標：%q", got)
	}
	want := snap.Candidates.Items[4].Text
	if snap := s.key("q"); snap.Commit != want && snap.Text() != want {
		t.Fatalf("q 選第 5 個 Emoji %q：%+v", want, snap)
	}
}

// #112：多排時每排的個數跟著選字鍵走。1234qweras 每排 4 個，1234／qwer／as 對上鍵盤三排；
// 1234567890、asdfghjkl; 在鍵盤同一排，維持 5 個。直排與只有原生直排的外殼（Display 1）不受影響。
func TestSelectionKeysGridColumnsFollowKeyboardRows(t *testing.T) {
	for _, tc := range []struct {
		keys          string
		layout, want  int
		nativeDisplay bool
	}{
		{"", 5, 5, false}, {"1234567890", 5, 5, false}, {"asdfghjkl;", 5, 5, false}, {"1234qweras", 5, 4, false},
		{"1234qweras", 1, 0, false}, {"1234qweras", 5, 0, true},
	} {
		s := gridSession(t, sessiontest.Many, tc.keys, tc.layout)
		if tc.nativeDisplay {
			s.send(proto.Request{Type: proto.Display, Columns: 1})
		}
		snap := openMany(t, s)
		if snap.Candidates.Columns != tc.want {
			t.Fatalf("SelectionKeys=%q layout=%d native=%v：每排 %d 個，要 %d", tc.keys, tc.layout, tc.nativeDisplay, snap.Candidates.Columns, tc.want)
		}
	}
}

// 一頁照舊 10 個，排成 4／4／2；方向鍵照格子位置移動，最後一排只有 a、s。
func TestSelectionKeysGridFourColumnsNavigation(t *testing.T) {
	openManyBox := func(t *testing.T) *sessionBox { return gridSession(t, sessiontest.Many, "1234qweras", 5) }
	s := openManyBox(t)
	cursor := func() int {
		t.Helper()
		c := s.last.Candidates
		if c == nil || c.Highlight < 0 || c.Highlight >= len(c.Items) {
			t.Fatalf("候選反白 %+v", c)
		}
		return c.Page*10 + c.Highlight
	}
	snap := openMany(t, s)
	if len(snap.Candidates.Items) != 10 || itemKeys(snap) != "1234qweras" || snap.Candidates.Columns != 4 {
		t.Fatalf("一頁 10 個、每排 4 個、鍵標 1234qweras：%q %+v", itemKeys(snap), snap.Candidates)
	}
	for i, step := range []struct {
		key, label string
		want       int
	}{
		{proto.KeyRight, "2", 1}, {proto.KeyRight, "3", 2}, {proto.KeyRight, "4", 3},
		{proto.KeyRight, "4", 3}, // 第一排到底
		{proto.KeyDown, "r", 7},
		{proto.KeyDown, "s", 9}, // 最後一排沒有第 4 欄：停在最後一個
		{proto.KeyRight, "s", 9},
		{proto.KeyLeft, "a", 8}, {proto.KeyLeft, "a", 8},
		{proto.KeyUp, "q", 4}, {proto.KeyUp, "1", 0},
		{proto.KeyDown, "q", 4}, {proto.KeyDown, "a", 8},
		{proto.KeyDown, "1", 10}, // 下一頁同一欄
		{proto.KeyUp, "a", 8},    // 回上一頁最後一排同一欄
		{proto.KeyRight, "s", 9},
		{proto.KeyDown, "2", 11},
		{proto.KeyUp, "s", 9},
	} {
		snap = s.key(step.key)
		if cursor() != step.want {
			t.Fatalf("第 %d 步 %s：cursor=%d，要 %d", i+1, step.key, cursor(), step.want)
		}
		if got := snap.Candidates.Items[snap.Candidates.Highlight].Key; got != step.label {
			t.Fatalf("第 %d 步 %s：反白鍵標 %q，要 %q", i+1, step.key, got, step.label)
		}
	}
	// 第二頁第 4 欄往上：上一頁最後一排只有兩個，停在 s。
	s.press(proto.KeyDown, proto.KeyRight, proto.KeyRight)
	if at := cursor(); at != 13 {
		t.Fatalf("應停在第二頁第 4 欄，實際 %d", at)
	}
	s.key(proto.KeyUp)
	if cursor() != 9 {
		t.Fatalf("第二頁第 4 欄往上：cursor=%d，要 9", cursor())
	}
	// 翻頁照舊一頁 10 個。
	s = openManyBox(t)
	openMany(t, s)
	if snap = s.key(proto.KeyPageDown); cursor() != 10 || snap.Candidates.Page != 1 || snap.Candidates.Columns != 4 {
		t.Fatalf("PgDn：cursor=%d %+v", cursor(), snap.Candidates)
	}
}

// Emoji 也跟著每排 4 個，鍵標同樣對上鍵盤三排；顏文字太寬，維持每排 2 個。
func TestSelectionKeysGridPaletteColumns(t *testing.T) {
	for _, tc := range []struct {
		keys           string
		emoji, kaomoji int
	}{{"1234567890", 5, 2}, {"asdfghjkl;", 5, 2}, {"1234qweras", 4, 2}} {
		for _, layout := range []int{1, 5} {
			s := gridSession(t, sessiontest.Basic, tc.keys, layout)
			snap := s.key("=")
			if snap.Candidates == nil || snap.Candidates.Kind != "emoji" || snap.Candidates.Columns != tc.emoji {
				t.Fatalf("%s layout=%d Emoji：%+v", tc.keys, layout, snap.Candidates)
			}
			snap = s.key(proto.KeyTab)
			if snap.Candidates == nil || snap.Candidates.Kind != "kaomoji" || snap.Candidates.Columns != tc.kaomoji {
				t.Fatalf("%s layout=%d 顏文字：%+v", tc.keys, layout, snap.Candidates)
			}
		}
	}
}
