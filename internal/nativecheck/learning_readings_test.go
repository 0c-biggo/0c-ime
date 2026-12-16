//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newReadingProbe 是 #375 的測試詞庫，讀音權重照 0.2.16 資料包：
//   - 喔：ㄛ 1，次要讀音 ㄨㄛˋ（0.1）——沒有別的非次要讀音。
//   - 得：ㄉㄜˊ 1，次要讀音 ㄉㄜ˙（0.1）。
//   - 不會：ㄅㄨˊ ㄏㄨㄟˋ 與 ㄅㄨˋ ㄏㄨㄟˋ 都是 1（變調，同一級）；ㄅㄨˋ ㄏㄨㄟˋ 另有「部會」。
//   - 還：ㄏㄞˊ 1、ㄏㄨㄢˊ 0.5（通行音，低一級）。
//   - 都市：ㄉㄨ ㄕˋ 1，另有破音字用常用音打的規則讀音 ㄉㄡ ㄕˋ（0.2），跟「都是」同音。
func newReadingProbe(t *testing.T) *learningProbe {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for _, e := range []struct {
		w, r string
		prw  float64
	}{
		{"喔", "ㄛ", 1}, {"喔", "ㄨㄛˋ", 0.1}, {"沃", "ㄨㄛˋ", 1},
		{"得", "ㄉㄜˊ", 1}, {"得", "ㄉㄜ˙", 0.1}, {"的", "ㄉㄜ˙", 1}, {"德", "ㄉㄜˊ", 1},
		{"不會", "ㄅㄨˊ ㄏㄨㄟˋ", 1}, {"不會", "ㄅㄨˋ ㄏㄨㄟˋ", 1}, {"部會", "ㄅㄨˋ ㄏㄨㄟˋ", 1},
		{"還", "ㄏㄞˊ", 1}, {"還", "ㄏㄨㄢˊ", 0.5}, {"環", "ㄏㄨㄢˊ", 1}, {"孩", "ㄏㄞˊ", 1},
		{"都市", "ㄉㄨ ㄕˋ", 1}, {"都市", "ㄉㄡ ㄕˋ", 0.2}, {"都是", "ㄉㄡ ㄕˋ", 1},
		{"跑", "ㄆㄠˇ", 1}, {"要", "ㄧㄠˋ", 1},
	} {
		entries = append(entries, lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, 1e-4)
	}
	return learningPack(t, entries, sys)
}

// learnReading 被動送出一個詞（前面接 left；空字串是句首）。

func (p *learningProbe) reading(left, key string) int {
	p.t.Helper()
	return p.add(fmt.Sprintf("reading\t%s\t%d", left, p.entry(key)))
}

type readingTerms struct{ arc, word, prior float64 }

func (p *learningProbe) terms(i int) readingTerms {
	p.t.Helper()
	n := p.numbers(i, 3)
	if n[0] <= 0 || n[1] <= 0 || n[2] <= 0 {
		p.t.Fatalf("%q 機率應為正值 %v", p.commands[i], n)
	}
	return readingTerms{n[0], n[1], n[2]}
}

func (p *learningProbe) fullCounts(steps ...int) {
	p.t.Helper()
	for _, i := range steps {
		if v := p.terms(i); v.arc != v.word {
			p.t.Fatalf("%q 應計入全部學習 %+v", p.commands[i], v)
		}
	}
}

func (p *learningProbe) noReadingCounts(i int) {
	p.t.Helper()
	s := p.store(i)
	if len(tableOf(s, "BiReadings"))+len(tableOf(s, "UniReadings")) != 0 {
		p.t.Fatalf("不應另記讀音 %s", p.replies[i])
	}
}

