//go:build nativecheck || nativegolden

package nativecheck

import (
	"maps"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func spatialWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"哈", "ㄏㄚ", 2e-3}, {"哈哈", "ㄏㄚ ㄏㄚ", 1e-3}, {"蝦", "ㄒㄧㄚ", 5e-4},
		{"好", "ㄏㄠˇ", 5e-3}, {"小", "ㄒㄧㄠˇ", 4e-3}, {"你", "ㄋㄧˇ", 1e-2}, {"你好", "ㄋㄧˇ ㄏㄠˇ", 2e-3},
		{"漢", "ㄏㄢˋ", 1e-3}, {"兒", "ㄦˊ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func touchFlags(toneless bool) int {
	if toneless {
		return 4 | 1<<27 // 聲調選填與簡拼
	}
	return 0
}

func probeSpatial(t *testing.T, toneless bool, weight float64) *touchProbe {
	t.Helper()
	return openTouchProbe(t, spatialWords, touchFlags(toneless), false, touchOptions{Weight: weight})
}

func editSession(t *testing.T, toneless bool, missed float64) *touchProbe {
	t.Helper()
	return openTouchProbe(t, spatialWords, touchFlags(toneless), false, touchOptions{Weight: 1, Penalty: 2, Missed: missed})
}

// touch types one key; near lists the neighbours the touch model gave it.
func probeTouch(s *touchProbe, sym string, near ...proto.NearKey) proto.Snapshot {
	return s.send(proto.Request{Type: proto.Symbol, Symbol: sym, Near: near})
}

func spatialCommit(s *touchProbe) string { return s.send(proto.Request{Type: proto.Commit}).Commit }

// 使用者回報：哈哈 打成 ㄏㄚㄒㄚ（ㄒ 在 ㄏ 旁邊）。
func TestSpatialFixesAnEarlierKeyOfTheSyllable(t *testing.T) {
	s := probeSpatial(t, true, 1)
	probeTouch(s, "ㄏ")
	probeTouch(s, "ㄚ")
	probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: 1.2}, proto.NearKey{Symbol: "ㄖ", Cost: 3})
	probeTouch(s, "ㄚ")
	if got := spatialCommit(s); got != "哈哈" {
		t.Fatalf("toneless: %q", got)
	}
	s = probeSpatial(t, false, 1)
	for _, k := range []string{"ㄏ", "ㄚ", "ˉ"} {
		probeTouch(s, k)
	}
	probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: 1.2})
	probeTouch(s, "ㄚ")
	probeTouch(s, "ˉ")
	if got := spatialCommit(s); got != "哈哈" {
		t.Fatalf("toned: %q", got)
	}
}

func TestSpatialFixesTheKeyJustTyped(t *testing.T) {
	// 漢 ㄏㄢˋ：ㄢ 按成旁邊的 ㄦ，ㄏㄦ 不成音節；不改的話會拆成 ㄏ（簡拼）＋ㄦ。
	s := probeSpatial(t, true, 1)
	probeTouch(s, "ㄏ")
	probeTouch(s, "ㄦ", proto.NearKey{Symbol: "ㄢ", Cost: 0.8})
	if got := spatialCommit(s); got != "漢" {
		t.Fatalf("got %q", got)
	}
}

func TestSpatialLegalWrongSyllableWinsOnContext(t *testing.T) {
	// 你好 打成 ㄋㄧˇㄒㄠˇ：ㄒㄠ 合法但沒有字；鄰鍵 ㄏ 讓整句成詞。
	s := probeSpatial(t, false, 1)
	for _, k := range []string{"ㄋ", "ㄧ", "ˇ"} {
		probeTouch(s, k)
	}
	probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: 1})
	probeTouch(s, "ㄠ")
	probeTouch(s, "ˇ")
	if got := spatialCommit(s); got != "你好" {
		t.Fatalf("got %q", got)
	}
}

