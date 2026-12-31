//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

// 45 個同音字，加上最後原樣的「ㄕˋ」是 46 項：六排五個是 30＋16，四排四個是 16＋16＋14。
const rowChars = "是市事式試視室世士示勢適釋飾誓逝氏侍恃嗜噬拭弒仕柿螫豉諡舐筮澨奭襫睗簭戺眎耆鈰鰘媞跩貰崼忕"

func rowWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for i, w := range []rune(rowChars) {
		lex.Add(lexicon.Entry{Surface: string(w), Reading: zhuyin.ParseReading("ㄕˋ"), PRW: 1})
		sys.SetUni(string(w), 1e-2/float64(i+1))
	}
	return lex, sys
}

func rowBox(t *testing.T, opts nativeinput.Options) changeSession {
	t.Helper()
	lex, sys := rowWords()
	opts.Replay, opts.Layout = true, "standard"
	in, err := nativeinput.Open("", mixedData(t, lex, sys, nil), "", opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	return changeSession{t, in}
}

func (s changeSession) key(k string) proto.Snapshot {
	s.t.Helper()
	return s.send(proto.Request{Type: proto.Key, Key: k})
}

func (s changeSession) typed() (snap proto.Snapshot) {
	s.t.Helper()
	for _, y := range zhuyin.ParseReading("ㄕˋ") {
		for _, k := range layout.Standard.Keys(y) {
			snap = s.key(string(k))
		}
	}
	return snap
}

func (s changeSession) open() proto.Snapshot {
	s.t.Helper()
	s.typed()
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil {
		s.t.Fatalf("候選沒開：%+v", snap)
	}
	return snap
}

// 每項一個字元：選字鍵，沒標的是「.」。
func rowKeys(snap proto.Snapshot) string {
	var b strings.Builder
	for _, item := range snap.Candidates.Items {
		if item.Key == "" {
			b.WriteByte('.')
		}
		b.WriteString(item.Key)
	}
	return b.String()
}

func rowDots(before int, keys string, total int) string {
	return strings.Repeat(".", before) + keys + strings.Repeat(".", total-before-len(keys))
}

// #474：多排可選四排、六排；選字鍵標在反白所在的兩排，跟著 ↑ ↓ 走。
func TestCandidateRowsKeysFollowHighlight(t *testing.T) {
	for _, tc := range []struct {
		keys                string
		rows, cols, size, n int
	}{
		{"1234567890", 4, 5, 20, 10}, {"1234567890", 6, 5, 30, 10},
		{"asdfghjkl;", 6, 5, 30, 10},
		{"1234qweras", 4, 4, 16, 8}, {"qwerasdfzx", 6, 4, 24, 8}, {"asdfzxcvbn", 6, 4, 24, 8},
	} {
		s := rowBox(t, nativeinput.Options{SelectionKeys: tc.keys, CandidateColumns: 5, CandidateRows: tc.rows})
		snap := s.open()
		c := snap.Candidates
		if len(c.Items) != tc.size || c.Columns != tc.cols || c.Pages != (46+tc.size-1)/tc.size {
			t.Fatalf("%+v：%d 個、每排 %d、%d 頁", tc, len(c.Items), c.Columns, c.Pages)
		}
		for row := 0; row < tc.rows; row++ {
			c = snap.Candidates
			if want := rowDots(row/2*tc.n, tc.keys[:tc.n], tc.size); c.Highlight != row*tc.cols || rowKeys(snap) != want {
				t.Fatalf("%+v 第 %d 排：反白 %d、鍵標 %q，要 %q", tc, row, c.Highlight, rowKeys(snap), want)
			}
			snap = s.key(proto.KeyDown)
		}
		if snap.Candidates.Page != 1 || snap.Candidates.Highlight != 0 || !strings.HasPrefix(rowKeys(snap), tc.keys[:tc.n]) {
			t.Fatalf("%+v：最後一排再往下要到第二頁第一排：%+v", tc, snap.Candidates)
		}
		if snap = s.key(proto.KeyUp); snap.Candidates.Page != 0 || snap.Candidates.Highlight != (tc.rows-1)*tc.cols {
			t.Fatalf("%+v：往上回第一頁最後一排：%+v", tc, snap.Candidates)
		}
	}
}

// 選字鍵、數字鍵選到的就是畫面上標那個鍵的字；沒標鍵的用方向鍵加 Enter，或照固定 ID（滑鼠）選。
func TestCandidateRowsSelectWhatIsLabelled(t *testing.T) {
	for _, keys := range []string{"1234567890", "1234qweras", "asdfghjkl;"} {
		for _, downs := range []int{0, 2, 5} {
			for _, at := range []int{0, 4, 7} {
				for _, digit := range []bool{false, true} {
					s := rowBox(t, nativeinput.Options{SelectionKeys: keys, CandidateColumns: 5, CandidateRows: 6})
					snap := s.open()
					for i := 0; i < downs; i++ {
						snap = s.key(proto.KeyDown)
					}
					first := strings.IndexFunc(rowKeys(snap), func(r rune) bool { return r != '.' })
					want := snap.Candidates.Items[first+at].Text
					key := keys[at : at+1]
					if digit {
						key = string(rune('1' + at))
					}
					if snap = s.key(key); snap.Candidates != nil || snap.Text() != want {
						t.Errorf("%s 往下 %d 按 %q：%q，要 %q", keys, downs, key, snap.Text(), want)
					}
				}
			}
		}
	}
	s := rowBox(t, nativeinput.Options{CandidateColumns: 5, CandidateRows: 4})
	c := s.open().Candidates
	if snap := s.send(proto.Request{Type: proto.Select, Index: int(c.Items[17].ID)}); snap.Text() != c.Items[17].Text {
		t.Errorf("滑鼠點沒標鍵的字：%q，要 %q", snap.Text(), c.Items[17].Text)
	}
}

// 每排四個時兩排只有 8 個字，剩下兩個選字鍵與 9、0 吃掉、不選字；最後一頁不滿時也一樣。
func TestCandidateRowsKeysWithoutItemDoNothing(t *testing.T) {
	s := rowBox(t, nativeinput.Options{SelectionKeys: "1234qweras", CandidateColumns: 5, CandidateRows: 4})
	open := s.open()
	for _, key := range []string{"a", "s", "9", "0"} {
		if snap := s.key(key); snap.Candidates == nil || snap.Text() != open.Text() || snap.Candidates.Highlight != 0 {
			t.Fatalf("按 %q 應該沒有作用：%q %+v", key, snap.Text(), snap.Candidates)
		}
	}
	s.key(proto.KeyPageDown)
	snap := s.key(proto.KeyPageDown)
	if len(snap.Candidates.Items) != 14 || snap.Candidates.Page != 2 {
		t.Fatalf("第三頁：%+v", snap.Candidates)
	}
	s.key(proto.KeyDown)
	snap = s.key(proto.KeyDown)
	if got := rowKeys(snap); got != "........1234qw" {
		t.Fatalf("最後六個（含原樣的注音）：%q", got)
	}
	if snap = s.key("r"); snap.Candidates == nil {
		t.Fatalf("沒有對應的字：%q", snap.Text())
	}
}

// 四排的風格，layout 是選字排列。
func rowStyle(t *testing.T, layout string, size int, tab string) *sessionBox {
	t.Helper()
	return rowRules(t, layout, size, tab, "0c")
}

func rowRules(t *testing.T, layout string, size int, tab, navigation string) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Rules.CandidateNavigation = navigation
	p.Behavior.CandidateLayout = layout
	p.Rules.CandidatePageSize, p.Rules.CandidateTab = size, tab
	user := filepath.Join(t.TempDir(), "user.json")
	bits := styleBits(p.Behavior, ipcNoErrorHint) | 1<<20
	e := connectEngine(t, startStyledIPC(t, sessionData(t, rowWords), ipcNoErrorHint, user, p, bits))
	s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
	s.reading("ㄕˋ")
	return s
}