func TestTopReadingAloneIsNotRecorded(t *testing.T) {
	p := newReadingProbe(t)
	clean := p.reading("<s>", "喔\tㄨㄛˋ")
	for range 5 {
		p.submit("", "喔\tㄛ", learnPassive)
	}
	saved := p.snapshot()
	top := p.reading("<s>", "喔\tㄛ")
	minor := p.reading("<s>", "喔\tㄨㄛˋ")
	other := p.reading("<s>", "沃")
	p.run()
	p.noReadingCounts(saved)
	p.fullCounts(top)
	if v := p.terms(minor); v.arc > p.terms(clean).arc || v.arc > v.prior || v.arc*0.1 >= p.terms(other).arc {
		t.Fatalf("學習喔（ㄛ）不應提高次要讀音或勝過沃 %+v", v)
	}
}

func TestMinorReadingCountsStayOnThatReading(t *testing.T) {
	p := newReadingProbe(t)
	for range 4 {
		p.submit("跑", "得\tㄉㄜ˙", learnPassive)
	}
	saved := p.snapshot()
	minor := p.reading("跑", "得\tㄉㄜ˙")
	other := p.reading("跑", "的")
	top := p.reading("跑", "得\tㄉㄜˊ")
	p.run()
	s := p.store(saved)
	for _, f := range []string{"Bi", "Uni"} {
		k := "得"
		if f == "Bi" {
			k = "跑\t得"
		}
		r := tableOf(s, f+"Readings")
		if len(r) != 1 || !compareValue(r[k], map[string]any{"ㄉㄜ˙": 1.0}) || tableOf(s, f)[k] != 1.0 {
			t.Fatalf("跑得應只記輕聲 %s", p.replies[saved])
		}
	}
	p.fullCounts(minor)
	if v := p.terms(top); v.arc > v.prior || p.terms(minor).arc*0.1 <= p.terms(other).arc {
		t.Fatalf("輕聲的得應勝過的，且不影響二聲 %+v", v)
	}
}

func TestTopTierReadingsShareCounts(t *testing.T) {
	p := newReadingProbe(t)
	const a, b = "不會\tㄅㄨˊ ㄏㄨㄟˋ", "不會\tㄅㄨˋ ㄏㄨㄟˋ"
	before, rival := p.reading("<s>", b), p.reading("<s>", "部會")
	for range 3 {
		p.submit("", a, learnPassive)
	}
	p.submit("", b, learnPassive)
	saved := p.snapshot()
	first, second, other := p.reading("<s>", a), p.reading("<s>", b), p.reading("<s>", "部會")
	p.run()
	p.noReadingCounts(saved)
	p.fullCounts(first, second)
	if p.terms(before).arc != p.terms(rival).arc || p.terms(second).arc <= 10*p.terms(other).arc {
		t.Fatal("不會兩種變調應共享計數並勝過部會")
	}
}

func TestLowerTierReadingsAreSeparate(t *testing.T) {
	p := newReadingProbe(t)
	for range 3 {
		p.submit("要", "還\tㄏㄞˊ", learnPassive)
	}
	p.submit("要", "還\tㄏㄨㄢˊ", learnPassive)
	a, b := p.reading("要", "還\tㄏㄞˊ"), p.reading("要", "還\tㄏㄨㄢˊ")
	counts := p.snapshot()
	for range 6 {
		p.submit("", "都市\tㄉㄨ ㄕˋ", learnPassive)
	}
	saved := p.snapshot()
	top, low, other := p.reading("<s>", "都市\tㄉㄨ ㄕˋ"), p.reading("<s>", "都市\tㄉㄡ ㄕˋ"), p.reading("<s>", "都是")
	p.run()
	s := p.store(saved)
	want := map[string]any{"=": 0.75, "ㄏㄨㄢˊ": 0.25}
	if !compareValue(tableOf(s, "BiReadings")["要\t還"], want) || !compareValue(tableOf(s, "UniReadings")["還"], want) || !compareValue(tableOf(s, "UniReadings")["都市"], map[string]any{"=": 1.5}) {
		t.Fatalf("分讀音計數不符 %s", p.replies[saved])
	}
	x, y := p.terms(a), p.terms(b)
	// 詞與詞對的學習量均為 3:1。扣除共同的系統機率後，兩者的增量也應是 3:1。
	base := x.prior * 10000 / (10000 + p.store(counts)["Total"].(float64))
	if x.arc <= y.arc || math.Abs(x.arc-base-0.75*(x.word-base)) > 1e-12 || math.Abs(y.arc-base-0.25*(x.word-base)) > 1e-12 {
		t.Fatalf("還的分配不符 %+v %+v", x, y)
	}
	p.fullCounts(top)
	if p.terms(low).arc*0.2 >= p.terms(other).arc {
		t.Fatal("打都市（ㄉㄨ ㄕˋ）不應讓另一讀音勝過都是")
	}
}

