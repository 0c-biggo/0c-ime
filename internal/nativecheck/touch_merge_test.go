//go:build nativecheck || nativegolden

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func probeMerge(t *testing.T, toneless bool, opt touchOptions) *touchProbe {
	t.Helper()
	return openTouchProbe(t, sessiontest.Merge, touchFlags(toneless), false, opt)
}

var mergeOn = touchOptions{Weight: 1, Penalty: 2, Swap: 3}

// 負責人回報的打錯順序：ㄏㄠ 打成 ㄠㄏ、聲調先打成 ㄏˇㄠ，介音晚打 ㄏㄚㄨ。合併弧把相鄰兩個打出來的音節合成一個。
func TestMergeSwapRecoversOrder(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"ㄠㄏ", "好"},      // 不打聲調：ㄠ（奧）＋ㄏ（簡拼）
		{"ㄋㄧˇㄠㄏˇ", "你好"}, // 打聲調：ㄠ＋ㄏˇ
		{"ㄋㄧˇㄏˇㄠˇ", ""},  // 兩個聲調：合不成一個音節
		{"ㄋㄧˇㄏˇㄠ", "你好"}, // 聲調先打：ㄏˇ（只限三聲的簡拼）＋ㄠ
		{"ㄉㄧㄢㄏㄚㄨ", "電話"}, // 介音晚打：ㄏㄚ＋ㄨ
	} {
		s := probeMerge(t, true, mergeOn)
		touchKeys(s, c.keys)
		got := spatialCommit(s)
		if c.want != "" && got != c.want || c.want == "" && got == "你好" {
			t.Errorf("%s: got %q, want %q", c.keys, got, c.want)
		}
		off := probeMerge(t, true, touchOptions{Weight: 1, Penalty: 2})
		touchKeys(off, c.keys)
		if got := spatialCommit(off); c.want != "" && got == c.want {
			t.Errorf("%s without merging already gave %q: the test shows nothing", c.keys, got)
		}
	}
}

// 沒打錯的不改：愛好 ㄞㄏㄠ、只打首音 ㄋㄏ、桌面（沒有觸控容錯）都跟沒有這個功能時相同。
func TestMergeLeavesTypedAlone(t *testing.T) {
	for _, keys := range []string{"ㄞㄏㄠ", "ㄋㄏ", "ㄋㄧㄏㄠ"} {
		on, off := probeMerge(t, true, mergeOn), probeMerge(t, true, touchOptions{Weight: 1, Penalty: 2})
		touchKeys(on, keys)
		touchKeys(off, keys)
		if a, b := on.last.Text(), off.last.Text(); a != b {
			t.Errorf("%s: %q, without merging %q", keys, a, b)
		}
		if a, b := spatialCommit(on), spatialCommit(off); a != b {
			t.Errorf("%s: committed %q, without merging %q", keys, a, b)
		}
	}
	desk := probeMerge(t, true, touchOptions{Swap: 3}) // Weight 0：桌面
	touchKeys(desk, "ㄠㄏ")
	if got := spatialCommit(desk); got == "好" || desk.merged() != 0 {
		t.Errorf("merged without the touch keyboard: %q", got)
	}
}

