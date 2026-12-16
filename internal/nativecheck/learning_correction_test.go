//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const (
	zaiHai  = "ㄗㄞˋ ㄏㄞˇ"
	zaiJian = "ㄗㄞˋ ㄐㄧㄢˋ"
)

func newCorrectionProbe(t *testing.T) *learningProbe {
	t.Helper()
	var entries []lexicon.Entry
	for _, e := range []struct{ word, reading string }{
		{"再", "ㄗㄞˋ"}, {"在", "ㄗㄞˋ"}, {"海", "ㄏㄞˇ"}, {"見", "ㄐㄧㄢˋ"}, {"建", "ㄐㄧㄢˋ"},
		{"再海", zaiHai}, {"再見", zaiJian}, {"在見", zaiJian}, {"在建", zaiJian},
		{"為什麼", "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙"}, {"什麼", "ㄕㄜˊ ㄇㄜ˙"},
	} {
		entries = append(entries, lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
	}
	p := learningPack(t, entries, lm.NewMem())
	p.day(100)
	return p
}

func (p *learningProbe) pickBefore(word, right string) {
	p.add(fmt.Sprintf("L\t%d:%d,0:%d\t", learnManual, p.entry(word), p.entry(right)))
}

func (p *learningProbe) cost(reading string, at int, word string) int {
	return p.add(fmt.Sprintf("cost\t%d:%d\t%s", p.entry(word), at, standardKeys(reading)[1:]))
}

func TestScopedCorrectionPreservesOtherReadingsAndHistoricalCounts(t *testing.T) {
	p := newCorrectionProbe(t)
	for range 20 {
		p.submit("", "再", learnPassive)
	}
	p.pickBefore("在", "海")
	prior, picked := p.usage("<s>", "再"), p.usage("<s>", "在")
	rejected, whole := p.cost(zaiHai, 0, "再"), p.cost(zaiHai, 0, "再海")
	free := []int{
		p.cost(zaiHai, 0, "在"), p.cost(zaiJian, 0, "再"), p.cost("ㄗㄞˋ", 0, "再"),
		p.cost("ㄗㄞˋ ㄏㄞˋ", 0, "再"), p.cost("ㄨㄛˇ "+zaiHai, 1, "再"),
	}
	p.run()
	if p.numbers(prior, 6)[1] != 5 || p.evidence(prior) <= 0 || p.numbers(picked, 6)[1] != 0.25 {
		t.Fatalf("更正應保留共用歷史，句首只增加被動計數 %s / %s", p.replies[prior], p.replies[picked])
	}
	p.want(rejected, "8")
	p.want(whole, "8")
	for _, i := range free {
		p.want(i, "0")
	}
}

func TestCorrectionSurvivesSegmentationAndLatestChoiceWins(t *testing.T) {
	p := newCorrectionProbe(t)
	p.submit("", "再見", learnManual)
	a, b := p.cost(zaiJian, 0, "在"), p.cost(zaiJian, 1, "建")
	whole, chosen := p.cost(zaiJian, 0, "在建"), p.cost(zaiJian, 0, "再見")
	p.day(131)
	p.pickBefore("在", "見")
	fresh, old := p.cost(zaiJian, 0, "在見"), p.cost(zaiJian, 0, "再")
	p.run()
	p.want(a, "4")
	p.want(b, "4")
	p.want(whole, "8")
	p.want(chosen, "0")
	p.want(fresh, "0")
	p.want(old, "8")
}

func TestContraryPickAcrossWindowsReturnsToModel(t *testing.T) {
	p := newCorrectionProbe(t)
	p.submit("", "再見", learnManual)
	p.pickBefore("在", "見")
	a, b := p.cost(zaiJian, 0, "在建"), p.cost(zaiJian, 0, "再見")
	p.add("R\t\t")
	p.day(100)
	p.submit("", "再海", learnManual)
	p.day(131)
	p.pickBefore("在", "海")
	p.add(fmt.Sprintf("T\t%d\t", 131*86400+7200))
	p.pickBefore("再", "海")
	// 單字偏好抵銷後，更早的整詞「再海」不能復活。
	c, d := p.cost(zaiHai, 0, "在"), p.cost(zaiHai, 0, "再")
	p.run()
	for _, i := range []int{a, b, c, d} {
		p.want(i, "0")
	}
}

func TestRepeatedPreferenceSurvivesOneContraryPick(t *testing.T) {
	p := newCorrectionProbe(t)
	for day := 100; day < 103; day++ {
		p.pickBefore("在", "海")
		p.day(day + 1)
	}
	p.pickBefore("再", "海")
	old := p.cost(zaiHai, 0, "再")
	for range 3 {
		p.pickBefore("再", "海")
	}
	fresh := p.cost(zaiHai, 0, "在")
	p.run()
	if p.numbers(old, 1)[0] <= 0 {
		t.Fatal("一次反向選取不應抹掉反覆確認的偏好")
	}
	p.want(fresh, "8")
}

func TestConflictingPicksReturnToModel(t *testing.T) {
	p := newCorrectionProbe(t)
	p.pickBefore("在", "海")
	p.add(fmt.Sprintf("T\t%d\t", 100*86400+7200))
	p.pickBefore("再", "海")
	a, b := p.cost(zaiHai, 0, "在"), p.cost(zaiHai, 0, "再")
	p.pickBefore("再", "海")
	c, d := p.cost(zaiHai, 0, "在"), p.cost(zaiHai, 0, "再")
	p.add("R\t\t")
	p.day(100)
	p.pickBefore("在", "海")
	p.day(131)
	p.pickBefore("再", "海")
	replaced := p.cost(zaiHai, 0, "在")
	p.run()
	p.want(a, "0")
	p.want(b, "0")
	p.want(c, "8")
	p.want(d, "0")
	p.want(replaced, "8")
}

func TestCorrectionStoreDecayForgetAndLegacy(t *testing.T) {
	p := newCorrectionProbe(t)
	p.pickBefore("在", "海")
	before := p.cost(zaiHai, 0, "再")
	saved := p.roundtrip()
	p.day(130)
	after := p.cost(zaiHai, 0, "再")
	p.add("X\t在\t1")
	removed := p.snapshot()
	p.load(`{"Bi":{"<s>\t再":1}}`, 0)
	legacy := p.snapshot()
	p.pickBefore("在", "海")
	learned := p.snapshot()
	p.run()
	p.checkedStore(saved)
	p.want(before, "8")
	p.want(after, "4")
	if len(tableOf(p.store(removed), "Corrections")) != 0 || len(tableOf(p.store(legacy), "Corrections")) != 0 ||
		len(tableOf(p.store(learned), "Corrections")) != 1 {
		t.Fatal("忘記後及讀入舊檔時應清空更正，之後可以重新學習")
	}
}

func TestForgetNeighbourRemovesDependentCorrection(t *testing.T) {
	p := newCorrectionProbe(t)
	p.pickBefore("在", "海")
	before := p.cost(zaiHai, 0, "再")
	p.add("X\t海\t1")
	removed := p.snapshot()
	p.run()
	p.want(before, "8")
	if len(tableOf(p.store(removed), "Corrections")) != 0 {
		t.Fatal("撤銷相鄰詞須移除依賴它的更正")
	}
}

func TestCorrectionCapacityDeterministicAndNoTabEvidence(t *testing.T) {
	p := newCorrectionProbe(t)
	p.add(fmt.Sprintf("L\t%d:%d,0:%d\t", learnCompletion, p.entry("在"), p.entry("海")))
	tab := p.snapshot()
	// 以實際可載入的讀音和連號序號填滿歷史，淘汰只看序號，與寫入順序無關。
	const limit = 2048
	ys := []string{"ㄅㄚ", "ㄆㄚ", "ㄇㄚ", "ㄈㄚ", "ㄉㄚ", "ㄊㄚ", "ㄋㄚ", "ㄌㄚ"}
	history := make(map[string]any, limit)
	for i := range limit {
		r := fmt.Sprintf("%s %s %s %s", ys[i%8], ys[i/8%8], ys[i/64%8], ys[i/512%8])
		history[r+"\t\t"] = map[string]any{"Reading": r, "Word": "甲乙丙丁", "Updated": 100 * 86400, "Serial": i + 1}
	}
	raw, err := json.Marshal(map[string]any{"Format": 8, "CorrectionSerial": limit, "Corrections": history})
	if err != nil {
		t.Fatal(err)
	}
	p.load(string(raw), 0)
	p.day(100)
	full := p.snapshot()
	p.pickBefore("在", "海")
	saved := p.snapshot()
	p.run()
	if len(tableOf(p.store(tab), "Corrections")) != 0 {
		t.Fatal("Tab 不算明確更正")
	}
	if len(tableOf(p.store(full), "Corrections")) != limit {
		t.Fatal("未載入全部更正")
	}
	got := tableOf(p.store(saved), "Corrections")
	if len(got) != limit || got["ㄅㄚ ㄅㄚ ㄅㄚ ㄅㄚ\t\t"] != nil || tableOf(got, "ㄗㄞˋ\t\tㄏㄞˇ")["Word"] != "在" {
		t.Fatal("新增更正只應逐出最舊的一筆")
	}
}

func TestSelectionEnclosedByLongerWordIsLearned(t *testing.T) {
	p := newCorrectionProbe(t)
	p.add(fmt.Sprintf("L\t0:%d\tS1:%d", p.entry("為什麼"), p.entry("什麼")))
	saved := p.snapshot()
	p.add("X\t為什麼\t1")
	removed := p.snapshot()
	p.run()
	s := p.store(saved)
	c := tableOf(tableOf(s, "Corrections"), "ㄕㄜˊ ㄇㄜ˙\tㄨㄟˋ\t")
	if c["Word"] != "什麼" || c["LeftWord"] != "為什麼" {
		t.Fatalf("手選未保留外層詞 %v", c)
	}
	r := tableOf(s, "Readings")
	if len(r) != 1 || r["什麼\tㄕㄜˊ ㄇㄜ˙"] != true {
		t.Fatalf("個人讀音應只記手選區間 %v", r)
	}
	if u := tableOf(s, "Uni"); u["為什麼"] != 0.25 || u["什麼"] != nil {
		t.Fatalf("一般計數應依路徑 %v", u)
	}
	if len(tableOf(p.store(removed), "Corrections")) != 0 {
		t.Fatal("撤銷外層詞應一併移除依附的更正")
	}
}