// 每頁 8、9 個的選字鍵只有 8、9 個：8 個排成 4＋4，9 個時第二排最後一個不標鍵。
func TestCandidateRowsWithFewerSelectionKeys(t *testing.T) {
	for _, tc := range []struct {
		size, cols int
		want       string
	}{{8, 4, "12345678........"}, {9, 5, "123456789..........."}} {
		snap := rowStyle(t, "grid", tc.size, "length").key(proto.KeyDown)
		if snap.Candidates.Columns != tc.cols || rowKeys(snap) != tc.want {
			t.Errorf("每頁 %d 個：每排 %d、鍵標 %q，要 %q", tc.size, snap.Candidates.Columns, rowKeys(snap), tc.want)
		}
	}
}

// 候選窗的 Tab 設成展開多排時，直排展開後也照排數；展開前是一般的一頁。
func TestCandidateRowsAfterTabExpandsGrid(t *testing.T) {
	s := rowStyle(t, "vertical", 9, "grid")
	if snap := s.key(proto.KeyDown); rowKeys(snap) != "123456789" || snap.Candidates.Columns > 1 {
		t.Fatalf("展開前：%+v", snap.Candidates)
	}
	if snap := s.key("Tab"); snap.Candidates.Columns != 5 || rowKeys(snap) != "123456789..........." {
		t.Fatalf("展開後：每排 %d、鍵標 %q", snap.Candidates.Columns, rowKeys(snap))
	}
}