// 聯想詞只有詞面，沒有指定讀音。
func TestFollowCountsAreLoose(t *testing.T) {
	p := newReadingProbe(t)
	p.add("F\t要\t還")
	saved := p.snapshot()
	a, b := p.reading("要", "還\tㄏㄞˊ"), p.reading("要", "還\tㄏㄨㄢˊ")
	p.run()
	p.noReadingCounts(saved)
	if tableOf(p.store(saved), "Bi")["要\t還"] != 0.25 {
		t.Fatal("漏記聯想詞")
	}
	p.fullCounts(a, b)
}

func TestLegacyStoreCountsAreLoose(t *testing.T) {
	p := newReadingProbe(t)
	p.load(`{"Format":7,"Bi":{"<s>\t喔":1.25,"跑\t得":1,"要\t還":0.5,"<s>\t都市":1},"Ctx":{"<s>":2.25,"跑":1,"要":0.5},
 "Uni":{"喔":1.25,"得":1,"還":0.5,"都市":1},"Total":3.75,"Time":3600,"TimeSet":true}`, 0)
	old := p.snapshot()
	before := p.reading("要", "還\tㄏㄨㄢˊ")
	full := []int{before, p.reading("<s>", "喔\tㄛ"), p.reading("跑", "得\tㄉㄜˊ"), p.reading("要", "還\tㄏㄞˊ"), p.reading("<s>", "都市\tㄉㄡ ㄕˋ")}
	minor := []int{p.reading("<s>", "喔\tㄨㄛˋ"), p.reading("跑", "得\tㄉㄜ˙")}
	p.submit("要", "還\tㄏㄞˊ", learnPassive)
	after := p.reading("要", "還\tㄏㄨㄢˊ")
	end := p.roundtrip()
	p.run()
	p.noReadingCounts(old)
	p.fullCounts(full...)
	for _, i := range minor {
		if v := p.terms(i); v.arc > v.prior {
			t.Fatalf("舊計數不應提高次要讀音 %+v", v)
		}
	}
	s := p.checkedStore(end)
	if !compareValue(tableOf(s, "BiReadings"), map[string]any{"要\t還": map[string]any{"=": 0.25}}) || tableOf(s, "Bi")["要\t還"] != 0.75 {
		t.Fatalf("應只記新學到的讀音 %s", p.replies[end])
	}
	x, y := p.terms(before), p.terms(after)
	if y.arc > x.arc || y.arc >= y.word || y.arc <= y.prior {
		t.Fatalf("ㄏㄨㄢˊ 應保有舊計數但不共用新計數 %+v → %+v", x, y)
	}
}

func TestReadingCountsBumpStoreFormat(t *testing.T) {
	p := newReadingProbe(t)
	saved := p.snapshot()
	p.load(`{"Format":9,"BiReadings":{"要\t還":{"ㄏㄞˊ":1}}}`, 2)
	p.run()
	if p.store(saved)["Format"] != 8.0 {
		t.Fatalf("讀音計數應使用格式 8 %s", p.replies[saved])
	}
}

