//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func newEvidenceProbe(t *testing.T) *learningProbe {
	t.Helper()
	p := learningPack(t, []lexicon.Entry{
		{Surface: "麻婆豆腐", Reading: zhuyin.ParseReading("ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ"), PRW: 1},
		{Surface: "麻婆豆花", Reading: zhuyin.ParseReading("ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄏㄨㄚ"), PRW: 1},
		{Surface: "想吃", Reading: zhuyin.ParseReading("ㄒㄧㄤˇ ㄔ"), PRW: 1},
	}, lm.NewMem())
	p.day(100)
	return p
}

func (p *learningProbe) usage(left, word string) int {
	return p.add("U\t" + left + "\t" + word)
}

// zc_personal_usage 的第五欄包含相符前文的證據及受限的全域回退。
func (p *learningProbe) evidence(i int) float64 {
	p.t.Helper()
	return p.numbers(i, 6)[4]
}

func TestBurstAndHabitReplay(t *testing.T) {
	burst, habit := newEvidenceProbe(t), newEvidenceProbe(t)
	for range 12 {
		burst.submit("", "麻婆豆腐", learnManual)
	}
	immediate := burst.usage("<s>", "麻婆豆腐")
	cold := habit.usage("<s>", "麻婆豆腐")
	for day := 100; day < 112; day++ {
		habit.day(day)
		habit.submit("", "麻婆豆腐", learnManual)
	}
	burst.day(130)
	habit.day(130)
	b, h := burst.usage("<s>", "麻婆豆腐"), habit.usage("<s>", "麻婆豆腐")
	other := habit.usage("完全不同的上下文", "麻婆豆腐")
	burst.run()
	habit.run()
	if habit.evidence(cold) != 0 || habit.evidence(other) > 2 {
		t.Fatal("冷啟動或不同語境不應套用原語境的習慣")
	}
	if now, later, regular := burst.evidence(immediate), burst.evidence(b), habit.evidence(h); later <= 0 || later >= now || regular <= later*3 {
		t.Fatalf("爆量應淡出，跨日習慣應保留較多證據，當下 %g、爆量 %g、習慣 %g", now, later, regular)
	}
}

func TestEvidenceBoundedAndContextual(t *testing.T) {
	p := newEvidenceProbe(t)
	for day := 100; day < 200; day++ {
		p.day(day)
		for range 100 {
			p.submit("想吃", "麻婆豆腐", learnCompletion)
		}
	}
	here, other := p.usage("想吃", "麻婆豆腐"), p.usage("討論", "麻婆豆腐")
	p.run()
	if local, elsewhere := p.evidence(here), p.evidence(other); local > 24 || local <= elsewhere || elsewhere > 2 {
		t.Fatalf("大量補全後仍應限制證據及全域回退，同語境 %g，其他語境 %g", local, elsewhere)
	}
}

func TestTimeDecaySurvivesRestartAndClockRollback(t *testing.T) {
	p := newEvidenceProbe(t)
	p.submit("", "麻婆豆腐", learnManual)
	before := p.usage("<s>", "麻婆豆腐")
	end := p.roundtrip()
	p.day(130)
	after := p.usage("<s>", "麻婆豆腐")
	p.day(120)
	back := p.usage("<s>", "麻婆豆腐")
	p.day(160)
	later := p.usage("<s>", "麻婆豆腐")
	p.run()
	p.checkedStore(end)
	if n, m := p.numbers(before, 6)[0], p.numbers(after, 6)[0]; n <= 0 || math.Abs(m-n/2) > 1e-12 {
		t.Fatalf("重啟後 30 天詞頻應減半 %g → %g", n, m)
	}
	if p.evidence(after) != p.evidence(back) || p.evidence(later) >= p.evidence(after) {
		t.Fatalf("時鐘倒退不能恢復證據，閒置也應衰減 %s → %s → %s", p.replies[after], p.replies[back], p.replies[later])
	}
}

const decodeOyakodon = "8\t\tfup y3ru/3" // ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ

func TestLegacyStoreDoesNotInventStrongEvidence(t *testing.T) {
	p := newEvidenceProbe(t)
	p.load(`{"Uses":{"麻婆豆腐":1000},"Phrases":{"親子丼":"ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ"},"PhraseOrder":["親子丼"],"Uni":{"親子丼":2},"Total":2}`, 0)
	p.day(100)
	old := p.usage("<s>", "麻婆豆腐")
	phrase := p.add(decodeOyakodon)
	stored := p.snapshot()
	p.submit("", "麻婆豆腐", learnPassive)
	recent := p.usage("<s>", "麻婆豆腐")
	p.run()
	if p.evidence(old) != 0 || p.evidence(recent) <= 0 {
		t.Fatal("舊 Uses 不應產生證據，載入後仍應累積新證據")
	}
	if tableOf(p.store(stored), "Uni")["親子丼"] != 2.0 || !strings.HasSuffix(p.replies[phrase], "\t0-3:0:0:親子丼") {
		t.Fatalf("舊片語必須可解碼並保留詞頻 %s", p.replies[phrase])
	}
}

