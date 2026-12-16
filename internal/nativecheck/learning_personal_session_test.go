//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func personalProbe(t *testing.T, lex *lexicon.Mem, sys *lm.Mem) *learningProbe {
	t.Helper()
	var entries []lexicon.Entry
	lex.All(func(e lexicon.Entry) { entries = append(entries, e) })
	return learningPack(t, entries, sys)
}

func (p *learningProbe) rankedReading(reading string) int {
	return p.add("personal_probe\trank\t" + standardKeys(reading)[1:])
}

func (p *learningProbe) checkRanked(i int, want string) []string {
	p.t.Helper()
	f := strings.Split(p.replies[i], "\t")
	if len(f) != 3 || f[0] != want {
		p.t.Fatalf("%q 顯示 %q，預期 %q", p.commands[i], p.replies[i], want)
	}
	return f
}

// #122：自訂詞比照 #96 受保護。評分器偏好常用的「怡君→宜君」寫法、分數遠大於統計差距時，
// 也不能把使用者加的「陳怡君」換掉，不提示換回去；沒有自訂詞時評分器照常改寫（測試前提）。
func TestNeuralKeepsCustomWord(t *testing.T) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"陳", "ㄔㄣˊ", 1e-3}, {"怡", "ㄧˊ", 1e-5}, {"宜", "ㄧˊ", 1e-4}, {"君", "ㄐㄩㄣ", 1e-4},
		{"宜君", "ㄧˊ ㄐㄩㄣ", 1e-5}, {"甲乙", "ㄐㄧㄚˇ ㄧˇ", 1e-6}, {"丙丁戊", "ㄅㄧㄥˇ ㄉㄧㄥ ㄨˋ", 1e-6},
		{"今天", "ㄐㄧㄣ ㄊㄧㄢ", 1e-3}, {"今", "ㄐㄧㄣ", 1e-4}, {"天", "ㄊㄧㄢ", 1e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}

	p := personalProbe(t, lex, sys)
	const r = "ㄔㄣˊ ㄧˊ ㄐㄩㄣ"
	plain := p.rankedReading(r)
	dir := t.TempDir()
	dataWrite(t, dir, "edit.json", []byte(`{"op":0,"source":"manual","time":31,"items":[{"word":"陳怡君","readings":["ㄔㄣˊ ㄧˊ ㄐㄩㄣ"]}]}`))
	p.add("edit\t" + filepath.Join(dir, "edit.json") + "\t")
	alone := p.rankedReading(r)
	withLeft := p.rankedReading("ㄐㄧㄣ ㄊㄧㄢ " + r)
	p.run()
	if p.checkRanked(plain, "陳宜君")[2] == "0" {
		t.Fatal("未啟用評分器")
	}
	for id, want := range map[int]string{alone: "陳怡君", withLeft: "今天陳怡君"} {
		if hint := p.checkRanked(id, want)[1]; strings.Contains(hint, "宜") {
			t.Fatalf("不該提示換回「宜」：%q", hint)
		}
	}
}
func newLoneProbe(t *testing.T) *learningProbe {
	t.Helper()
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
	}{
		{"卅", "ㄙㄚˋ", 5.33e-5}, {"薩", "ㄙㄚˋ", 3.04e-5}, {"撒", "ㄙㄚˇ", 1.61e-5}, {"民", "ㄇㄧㄣˊ", 7.46e-5},
		{"披薩", "ㄆㄧ ㄙㄚˋ", 2.4e-5}, {"薩克斯風", "ㄙㄚˋ ㄎㄜˋ ㄙ ㄈㄥ", 8e-6},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.uni)
	}

	sys.SetUni(lm.BOS, lm.Unseen)
	return personalProbe(t, lex, sys)
}

// 比較 C 單音節與一般評分的個人機率、系統機率及先驗量。
func (p *learningProbe) loneTerms(word, base string) int {
	return p.add("personal_probe\tlone\t" + word + "\t" + base)
}

func (p *learningProbe) sameLoneTerms(ids ...int) {
	p.t.Helper()
	for _, i := range ids {
		n := p.numbers(i, 6)
		for j := range 3 {
			if n[j] != n[j+3] {
				p.t.Fatalf("%q 單音節分數不同：%v", p.commands[i], n)
			}
		}
	}
}

func TestLoneScorerWithoutBases(t *testing.T) {
	p := newLoneProbe(t)
	ids := []int{p.loneTerms("薩", ""), p.loneTerms("卅", ""), p.loneTerms("披薩", "")}
	p.run()
	p.sameLoneTerms(ids...)
}

func TestLoneScorerEqualsModelWithoutSentenceStartPairs(t *testing.T) {
	lex, sys := sessiontest.Toneless()
	p := personalProbe(t, lex, sys)
	var ids []int
	for _, w := range []string{"好", "號", "你好", "沒有這個詞"} {
		ids = append(ids, p.loneTerms(w, ""))
	}
	p.run()
	p.sameLoneTerms(ids...)
}