// 「候選方向鍵」是水平操作時 ↑ ↓ 原本翻頁；四排以上改成換排，不然第三排以後沒有選字鍵可以標。
func TestCandidateRowsHorizontalNavigationStillChangesRows(t *testing.T) {
	for _, tc := range []struct{ layout, tab string }{{"grid", "length"}, {"vertical", "grid"}} {
		s := rowRules(t, tc.layout, 10, tc.tab, "horizontal")
		snap := s.key(proto.KeyDown)
		if tc.tab == "grid" {
			snap = s.key("Tab")
		}
		if len(snap.Candidates.Items) != 20 {
			t.Fatalf("%+v：%d 個", tc, len(snap.Candidates.Items))
		}
		for i, step := range []struct {
			key             string
			page, highlight int
		}{
			{proto.KeyDown, 0, 5}, {proto.KeyDown, 0, 10}, {proto.KeyRight, 0, 11}, {proto.KeyLeft, 0, 10}, {proto.KeyLeft, 0, 9},
			{proto.KeyDown, 0, 14}, {proto.KeyDown, 0, 19}, {proto.KeyDown, 1, 4}, {proto.KeyUp, 0, 19}, {proto.KeyPageDown, 1, 0},
		} {
			c := s.key(step.key).Candidates
			if c == nil || c.Page != step.page || c.Highlight != step.highlight {
				t.Fatalf("%+v 第 %d 步 %s：%+v，要第 %d 頁第 %d 項", tc, i+1, step.key, c, step.page, step.highlight)
			}
		}
	}
	// 兩排時整頁都有選字鍵，↑ ↓ 照舊翻頁。
	p := basicStyle()
	p.Behavior.CandidateLayout, p.Rules.CandidateNavigation = "grid", "horizontal"
	s := openStyledBox(t, rowWords, 0, p)
	s.reading("ㄕˋ")
	s.key(proto.KeyDown)
	if c := s.key(proto.KeyDown).Candidates; c.Page != 1 || c.Highlight != 0 {
		t.Fatalf("兩排：%+v", c)
	}
}

// 直排、橫排、Linux（一次只排一欄）、組字預覽與 Emoji 都不受排數影響。
func TestCandidateRowsOnlyInGridCandidates(t *testing.T) {
	for _, columns := range []int{0, 10} {
		s := rowBox(t, nativeinput.Options{CandidateColumns: columns, CandidateRows: 6})
		if c := s.open().Candidates; len(c.Items) != 10 {
			t.Errorf("CandidateColumns=%d：%d 個", columns, len(c.Items))
		}
	}
	s := rowBox(t, nativeinput.Options{CandidateColumns: 5, CandidateRows: 6})
	s.send(proto.Request{Type: proto.Display, Columns: 1})
	if snap := s.open(); len(snap.Candidates.Items) != 10 || rowKeys(snap) != "1234567890" {
		t.Errorf("一欄：%+v", snap.Candidates)
	}
	s = rowBox(t, nativeinput.Options{CandidateColumns: 5, CandidateRows: 6, AutoCandidates: true})
	if c := s.typed().Candidates; c == nil || !c.Preview || len(c.Items) != 10 {
		t.Errorf("組字預覽：%+v", c)
	}
	s = rowBox(t, nativeinput.Options{CandidateColumns: 5, CandidateRows: 6})
	if c := s.key("=").Candidates; c == nil || len(c.Items) != 10 {
		t.Errorf("Emoji：%+v", c)
	}
}

// 原生介面只接受 4、6 排；非標準值應與兩排一樣按每頁個數翻頁與選字。
func TestCandidateRowsInvalidCount(t *testing.T) {
	s := rowBox(t, nativeinput.Options{CandidateColumns: 5, CandidateRows: 3})
	s.open()
	page := s.key(proto.KeyPageDown)
	c := page.Candidates
	if c == nil || len(c.Items) == 0 {
		t.Fatal("翻頁後沒有候選")
	}
	got := s.key("1").Text()
	if c.Page != 1 || rowKeys(page) != "1234567890" || c.Items[0].Text != "勢" || got != c.Items[0].Text {
		t.Errorf("第二頁鍵標 %q、第一項 %q，按 1 選到 %q", rowKeys(page), c.Items[0].Text, got)
	}
}

// 已輸入的標點按 ↓ 改選，同組符號與反引號符號表都照原本的每頁候選數。
func TestCandidateRowsSymbolAlternatives(t *testing.T) {
	for _, rows := range []int{2, 4, 6} {
		s := rowBox(t, nativeinput.Options{CandidateColumns: 5, CandidateRows: rows})
		if c := s.key("`").Candidates; c == nil || len(c.Items) != 10 {
			t.Fatalf("%d 排符號表：%+v", rows, c)
		}
		s.key(proto.KeyEscape)
		s.key("(")
		if c := s.key(proto.KeyDown).Candidates; c == nil || len(c.Items) != 10 || c.Pages != 2 {
			t.Errorf("%d 排「（」改選應分兩頁：%+v", rows, c)
		}
		s.key(proto.KeyPageDown)
		s.key("1")
		if got := s.key(proto.KeyEnter).Commit; got != "︻" {
			t.Errorf("%d 排第二頁首項選到 %q", rows, got)
		}
	}
}

// 外殼僅能顯示一欄時不換排，水平操作的 ↑ ↓ 應維持翻頁。
func TestCandidateRowsHorizontalSingleColumn(t *testing.T) {
	s := rowRules(t, "grid", 10, "length", "horizontal")
	s.send(proto.Request{Type: proto.Display, Columns: 1})
	s.key(proto.KeyDown)
	if c := s.key(proto.KeyDown).Candidates; c == nil || c.Page != 1 || c.Highlight != 0 {
		t.Fatalf("↓ 應翻到第二頁首項：%+v", c)
	}
}
