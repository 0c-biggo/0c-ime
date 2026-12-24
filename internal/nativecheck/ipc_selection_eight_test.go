//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func pagedSession(t *testing.T, keys, layout string, size int) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.SelectionKeys = keys
	p.Behavior.CandidateLayout = layout
	p.Rules.CandidatePageSize = size
	return openStyledBox(t, sessiontest.Many, 0, p)
}

func openPaged(t *testing.T, s *sessionBox, size int) proto.Snapshot {
	t.Helper()
	s.reading("ㄕˋ")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) != size || snap.Candidates.Pages < 2 {
		t.Fatalf("要有兩頁、每頁 %d 個：%+v", size, snap.Candidates)
	}
	return snap
}

// #452：每頁 8 個、選字鍵 qwerasdfzx／asdfzxcvbn；鍵標與多排欄數跟著鍵盤的排走。
func TestSelectionKeysEightPerPageLabelsAndColumns(t *testing.T) {
	for _, tc := range []struct {
		keys, layout string
		size         int
		labels       string
		columns      int
	}{
		{"qwerasdfzx", "vertical", 8, "qwerasdf", 0},
		{"asdfzxcvbn", "vertical", 8, "asdfzxcv", 0},
		{"qwerasdfzx", "grid", 8, "qwerasdf", 4},
		{"asdfzxcvbn", "grid", 8, "asdfzxcv", 4},
		{"1234qweras", "grid", 8, "1234qwer", 4},
		{"1234567890", "grid", 8, "12345678", 5},
		{"1234qweras", "grid", 9, "1234qwera", 4},
		{"asdfghjkl;", "grid", 8, "asdfghjk", 5},
		{"qwerasdfzx", "horizontal", 8, "qwerasdf", 8},
		{"1234qweras", "horizontal", 8, "1234qwer", 8},
		{"qwerasdfzx", "grid", 9, "qwerasdfz", 4},
		{"asdfzxcvbn", "grid", 9, "asdfzxcvb", 4},
		{"qwerasdfzx", "grid", 10, "qwerasdfzx", 4},
		{"asdfzxcvbn", "grid", 10, "asdfzxcvbn", 4},
	} {
		s := pagedSession(t, tc.keys, tc.layout, tc.size)
		snap := openPaged(t, s, tc.size)
		if got := itemKeys(snap); got != tc.labels || snap.Candidates.Columns != tc.columns {
			t.Errorf("%+v：鍵標 %q、每排 %d", tc, got, snap.Candidates.Columns)
		}
	}
}

// 外殼照引擎回報的排列畫候選窗：每頁 8 個的橫排不能回報成多排，Fcitx5、IBus 會壓成直排。
func TestSelectionKeysEightPerPageReportsLayout(t *testing.T) {
	for _, size := range []int{8, 9, 10} {
		for _, layout := range []string{"vertical", "grid", "horizontal"} {
			s := pagedSession(t, "qwerasdfzx", layout, size)
			if got := s.engine.info()["candidate_layout"]; got != layout {
				t.Errorf("每頁 %d 個 %s：回報 %q", size, layout, got)
			}
		}
	}
}

// 字母照位置選字，數字照舊也可以；超出每頁個數的鍵在候選窗開著時吃掉，不選字也不當注音。
func TestSelectionKeysEightPerPageSelect(t *testing.T) {
	for _, keys := range []string{"qwerasdfzx", "asdfzxcvbn"} {
		for _, at := range []int{0, 3, 4, 7} {
			for _, key := range []string{keys[at : at+1], string(rune('1' + at))} {
				s := pagedSession(t, keys, "vertical", 8)
				word := openPaged(t, s, 8).Candidates.Items[at].Text
				snap := s.key(key)
				if snap.Candidates != nil || snap.Text() != word {
					t.Errorf("%s 按 %q：%q，要 %q", keys, key, snap.Text(), word)
				}
			}
		}
		s := pagedSession(t, keys, "vertical", 8)
		open := openPaged(t, s, 8)
		for _, key := range []string{keys[8:9], keys[9:10], "9", "0", "m", ","} {
			snap := s.key(key)
			if snap.Candidates == nil || snap.Candidates.Page != 0 || snap.Text() != open.Text() {
				t.Errorf("%s 按 %q 應該沒有作用：%q %+v", keys, key, snap.Text(), snap.Candidates)
			}
		}
		// 第二頁同一組鍵。
		snap := s.key(proto.KeyPageDown)
		if snap.Candidates.Page != 1 || itemKeys(snap) != keys[:len(snap.Candidates.Items)] {
			t.Errorf("%s 第二頁：%q", keys, itemKeys(snap))
		}
		word := snap.Candidates.Items[1].Text
		if snap = s.key(keys[1:2]); snap.Text() != word {
			t.Errorf("%s 第二頁第 2 項：%q，要 %q", keys, snap.Text(), word)
		}
	}
}

// 8 個排成 4／4：方向鍵照格子走，下一頁同一欄。
func TestSelectionKeysEightPerPageGridNavigation(t *testing.T) {
	s := pagedSession(t, "qwerasdfzx", "grid", 8)
	openPaged(t, s, 8)
	for i, step := range []struct {
		key         string
		page, index int
	}{
		{proto.KeyRight, 0, 1}, {proto.KeyDown, 0, 5}, {proto.KeyDown, 1, 1},
		{proto.KeyUp, 0, 5}, {proto.KeyUp, 0, 1}, {proto.KeyPageDown, 1, 0},
	} {
		c := s.key(step.key).Candidates
		if c == nil || c.Page != step.page || c.Highlight != step.index {
			t.Fatalf("第 %d 步 %s：%+v，要第 %d 頁第 %d 項", i+1, step.key, c, step.page, step.index)
		}
	}
}

// 沒開候選窗時這些字母照舊是注音鍵：三種鍵組打出來的字一樣。
func TestSelectionKeysNewSetsDoNotAffectTyping(t *testing.T) {
	typed := func(keys string) string {
		s := pagedSession(t, keys, "vertical", 8)
		for _, k := range "qwerasdfzxcvbn" {
			s.key(string(k))
		}
		return s.reading("ㄕˋ").Text()
	}
	want := typed("1234567890")
	for _, keys := range []string{"qwerasdfzx", "asdfzxcvbn"} {
		if got := typed(keys); got != want {
			t.Errorf("%s：%q，要 %q", keys, got, want)
		}
	}
}