func TestReadingCountsFollowCounts(t *testing.T) {
	p := newReadingProbe(t)
	p.add("T\t3600\t")
	for range 4 {
		p.submit("要", "還\tㄏㄨㄢˊ", learnPassive)
	}
	first := p.snapshot()
	p.add(fmt.Sprintf("T\t%d\t", 3600+45*86400))
	decayed := p.snapshot()
	p.add("X+\t還\t0")
	removed := p.snapshot()
	p.add("Z\t1\t")
	restored := p.snapshot()
	p.add(fmt.Sprintf("L+\t0:%d,0:%d\t", p.entry("要"), p.entry("還\tㄏㄞˊ")))
	two := p.snapshot()
	p.add("Z\t1\t")
	undone := p.snapshot()
	prune := p.add("p\tall\t0")
	pruned := p.snapshot()
	p.load(`{"Format":8,"Bi":{"要\t還":1},"Uni":{"還":1},"BiReadings":{"要\t還":{"ㄏㄞˊ":1},"要\t環":{"ㄏㄨㄢˊ":1}},"UniReadings":{"環":{"ㄏㄨㄢˊ":1},"還":{}}}`, 0)
	cleaned := p.snapshot()
	p.run()
	for _, i := range []int{first, decayed, restored, two, undone} {
		s := p.store(i)
		for field, key := range map[string]string{"Bi": "要\t還", "Uni": "還"} {
			counts := tableOf(tableOf(s, field+"Readings"), key)
			n, _ := tableOf(s, field)[key].(float64)
			want := map[string]any{"ㄏㄨㄢˊ": n}
			if i == two {
				want["="] = 0.25
				want["ㄏㄨㄢˊ"] = n - 0.25
			}
			if !compareValue(counts, want) || n <= 0 || i == first && n != 1 || i == decayed && n >= 1 {
				t.Fatalf("第 %d 步 %s 計數與讀音不符 %s", i+1, field, p.replies[i])
			}
		}
	}
	for _, i := range []int{restored, undone} {
		if !compareValue(p.store(i), p.store(decayed)) {
			t.Fatalf("復原後存檔不同 %s", p.replies[i])
		}
	}
	p.noReadingCounts(removed)
	p.noReadingCounts(pruned)
	if stats := strings.Split(p.replies[prune], ","); len(stats) != 10 || stats[1] == "0" || stats[3] == "0" {
		t.Fatalf("沒有清理詞對與詞頻 %v", stats)
	}
	s := p.store(cleaned)
	if len(tableOf(s, "UniReadings")) != 0 || !compareValue(tableOf(s, "BiReadings"), map[string]any{"要\t還": map[string]any{"ㄏㄞˊ": 1.0}}) {
		t.Fatalf("應刪除空紀錄及無對應計數的讀音 %s", p.replies[cleaned])
	}
}

func TestPickedMinorReadingJoinsTopTier(t *testing.T) {
	p := newReadingProbe(t)
	p.submit("", "喔\tㄛ", learnPassive)
	p.submit("", "喔\tㄨㄛˋ", learnManual)
	saved := p.snapshot()
	picked := p.reading("<s>", "喔\tㄨㄛˋ")
	p.run()
	if tableOf(p.store(saved), "Readings")["喔\tㄨㄛˋ"] != true {
		t.Fatal("手選未記下個人讀音")
	}
	p.noReadingCounts(saved)
	p.fullCounts(picked)
}

func TestReadingCountsRoundTrip(t *testing.T) {
	p := newReadingProbe(t)
	p.submit("要", "還\tㄏㄨㄢˊ", learnPassive)
	p.submit("要", "還\tㄏㄞˊ", learnPassive)
	p.submit("跑", "得\tㄉㄜ˙", learnPassive)
	end := p.roundtrip()
	p.run()
	p.checkedStore(end)
	if !strings.Contains(p.replies[end], `"UniReadings":{"得":{"ㄉㄜ˙":0.25},"還":{"=":0.25,"ㄏㄨㄢˊ":0.25}}`) {
		t.Fatalf("讀音存檔順序錯誤 %s", p.replies[end])
	}
	p.want(end, p.replies[end-2])
}