func TestSpatialOffOrWithoutNearChangesNothing(t *testing.T) {
	for _, weight := range []float64{0, 1} {
		s := probeSpatial(t, true, weight)
		probeTouch(s, "ㄏ")
		probeTouch(s, "ㄚ")
		if weight == 0 {
			probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: 1})
		} else {
			probeTouch(s, "ㄒ")
		}
		probeTouch(s, "ㄚ")
		if got := spatialCommit(s); got == "哈哈" {
			t.Fatalf("weight %v corrected without being asked", weight)
		}
	}
	// A syllable that stands alone is not a typo: 使用 is ㄕ＋ㄩㄥ, even with ㄨ next to ㄩ.
	s0 := probeSpatial(t, true, 1)
	probeTouch(s0, "ㄕ")
	probeTouch(s0, "ㄩ", proto.NearKey{Symbol: "ㄨ", Cost: 0.5})
	probeTouch(s0, "ㄥ")
	if len(s0.Syls) != 1 || s0.Pending != "ㄩㄥ" {
		t.Fatalf("ㄕ＋ㄩㄥ was corrected: %q + %q", s0.Syls, s0.Pending)
	}
	// A new syllable is not a typo: ㄋㄏ stays two abbreviated syllables.
	s := probeSpatial(t, true, 1)
	probeTouch(s, "ㄋ")
	probeTouch(s, "ㄏ", proto.NearKey{Symbol: "ㄒ", Cost: 1})
	if got := spatialCommit(s); got != "你好" {
		t.Fatalf("abbreviation: %q", got)
	}
}

func touchLabels(snap proto.Snapshot) map[string]string {
	labels := map[string]string{}
	if snap.Candidates != nil {
		for _, it := range snap.Candidates.Items {
			labels[it.Text] = it.Label
		}
	}
	return labels
}

func TestSpatialCandidatesAreLabelled(t *testing.T) {
	s := probeSpatial(t, false, 1)
	for _, k := range []string{"ㄋ", "ㄧ", "ˇ"} {
		probeTouch(s, k)
	}
	probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: 1})
	probeTouch(s, "ㄠ")
	probeTouch(s, "ˇ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	labels := touchLabels(s.send(proto.Request{Type: proto.Candidates, Length: 1}))
	if labels["好"] != proto.CandidateCorrected || labels["小"] == proto.CandidateCorrected {
		t.Fatalf("labels %v", labels)
	}
}

// 你好 打成 ㄋㄧˇㄍㄠ（不打聲調，ㄍ 旁邊是 ㄏ；ㄍㄠ 合法但詞庫沒有字）。沒打聲調的音節換掉一鍵的讀音（鄰鍵）同打了聲調時一樣是修正，不是使用者打的音：組字區標 corrected、候選標
// corrected，Fix 也不能只靠鄰鍵對上的讀音把詞固定下來（Fits 只算打的音）。沒打聲調的展開照舊保留。
func TestSpatialUntonedAlternativesAreCorrections(t *testing.T) {
	typed := func() *touchProbe {
		s := probeSpatial(t, true, 1)
		for _, k := range []string{"ㄋ", "ㄧ", "ˇ"} {
			probeTouch(s, k)
		}
		probeTouch(s, "ㄍ", proto.NearKey{Symbol: "ㄏ", Cost: 1})
		probeTouch(s, "ㄠ")
		s.send(proto.Request{Type: proto.Key, Key: "'"}) // 只切音節：ㄍㄠ 不打聲調就完成
		return s
	}
	s := typed()
	snap := s.last
	if snap.Text() != "你好" {
		t.Fatalf("text %q", snap.Text())
	}
	corrected := false
	for _, seg := range snap.Preedit {
		corrected = corrected || seg.Style == proto.StyleCorrected
	}
	if !corrected {
		t.Errorf("a neighbour-key reading is shown as corrected: %+v", snap.Preedit)
	}

	s = typed()
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	labels := touchLabels(s.send(proto.Request{Type: proto.Candidates, Length: 1}))
	if labels["好"] != proto.CandidateCorrected {
		t.Errorf("labels %v", labels)
	}

	s = probeSpatial(t, true, 1) // 只打 ㄍㄠ：好 只能靠鄰鍵對上
	probeTouch(s, "ㄍ", proto.NearKey{Symbol: "ㄏ", Cost: 1})
	probeTouch(s, "ㄠ")
	s.send(proto.Request{Type: proto.Key, Key: "'"})
	if snap := s.send(proto.Request{Type: proto.Fix, To: 0, Length: 1, Word: "好"}); len(snap.Notices) == 0 || len(s.Cells) != 1 || s.Cells[0].Fixed != "" {
		t.Errorf("fix took a word only a neighbour key reaches: %+v locks %v", snap.Preedit, s.Cells)
	}
}

func touchKeys(s *touchProbe, keys string) {
	for _, k := range keys {
		probeTouch(s, string(k))
	}
}