func TestLoneScorerCharacterFrequencyOnlyRaisesSingles(t *testing.T) {
	p := newLoneProbe(t)
	var same, higher []int
	for _, w := range []string{"披薩", "薩克斯風", "民", "沒有這個詞"} {
		same = append(same, p.loneTerms(w, "ㄙㄚ"))
	}
	for _, w := range []string{"薩", "卅", "撒"} {
		higher = append(higher, p.loneTerms(w, "ㄙㄚ"))
	}
	p.run()
	p.sameLoneTerms(same...)
	for _, i := range higher {
		n := p.numbers(i, 6)
		for j := range 3 {
			if n[j+3] < n[j] {
				t.Errorf("%q 單音節分數低於詞頻：%v", p.commands[i], n)
			}
		}
	}
	if p.numbers(higher[0], 6)[3] <= p.numbers(higher[1], 6)[3] {
		t.Fatal("計入詞內字頻後「薩」應高於「卅」")
	}
}

// 被動送出三次完整的「跑得快」，只有輕聲的「得」可使用該筆計數。
func TestPassiveMinorCountsDoNotLeakToMajorReading(t *testing.T) {
	lex, sys := passiveMinorWords()
	p := personalProbe(t, lex, sys)
	for range 3 {
		p.add(fmt.Sprintf("L\t0:%d,0:%d,0:%d\t", p.entry("跑"), p.entry("得\tㄉㄜ˙"), p.entry("快")))
	}
	major := p.reading("跑", "得\tㄉㄜˊ")
	minor := p.reading("跑", "得\tㄉㄜ˙")
	p.run()
	if v := p.terms(major); v.arc > v.prior {
		t.Fatalf("ㄉㄜˊ 的「得」超過沒學過時的量：%+v", v)
	}
	p.fullCounts(minor)
}

func TestMarkKeysAreOrdinaryKeysWithoutPreview(t *testing.T) {
	lex, sys := markWords()
	p := personalProbe(t, lex, sys)
	p.add("s\t0\t0")
	for _, k := range standardKeys("ㄨㄛˇ ㄏㄜˊ")[1:] {
		p.key(string(k))
	}
	step := func(key string) int { return p.add("keymark\t0,0,0,0\t" + key) }
	left, right := step(proto.KeyShiftLeft), step(proto.KeyShiftRight)
	p.key(proto.KeyDown)
	del, back := step(proto.KeyShiftDelete), step(proto.KeyShiftBackspace)
	p.run()
	for i, pos := range map[int]string{left: "1", right: "2", del: "2", back: "1"} {
		f := strings.Split(p.replies[i], "\t")
		if len(f) < 6 || !strings.HasSuffix(f[0], ","+pos+","+pos) || f[5] != "mark=0,0,0,0,0" || !strings.HasPrefix(f[0], "1,") {
			t.Fatalf("未開啟詞庫鍵時 %q 應如一般鍵：%q", p.commands[i], p.replies[i])
		}
	}
	p.preedit(del, "我和")
	p.preedit(back, "我")
}

func readingHabitProbe(t *testing.T) *learningProbe {
	t.Helper()
	lex, sys := sessiontest.ReadingHabit()
	p := personalProbe(t, lex, sys)
	p.day(1000)
	return p
}

func (p *learningProbe) habitText(r string) int {
	p.add("s\t0\t0")
	i := -1
	for _, k := range standardKeys(r)[1:] {
		i = p.key(string(k))
	}
	return i
}

// 「改程式」只有在使用者打過該詞對時才能拆開「改成」。
func TestReadingHabitOvercomesPrefixGuardOnlyForObservedPair(t *testing.T) {
	p := readingHabitProbe(t)
	for i, w := range []string{"用", "寫", "看"} {
		p.submit(w, "程式", learnManual)
		p.day(1001 + i)
	}
	const r = "ㄍㄞˇ ㄔㄥˊ ㄕˋ"
	before := p.habitText(r)
	// 頻繁使用單字「改」，讓前綴保護壓低的分數超過一份習慣分。
	p.add(fmt.Sprintf("personal_probe\trepeat\t%d,200", p.entry("改")))
	p.submit("改", "程式", learnPassive)
	after := p.habitText(r)
	intact := p.habitText("ㄍㄨㄛˋ ㄔㄥˊ ㄕˋ")
	prefix := p.habitText("ㄍㄞˇ ㄔㄥˊ")
	p.run()
	p.preedit(before, "改成是")
	p.preedit(after, "改程式")
	p.preedit(intact, "過程是")
	p.preedit(prefix, "改成")
}