func TestForgetRemovesEvidenceAndPassiveCannotRestore(t *testing.T) {
	p := newEvidenceProbe(t)
	p.submit("", "麻婆豆腐", learnManual)
	before := p.usage("<s>", "麻婆豆腐")
	p.add("X\t麻婆豆腐\t1")
	p.submit("", "麻婆豆腐", learnPassive)
	blocked := p.usage("<s>", "麻婆豆腐")
	p.submit("", "麻婆豆腐", learnManual)
	restored := p.usage("<s>", "麻婆豆腐")
	p.run()
	if p.evidence(before) <= 0 || p.evidence(blocked) != 0 || p.evidence(restored) <= 0 {
		t.Fatalf("停止學習後只有明確手選可恢復 %s → %s → %s", p.replies[before], p.replies[blocked], p.replies[restored])
	}
}

func TestDecayRetainsPersonalPhraseAndReading(t *testing.T) {
	p := newLearningProbe(t)
	p.day(100)
	p.learnOyakodon(2)
	before := p.usage("<s>", "親子丼")
	p.day(1000)
	after := p.usage("<s>", "親子丼")
	saved := p.snapshot()
	phrase := p.add(decodeOyakodon)
	p.run()
	if p.evidence(before) <= 0 || p.evidence(after) >= p.evidence(before) {
		t.Fatalf("晉升後學習證據應隨時間衰減 %s → %s", p.replies[before], p.replies[after])
	}
	s := p.store(saved)
	if tableOf(s, "Phrases")["親子丼"] != "ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ" || tableOf(s, "Readings")["丼\tㄐㄧㄥˇ"] != true || !strings.HasSuffix(p.replies[phrase], "\t0-3:0:0:親子丼") {
		t.Fatalf("衰減後應保留個人片語與讀音 %s %s", p.replies[phrase], p.replies[saved])
	}
}

// 同一個前綴、兩個詞的系統機率相同。用實際補全信心驗證一般證據與語境更正的合計。
func TestEvidenceDistinguishesIntent(t *testing.T) {
	var scores []float64
	for _, source := range []int{learnPassive, learnCompletion, learnManual} {
		p := newEvidenceProbe(t)
		p.submit("", "麻婆豆腐", source)
		completion := p.add("H\t\ta86qi6") // 麻婆
		p.run()
		confidence, word, ok := strings.Cut(p.replies[completion], "\t")
		if !ok || !strings.HasPrefix(word, "麻婆豆腐 ") {
			t.Fatalf("補全結果不符 %s", p.replies[completion])
		}
		score, err := strconv.ParseFloat(confidence, 64)
		if err != nil {
			t.Fatal(err)
		}
		scores = append(scores, score)
	}
	if !(0.5 < scores[0] && scores[0] < scores[1] && scores[1] < scores[2] && scores[2] < 1) {
		t.Fatalf("同音候選的補全信心應為手選 > 補全 > 被動提交 %v", scores)
	}
}

func TestCorrectionPreservesAggregateEvidenceAndScopesRejection(t *testing.T) {
	p := learningPack(t, []lexicon.Entry{
		{Surface: "景", Reading: zhuyin.ParseReading("ㄐㄧㄥˇ"), PRW: 1},
		{Surface: "丼", Reading: zhuyin.ParseReading("ㄐㄧㄥˇ"), PRW: 1},
		{Surface: "風", Reading: zhuyin.ParseReading("ㄈㄥ"), PRW: 1},
	}, lm.NewMem())
	p.day(100)
	for range 4 {
		p.submit("", "景", learnPassive)
		p.submit("風", "景", learnPassive)
	}
	p.submit("", "丼", learnManual)
	a, b := p.usage("<s>", "景"), p.usage("風", "景")
	penalty := func(word, keys string) int { return p.add(fmt.Sprintf("cost\t%d\t%s", p.entry(word), keys)) }
	rejected, chosen, other := penalty("景", "ru/3"), penalty("丼", "ru/3"), penalty("景", "z/ ru/3")
	p.add("X\t風\t1")
	removed, fallback := p.usage("風", "景"), p.usage("其他", "景")
	p.run()
	if p.evidence(a) <= 0 || p.evidence(b) <= 0 {
		t.Fatal("更正不得清除共用補全證據")
	}
	if p.numbers(rejected, 1)[0] <= 0 || p.numbers(chosen, 1)[0] != 0 || p.numbers(other, 1)[0] != 0 {
		t.Fatalf("手選丼只應抑制句首的景 %s / %s / %s", p.replies[rejected], p.replies[chosen], p.replies[other])
	}
	if p.evidence(removed) != 0 || p.evidence(fallback) != 0 {
		t.Fatal("刪除相關上下文後不應有全域回退殘留")
	}
}