// 你好 打成 ㄋㄧˇㄠˇ（ㄏ 沒按到）：ㄠˇ 沒有字，補上一個注音的讀音 ㄏㄠˇ 讓整句成詞。
func TestSpatialMissedKeyIsAdded(t *testing.T) {
	for _, missed := range []float64{0, 4} {
		s := editSession(t, false, missed)
		touchKeys(s, "ㄋㄧˇㄠˇ")
		got := spatialCommit(s)
		if missed > 0 && got != "你好" || missed == 0 && got == "你好" {
			t.Errorf("missed %v: %q", missed, got)
		}
	}
	// 不打聲調時 ㄋㄧㄏㄠ 漏了 ㄏ 是 ㄋㄧㄠ：組成一個合法音節（鳥），音節數跟想打的不同，不在這裡處理。
	s := editSession(t, true, 4)
	touchKeys(s, "ㄋㄧㄠ")
	if got := spatialCommit(s); got == "你好" {
		t.Errorf("merged syllables were split: %q", got)
	}
}

// 補上一鍵的讀音是修正：候選標 corrected；打的音本身有字時，成本讓它照舊勝出。
func TestSpatialEditsAreCorrectionsAndCostMore(t *testing.T) {
	s := editSession(t, false, 4)
	touchKeys(s, "ㄋㄧˇㄠˇ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	labels := touchLabels(s.send(proto.Request{Type: proto.Candidates, Length: 1}))
	if labels["好"] != proto.CandidateCorrected {
		t.Errorf("labels %v", labels)
	}
	// 小 ㄒㄧㄠˇ 本身有字，補上一鍵的讀音都要多付成本：照打的音。
	s = editSession(t, false, 4)
	touchKeys(s, "ㄒㄧㄠˇ")
	if got := spatialCommit(s); got != "小" {
		t.Errorf("typed reading lost: %q", got)
	}
}

func TestSpatialEditsNeedSpatial(t *testing.T) {
	s := openTouchProbe(t, spatialWords, 0, false, touchOptions{Penalty: 2, Missed: 4}) // 桌面：沒開觸控容錯
	touchKeys(s, "ㄋㄧˇㄠˇ")
	for _, c := range s.Cells {
		if c.Near {
			t.Errorf("unexpected neighbours: %+v", c)
		}
	}
	if got := spatialCommit(s); got == "你好" {
		t.Errorf("edits without spatial: %q", got)
	}
}

// 不打聲調時漏按介音：小 打成 ㄒㄠ。ㄒ＋ㄠ 接不上，不補的話拆成 ㄒ（簡拼）＋ㄠ；補上 ㄧ 就是 ㄒㄧㄠ。
func TestSpatialMissedMedialWhileComposing(t *testing.T) {
	for _, missed := range []float64{0, 4} {
		s := editSession(t, true, missed)
		touchKeys(s, "ㄒㄠ")
		got := spatialCommit(s)
		if missed > 0 && got != "小" || missed == 0 && got == "小" {
			t.Errorf("missed %v: %q", missed, got)
		}
	}
	// 有接得上的鄰鍵時用鄰鍵，成本再高也一樣：ㄠ 的鄰鍵 ㄧ 讓組音成為 ㄒㄧ，不補介音。
	for _, cost := range []float64{0.5, 6} {
		s := editSession(t, true, 4)
		probeTouch(s, "ㄒ")
		probeTouch(s, "ㄠ", proto.NearKey{Symbol: "ㄧ", Cost: cost})
		if got := s.Pending; got != "ㄒㄧ" {
			t.Errorf("near cost %v: composing %q", cost, got)
		}
	}
}

// 候選清單的音節格：清單位置以外只留路徑走的修正讀音，清單位置上的全部留著。
func TestSpatialCandidateContextKeepsOnlyThePathCorrections(t *testing.T) {
	s := editSession(t, false, 4)
	touchKeys(s, "ㄋㄧˇ")
	probeTouch(s, "ㄠ", proto.NearKey{Symbol: "ㄢ", Cost: 1}) // 鄰鍵讀音 ㄢˇ 也是修正
	probeTouch(s, "ˇ")                                      // 路徑是 你好：位置 1 走補上 ㄏ 的 ㄏㄠˇ
	if len(s.Cells) != 2 {
		t.Fatalf("cells: %+v", s.Cells)
	}
	full := s.rows(0, 0)[1]
	if len(full.Corrected) < 2 {
		t.Fatalf("position 1: %+v", full)
	}
	if got := s.rows(0, 1)[1].Corrected; !slices.Equal(got, []string{"ㄏㄠˇ"}) {
		t.Errorf("outside the list: %v", got)
	}
	if got := s.rows(1, 2)[1].Corrected; len(got) != full.Count-1 {
		t.Errorf("inside the list: %v of %d", got, full.Count)
	}
}

// 補上一鍵的讀音只放在最後 missedWindow 個音節：更前面的只留路徑走的，路徑沒走的就不再放。
func TestSpatialMissedReadingsOnlyNearTheEnd(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := spatialWords()
		lex.Add(lexicon.Entry{Surface: "襖", Reading: zhuyin.ParseReading("ㄠˇ"), PRW: 1})
		sys.SetUni("襖", 1e-3)
		return lex, sys
	}
	s := openTouchProbe(t, words, 0, false, touchOptions{Weight: 1, Penalty: 2, Missed: 4})
	const missedWindow = 5
	touchKeys(s, "ㄠˇ")    // 襖：打的音有字，路徑照打的音
	touchKeys(s, "ㄋㄧˇㄠˇ") // 你好：位置 2 走補上 ㄏ 的 ㄏㄠˇ
	for range missedWindow {
		touchKeys(s, "ㄠˇ")
	}
	if got := []rune(s.last.Text()); len(got) < 3 || string(got[:3]) != "襖你好" {
		t.Fatalf("text %q", string(got))
	}
	if len(s.Cells) != 3+missedWindow {
		t.Fatalf("cells: %+v", s.Cells)
	}
	lat := s.rows(0, 0)
	count := func(at int) int { return len(lat[at].Corrected) }
	if n := count(2); n != 1 {
		t.Errorf("the path's correction outside the window: %d corrected readings", n)
	}
	if n := count(0); n != 0 {
		t.Errorf("a syllable the path took as typed keeps %d corrected readings", n)
	}
	if n := count(len(s.Syls) - 1); n == 0 {
		t.Errorf("the last syllable has no missed-key readings")
	}
}