// 評分器偏好「城市」。融合後「新」和「修」後面差 14 分，其餘差 8 分，
// 分別驗證高於、低於習慣保護門檻 10 分時的選字。
func TestReadingHabitAndNeuralShareTheSameSemantics(t *testing.T) {
	p := readingHabitProbe(t)
	const r = "ㄉㄜ˙ ㄔㄥˊ ㄕˋ"
	before := p.rankedReading(r)
	for i, w := range []string{"用", "寫", "看", "跑"} {
		p.submit(w, "程式", learnManual)
		p.day(1001 + i)
	}
	after := p.rankedReading(r)
	strong := p.rankedReading("ㄒㄧㄣ ㄔㄥˊ ㄕˋ")
	selected := p.rankedReading("ㄒㄧㄡ ㄔㄥˊ ㄕˋ")
	p.submit("這個", "城市", learnManual)
	other := p.rankedReading(r)
	local := p.rankedReading("ㄓㄜˋ ㄍㄜ˙ ㄔㄥˊ ㄕˋ")
	p.day(1184)
	decayed := p.rankedReading(r)
	p.run()
	if p.checkRanked(before, "的城市")[2] == "0" {
		t.Fatal("未啟用評分器")
	}
	p.checkRanked(after, "的程式")
	p.checkRanked(strong, "新城市")
	p.checkRanked(selected, "修程式")
	p.checkRanked(other, "的程式")
	p.checkRanked(local, "這個城市")
	p.checkRanked(decayed, "的城市")
}

func TestReadingHabitNoEffectWithoutPicks(t *testing.T) {
	p := readingHabitProbe(t)
	for i := range 30 {
		p.submit("", "程式", learnPassive)
		p.day(1001 + i)
	}
	saved := p.snapshot()
	lift := p.lift("程式")
	p.run()
	if len(p.confirmed(saved)) != 0 || p.score(lift) != 0 {
		t.Fatalf("被動送出不應有手選紀錄或習慣分數：%s %s", p.replies[saved], p.replies[lift])
	}
}

// 用前八名路徑驗證解碼器真正加上的習慣分，並交給神經選字確認兩邊採用相同判斷。
func TestReadingHabitJudgedByDecoderLift(t *testing.T) {
	for _, tc := range []struct {
		name, reading, want string
		pairs               map[[2]string]float64
		observed            bool
	}{
		{"詞本身是更長完整詞的前綴", "ㄒㄧㄡ ㄔㄥˊ ㄕˋ ㄇㄚˇ", "修程式嗎",
			map[[2]string]float64{{"修", "程式"}: 1e-3, {"修", "城市"}: 4e-4, {"程式", "嗎"}: .02, {"城市", "嗎"}: .02}, false},
		{"前一詞是完整詞的前綴但沒打過這個切法", "ㄍㄞˇ ㄔㄥˊ ㄕˋ", "改程式",
			map[[2]string]float64{{"改", "程式"}: .5, {"改", "城市"}: .2, {"改成", "是"}: 1e-5}, false},
		{"打過的切法加兩份", "ㄍㄞˇ ㄔㄥˊ ㄕˋ", "改程式",
			map[[2]string]float64{{"改", "程式"}: .02, {"改", "城市"}: .45, {"改成", "是"}: 1e-5}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lex, sys := sessiontest.ReadingHabit()
			for pair, prob := range tc.pairs {
				sys.SetBi(pair[0], pair[1], prob)
			}
			p := personalProbe(t, lex, sys)
			for i, w := range []string{"用", "寫", "看", "跑"} {
				p.day(1000 + i)
				p.submit(w, "程式", learnManual)
			}
			p.day(1004)
			city := 20
			if tc.observed {
				p.submit("改", "程式", learnPassive)
				p.submit("這個", "城市", learnManual)
				city = 4 // 兩種都選過，融合分差 8，只有習慣能保護這個切法。
			}
			full := p.lift("程式")
			diff := p.add("personal_probe\thabit_gap\t" + tc.reading)
			rank := p.add(fmt.Sprintf("personal_probe\tcity\t%d\t%s", city, standardKeys(tc.reading)[1:]))
			p.run()
			base := p.score(full)
			var got, gap float64
			var top string
			if n, err := fmt.Sscan(p.replies[diff], &got, &gap, &top); err != nil || n != 3 || top != tc.want || !(base > 0 && gap >= 0) {
				t.Fatalf("預期統計首選 %q 與含「城市」的對照路徑，取得 %q，習慣分 %g", tc.want, p.replies[diff], base)
			}
			if tc.observed {
				if math.Abs(got-2*base) > 1e-12 || gap <= base || gap > got {
					t.Fatalf("打過的切法應加兩份，分差介於一份與兩份之間：加分 %g，分差 %g，原始 %g", got, gap, base)
				}
			} else if got != 0 || gap > base {
				t.Fatalf("前綴保護下不加分，分差應在一份以內：加分 %g，分差 %g，原始 %g", got, gap, base)
			}
			if p.checkRanked(rank, tc.want)[2] == "0" {
				t.Fatal("評分器沒有收到「城市」候選")
			}
		})
	}
}