// 合成的位置是一個音節：畫面一個字、標成修正，候選標 corrected，TypedAt 回報打的兩個音節；退格拆回去、刪掉後面那個。
func TestMergedSyllableIsOnePosition(t *testing.T) {
	s := probeMerge(t, true, mergeOn)
	touchKeys(s, "ㄋㄧˇㄠㄏˇ")
	snap := s.last
	if snap.Text() != "你好" || len(s.Syls) != 2 || s.Syls[1] != "ㄏㄠˇ" {
		t.Fatalf("text %q syls %q", snap.Text(), s.Syls)
	}
	if got := s.Cells[1].Typed; !slices.Equal(got, []string{"ㄠ", "ㄏˇ"}) {
		t.Errorf("typed %q", got)
	}
	if got := s.Cells[0].Typed; !slices.Equal(got, []string{"ㄋㄧˇ"}) {
		t.Errorf("typed %q", got)
	}
	corrected := false
	for _, seg := range snap.Preedit {
		corrected = corrected || seg.Style == proto.StyleCorrected
	}
	if !corrected {
		t.Errorf("merged reading not shown as a correction: %+v", snap.Preedit)
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	labels := touchLabels(s.send(proto.Request{Type: proto.Candidates, Length: 1}))
	if labels["好"] != proto.CandidateCorrected {
		t.Errorf("labels %v", labels)
	}
	s.send(proto.Request{Type: proto.Close})
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	snap = s.send(proto.Request{Type: proto.Backspace})
	if !slices.Equal(s.Syls, []string{"ㄋㄧˇ", "ㄠ?"}) || s.merged() != 0 {
		t.Errorf("after backspace: syls %q merges %v text %q", s.Syls, s.merged(), snap.Text())
	}
}

// 後面打的字讓合併不划算時拆回去：每次音節改變都在窗內重新決定。
func TestMergeIsRedecided(t *testing.T) {
	s := probeMerge(t, true, mergeOn)
	touchKeys(s, "ㄠㄏ")
	s.send(proto.Request{Type: proto.Key, Key: "'"}) // 只切音節：ㄏ 不打聲調就完成
	if s.merged() != 1 || s.last.Text() != "好" {
		t.Fatalf("ㄠㄏ: syls %q text %q", s.Syls, s.last.Text())
	}
	touchKeys(s, "ㄨㄟ") // ㄏ 跟 ㄨㄟ 是後衛：合了反而只剩 好＋為
	if got := spatialCommit(s); got != "奧後衛" {
		t.Errorf("got %q", got)
	}
}

// 切成三段的也合成一個位置；退格拆回去、刪掉最後一段。
func TestMergeThreeParts(t *testing.T) {
	s := probeMerge(t, true, mergeOn)
	touchKeys(s, "ㄨㄗㄛ")
	s.send(proto.Request{Type: proto.Key, Key: "'"})
	if len(s.Cells) != 1 || !slices.Equal(s.Cells[0].Typed, []string{"ㄨ", "ㄗ", "ㄛ"}) {
		t.Fatalf("cells %+v", s.Cells)
	}
	s.send(proto.Request{Type: proto.Backspace})
	if len(s.Syls) != 2 || s.Syls[1] != "ㄗ*" {
		t.Errorf("after backspace: %q", s.Syls)
	}
}

// 只打首音時，還沒打完的聲母也算旁邊的簡拼（ㄨㄅ 打到 ㄍ，不把 ㄨㄅ 先合成「不」）；打了聲調的簡拼不看它，
// 打下一個字的聲母時合好的字不先拆開。
func TestMergeWaitsForPendingInitial(t *testing.T) {
	s := probeMerge(t, true, mergeOn)
	touchKeys(s, "ㄠㄏˇㄋ")
	if s.last.Text() != "好ㄋ" {
		t.Errorf("toned: %q", s.last.Text())
	}
	s = probeMerge(t, true, mergeOn)
	touchKeys(s, "ㄠㄏㄋ")
	if s.merged() != 0 {
		t.Errorf("merged before the pending initial was known: %q", s.Syls)
	}
}

// 重複按了一鍵：ㄏㄏㄠ 是 ㄏ（簡拼）＋ㄏㄠ，去掉一個 ㄏ 合成 ㄏㄠ。疊字（ㄛ＋ㄛ）不合；Repeat 是 0 時不放。
func TestMergeRepeatDropsTheExtraKey(t *testing.T) {
	opt := mergeOn
	opt.Repeat = 6
	for _, c := range []struct {
		keys, want string
		opt        touchOptions
	}{
		{"ㄋㄧˇㄏㄏㄠˇ", "你好", opt},
		{"ㄋㄧˇㄏㄏㄠˇ", "", mergeOn},
	} {
		s := probeMerge(t, true, c.opt)
		touchKeys(s, c.keys)
		got := spatialCommit(s)
		if c.want != "" && got != c.want || c.want == "" && got == "你好" {
			t.Errorf("%s %+v: got %q", c.keys, c.opt, got)
		}
	}
	s := probeMerge(t, true, opt)
	touchKeys(s, "ㄛㄛ")
	s.send(proto.Request{Type: proto.Key, Key: "'"})
	if len(s.Syls) != 2 || s.merged() != 0 {
		t.Errorf("reduplication merged: %q", s.Syls)
	}
}

// 客服回報（BD-e82c3a）：想打「向」，ㄒ 按到旁邊的 ㄖ。不打聲調時 ㄖ 自己是完整音節（日），ㄧㄤ 切成下一個音節；
// 換鍵的合併弧把 ㄖ 換成鄰鍵 ㄒ、跟 ㄧㄤ 合成 ㄒㄧㄤ。沒有鄰鍵、Rejoin 是 0 時照打的音。
func TestMergeRejoinUsesTheNeighbourKey(t *testing.T) {
	opt := mergeOn
	opt.Rejoin = 3
	for _, c := range []struct {
		opt  touchOptions
		near bool
		want bool
	}{{opt, true, true}, {opt, false, false}, {mergeOn, true, false}} {
		s := probeMerge(t, true, c.opt)
		var near []proto.NearKey
		if c.near {
			near = []proto.NearKey{{Symbol: "ㄒ", Cost: 1}}
		}
		probeTouch(s, "ㄖ", near...)
		touchKeys(s, "ㄧㄤ")
		if got := spatialCommit(s); (got == "向") != c.want {
			t.Errorf("%+v near %v: got %q", c.opt, c.near, got)
		}
	}
}

// APP#36：只打首音時「好意」是 ㄏ＋ㄧ，ㄏㄧ 接不上，但 ㄏ 是簡拼、ㄧ 是下一個音節，不是按錯 ㄒ。開著 Rejoin 時，正在連續簡拼
// 或觸控沒有明顯偏向鄰鍵（成本超過 loneSubstituteMax）就不在組音時換鍵（換了沒有成本、不經語言模型），兩個打出來的音節照打的
// 樣子放，由換鍵的合併弧比較兩種切法；真的按錯（哈 的 ㄏ 按成 ㄒ）照樣救回。觸控明顯偏向鄰鍵、或沒開 Rejoin 時照原本在組音時換。
func TestRejoinDecidesALoneAbbreviatedInitial(t *testing.T) {
	rejoin := mergeOn
	rejoin.Rejoin = 3
	far := 3.0
	for _, c := range []struct {
		opt  touchOptions
		lead string
		cost float64
		want string
	}{
		{rejoin, "", far, "ㄏ ㄧ"},
		{rejoin, "ㄋ", 0.5, "ㄋ ㄏ ㄧ"}, // 正在連續簡拼
		{rejoin, "", 0.5, "ㄒㄧ"},     // 觸控明顯偏向 ㄒ
		{mergeOn, "", far, "ㄒㄧ"},    // 沒開 Rejoin
	} {
		s := probeMerge(t, true, c.opt)
		touchKeys(s, c.lead)
		probeTouch(s, "ㄏ", proto.NearKey{Symbol: "ㄒ", Cost: c.cost})
		probeTouch(s, "ㄧ")
		var got []string
		for _, y := range s.Syls {
			got = append(got, string(zhuyin.Syllable(y).Base()))
		}
		if g := strings.Join(append(got, s.Pending), " "); g != c.want {
			t.Errorf("rejoin %v %s ㄏ(ㄒ %.1f) ㄧ: composing %q, want %q", c.opt.Rejoin, c.lead, c.cost, g, c.want)
		}
	}
	for _, keys := range []string{"ㄒㄚ", "ㄒㄚˉ", "ㄋㄧˇㄒㄚ"} {
		s := probeMerge(t, true, rejoin)
		for _, k := range keys {
			if k == 'ㄒ' {
				probeTouch(s, "ㄒ", proto.NearKey{Symbol: "ㄏ", Cost: far})
			} else {
				probeTouch(s, string(k))
			}
		}
		if got := spatialCommit(s); !strings.HasSuffix(got, "哈") {
			t.Errorf("%s: got %q", keys, got)
		}
	}
}

// #418：選詞鎖定前面的字，後面的語言模型分數跟著變，可能要拆開或補上合併。選詞當下格數不能變，否則畫面接回時會讀寫到
// 選詞前那份格子的外面（用 make test-native-asan 執行會直接報錯）。接回之後才重新決定：fix 的游標在句尾，同一個請求就會
// 重新合併；從候選窗選時游標不在句尾，其餘的字照選詞前的樣子。兩種送出的都和畫面相同。
func TestPickKeepsTheMergesAfterIt(t *testing.T) {
	const merged, split = "話", "哈物" // ㄏㄚㄨ 合成一個音節，或照打的兩個音節
	for _, c := range []struct{ name, before, after string }{
		{"would split", merged, split},
		{"would merge", split, merged},
	} {
		t.Run(c.name, func(t *testing.T) {
			words := func() (*lexicon.Mem, *lm.Mem) {
				lex, sys := sessiontest.Merge()
				lex.Add(lexicon.Entry{Surface: "妳", Reading: zhuyin.ParseReading("ㄋㄧˇ"), PRW: 1})
				lex.Add(lexicon.Entry{Surface: split, Reading: zhuyin.ParseReading("ㄏㄚ ㄨˋ"), PRW: 1})
				sys.SetUni("妳", 1e-6)
				sys.SetUni(split, 1e-3)
				sys.SetBi("你", c.before, .5)
				sys.SetBi("妳", c.after, .99)
				return lex, sys
			}
			check := func(s *touchProbe, step, first, rest string) {
				t.Helper()
				want := 0
				if rest == merged {
					want = 1
				}
				if s.last.Text() != first+rest || s.merged() != want {
					t.Fatalf("%s: %q %q, want %q, %d merged", step, s.last.Text(), s.Syls, first+rest, want)
				}
			}
			open := func() *touchProbe {
				s := openTouchProbe(t, words, touchFlags(true), false, mergeOn)
				touchKeys(s, "ㄋㄧˇㄏㄚㄨ")
				s.key("'") // 切音節，先把合併決定下來
				check(s, "before the pick", "你", c.before)
				return s
			}
			sent := func(s *touchProbe, step string) {
				t.Helper()
				shown := s.last.Text()
				if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != shown {
					t.Errorf("%s: sent %q after showing %q", step, got, shown)
				}
			}
			fix := open()
			fix.send(proto.Request{Type: proto.Fix, To: 0, Length: 1, Word: "妳"})
			check(fix, "fix", "妳", c.after)
			sent(fix, "fix")
			sel := open()
			pickFromCandidates(t, sel, 0, 1, "妳")
			check(sel, "select", "妳", c.before)
			sent(sel, "select")
		})
	}
}