// #361：私密欄位與學習關閉時（手機每個請求都帶 Private，也先送 Pause）候選照樣標 corrected。
// Handle 結尾遇到 Private／Pause／Context／Forget 會重算標示，原本只重算 candidateLabels，鄰鍵修正與合併音節的
// corrected 就不見了，手機把它們排到後面的順序跟學習開著時不同。
func TestPrivateRequestsKeepCorrectedLabels(t *testing.T) {
	neighbour := func(before bool) *touchProbe { // 你好 打成 ㄋㄧˇㄒㄠˇ，ㄒ 旁邊是 ㄏ
		s := openTouchProbe(t, spatialWords, 0, before, touchOptions{Weight: 1})
		touchKeys(s, "ㄋㄧˇ")
		probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: 1})
		touchKeys(s, "ㄠˇ")
		return s
	}
	cases := []struct {
		name string
		open func() *touchProbe
		ask  []proto.Request // 開候選（游標與詞長）；Private 由下面的情境決定
		want string          // 要標 corrected 的候選
	}{
		{"neighbour key", func() *touchProbe { return neighbour(false) }, []proto.Request{{Type: proto.Cursor, To: 1}, {Type: proto.Candidates, Length: 1}}, "好"},
		{"merged syllable", func() *touchProbe { // 好 打成 ㄠㄏˇ（對調），合併成一個音節
			s := probeMerge(t, true, mergeOn)
			touchKeys(s, "ㄋㄧˇㄠㄏˇ")
			return s
		}, []proto.Request{{Type: proto.Cursor, To: 1}, {Type: proto.Candidates, Length: 1}}, "好"},
		// 混合清單（#161）往游標前列：詞從 0 起、接在後面的單字是游標前那個字（位置 1），各自照自己的位置標。
		{"words and singles before the cursor", func() *touchProbe {
			return neighbour(true)
		}, []proto.Request{{Type: proto.Candidates, Length: 2}}, "好"},
	}
	run := func(s *touchProbe, rs []proto.Request, private bool) proto.Snapshot {
		var snap proto.Snapshot
		for _, r := range rs {
			r.Private = r.Private || private
			snap = s.send(r)
		}
		return snap
	}
	for _, c := range cases {
		want := touchLabels(run(c.open(), c.ask, false))
		if want[c.want] != proto.CandidateCorrected {
			t.Fatalf("%s: not labelled without Private: %v", c.name, want)
		}
		situations := map[string]func(*touchProbe) proto.Snapshot{
			"private": func(s *touchProbe) proto.Snapshot { return run(s, c.ask, true) },
			"pause": func(s *touchProbe) proto.Snapshot {
				s.send(proto.Request{Type: proto.Pause, On: true})
				return run(s, c.ask, true)
			},
			"private while open": func(s *touchProbe) proto.Snapshot { // 候選開著時才收到帶 Private 的請求
				run(s, c.ask, false)
				return s.send(proto.Request{Type: proto.Context, Private: true})
			},
		}
		for name, do := range situations {
			if got := touchLabels(do(c.open())); !maps.Equal(got, want) {
				t.Errorf("%s, %s: labels %v, want %v", c.name, name, got, want)
			}
		}
	}
}
