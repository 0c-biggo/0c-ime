//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func newDiversityProbe(t *testing.T) *learningProbe {
	t.Helper()
	sys := lm.NewMem()
	sys.SetUni("在", 1e-8)
	sys.SetUni("沒有", 0.002)
	sys.SetBi("在", "沒有", 0.002)
	sys.SetUni("丼", 0.0001)
	p := learningPack(t, []lexicon.Entry{{Surface: "沒有", Reading: zhuyin.ParseReading("ㄇㄟˊ ㄧㄡˇ"), PRW: 1}}, sys)
	p.day(100)
	return p
}

func (p *learningProbe) probability(left, word string) int {
	return p.add("prob\t" + left + "\t" + word)
}

func (p *learningProbe) prob(i int) float64 {
	p.t.Helper()
	v := p.numbers(i, 1)[0]
	if v <= 0 || v > 1 {
		p.t.Fatalf("第 %d 步 %q 的機率超出範圍 %g", i+1, p.commands[i], v)
	}
	return v
}

func (p *learningProbe) continuations(n int) {
	for i := range n {
		p.add(fmt.Sprintf("F\t在\t詞%d", i))
	}
}

// 常用前文接過許多詞，未見過的後接詞仍要保有足夠的系統機率。
func TestFrequentLeftWordKeepsUnseenContinuations(t *testing.T) {
	p := newDiversityProbe(t)
	system := p.probability("在", "沒有")
	p.continuations(30)
	current := p.probability("在", "沒有")
	p.add("type_prior\t0\t")
	old := p.probability("在", "沒有")
	p.run()
	if a, b := p.prob(old)/p.prob(system), p.prob(current)/p.prob(system); a > 0.15 || b < 0.45 {
		t.Fatalf("在後面接過 30 種詞，停用與啟用多樣性時的先驗比例 %g、%g", a, b)
	}
}

func TestSparseContextUnchanged(t *testing.T) {
	p := newDiversityProbe(t)
	for range 5 {
		p.add("F\t親子\t景")
	}
	p.add("F\t親子\t丼")
	enabled := p.probability("親子", "丼")
	p.add("type_prior\t0\t")
	disabled := p.probability("親子", "丼")
	p.run()
	if a, b := p.prob(enabled), p.prob(disabled); a != b {
		t.Fatalf("稀疏前文的機率不應改變 %g → %g", a, b)
	}
}

func TestDiversityFollowsDecay(t *testing.T) {
	p := newDiversityProbe(t)
	p.continuations(30)
	before := p.probability("在", "沒有")
	p.day(160)
	after := p.probability("在", "沒有")
	p.add("R\t\t")
	p.day(100)
	for range 100 {
		p.add("F\t在\t這裡")
	}
	p.continuations(10)
	frequent := p.probability("在", "沒有")
	p.day(160)
	idle := p.probability("在", "沒有")
	p.run()
	if ratio := p.prob(after) / p.prob(before); ratio < 0.99 || ratio > 1.01 {
		t.Fatalf("只出現一次的後接詞衰減後，先驗比例應維持 %g", ratio)
	}
	if p.prob(idle) <= p.prob(frequent) {
		t.Fatal("閒置後常用詞對的影響應減弱")
	}
}

// 詞對的增量調整和讀回存檔重建索引，對未見過的後接詞應產生相同結果。
func TestDiversityAfterForgetAndReload(t *testing.T) {
	p := newDiversityProbe(t)
	p.add("F\t在\t這裡")
	for i := range 50 {
		p.add(fmt.Sprintf("F\t在\t這%d", i%7))
	}
	var steps [][2]int
	check := func() {
		before := p.probability("在", "沒有")
		p.add("B\t\t")
		steps = append(steps, [2]int{before, p.probability("在", "沒有")})
	}
	check()
	p.add("X\t這3\t1")
	check()
	p.add("F\t在\t這8")
	check()
	p.day(160)
	check()
	p.run()
	for i, pair := range steps {
		if a, b := p.prob(pair[0]), p.prob(pair[1]); a != b {
			t.Fatalf("第 %d 次重載後多樣性改變 %g → %g", i+1, a, b)
		}
	}
}

func TestProbIsBoundedAndConservative(t *testing.T) {
	sys := lm.NewMem()
	sys.SetUni("丼", 5e-6)
	p := learningPack(t, []lexicon.Entry{{Surface: "丼", Reading: zhuyin.ParseReading("ㄐㄧㄥˇ"), PRW: 1}}, sys)
	// 每次聯想詞學習的權重是 0.25，四次合計一個觀察單位。
	for range 4 {
		p.add("F\t親子\t丼")
	}
	sparse := p.probability("親子", "丼")
	for range 4 * 500 {
		p.add("F\t的\t事")
	}
	for range 4 {
		p.add("F\t的\t丼")
	}
	busy := p.probability("的", "丼")
	p.run()
	if a, b := p.prob(sparse), p.prob(busy); a < 0.4 || b > 0.01 {
		t.Fatalf("相同學習量在稀疏和高頻前文的機率 %g、%g", a, b)
	}
}
