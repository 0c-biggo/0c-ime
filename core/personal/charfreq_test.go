package personal

import (
	"math"
	"runtime"
	"sync"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func charFreqModel() *Model {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
		prw  float64
	}{
		{"卅", "ㄙㄚˋ", 5e-5, 1}, {"薩", "ㄙㄚˋ", 3e-5, 1}, {"披薩", "ㄆㄧ ㄙㄚˋ", 2e-5, 1}, {"菩薩", "ㄆㄨˊ ㄙㄚˋ", 1e-5, 1},
		{"撒", "ㄙㄚˇ", 1e-5, 1}, {"撒", "ㄙㄚ", 1e-5, 0.5}, {"撒嬌", "ㄙㄚ ㄐㄧㄠ", 4e-6, 1},
		{"西", "ㄒㄧ", 1e-4, 1}, {"東西", "ㄉㄨㄥ ㄒㄧ˙", 4e-5, 1}, {"東西", "ㄉㄨㄥ ㄒㄧ", 4e-5, 0.5},
		{"著", "ㄓㄜ˙", 1e-3, 1}, {"著", "ㄓㄠˊ", 1e-3, 0.1}, {"看著", "ㄎㄢˋ ㄓㄜ˙", 9e-4, 1}, {"睡著", "ㄕㄨㄟˋ ㄓㄠˊ", 3e-5, 1},
		{"灑", "ㄙㄚˇ", 0, 1}, {"薩路", "ㄙㄚˋ ㄌㄨˋ", 0, 1}, // 沒有次數（Mem 回 Unseen）：不算進字頻
		{"撤", "ㄔㄜˋ", 1e-5, 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		if e.uni > 0 {
			sys.SetUni(e.w, e.uni)
		}
	}
	return NewModel(lex, sys)
}

// CharUnigrams：字讀某個音節時的字頻是含它讀那個音的詞的詞頻（扣掉平滑值）× 讀音權重的總和，再除以單字在那個音節
// 最大的讀音權重（#374）。
func TestCharUnigramsCountOccurrencesInsideWords(t *testing.T) {
	m := charFreqModel()
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-12 }
	const u = lm.Unseen
	chars := m.CharUnigrams([]zhuyin.Syllable{"ㄙㄚ"})
	for _, c := range []struct {
		w    string
		want float64
	}{
		{"卅", 5e-5},
		{"薩", 3e-5 + 2e-5 + 1e-5 - 2*u}, // 披薩、菩薩各扣一份平滑值，單字自己那一份照留；薩路沒有次數，不算
		{"撒", 1e-5 + 4e-6 - u},          // 單字取權重最大的讀音（ㄙㄚˇ），撒嬌整個算
		{"灑", u},                        // 沒有次數的字照原來的詞頻
	} {
		if got, ok := chars.Of(c.w); !ok || !near(got, c.want) {
			t.Errorf("ㄙㄚ 的 %s 是 %g（%v），應為 %g", c.w, got, ok, c.want)
		}
	}
	for _, w := range []string{"披薩", "撤", "沒有"} {
		if got, ok := chars.Of(w); ok {
			t.Errorf("%s 不是讀 ㄙㄚ 的單字，卻查到 %g", w, got)
		}
	}
	// 同一個詞的兩個讀音（輕聲與本調）在同一個位置只算一次，取權重最大的。
	if got, _ := m.CharUnigrams([]zhuyin.Syllable{"ㄒㄧ"}).Of("西"); !near(got, 1e-4+4e-5-u) {
		t.Errorf("ㄒㄧ 的西是 %g，應為 1.4e-4", got)
	}
	// 破音字照讀音分開：ㄓㄠ 只算睡著，單字那一份是詞頻 × 讀音權重；解碼再乘上讀音權重（0.1）就是字頻。
	if got, _ := m.CharUnigrams([]zhuyin.Syllable{"ㄓㄠ"}).Of("著"); !near(got*0.1, u*0.1+(1e-3-u)*0.1+3e-5-u) {
		t.Errorf("ㄓㄠ 的著乘上讀音權重是 %g，應為 1.3e-4", got*0.1)
	}
	if got, _ := m.CharUnigrams([]zhuyin.Syllable{"ㄓㄜ"}).Of("著"); !near(got, 1e-3+9e-4-u) {
		t.Errorf("ㄓㄜ 的著是 %g，應為 1.9e-3", got)
	}
	// 好幾個音節（九宮格的一串鍵）時取字頻最高的那個讀音；沒有音節時什麼都查不到。
	if got, _ := m.CharUnigrams([]zhuyin.Syllable{"ㄓㄠ", "ㄓㄜ"}).Of("著"); !near(got, 1e-3+9e-4-u) {
		t.Errorf("ㄓㄠ、ㄓㄜ 的著是 %g，應為 1.9e-3", got)
	}
	if _, ok := m.CharUnigrams(nil).Of("薩"); ok {
		t.Error("沒有音節時不該查到字頻")
	}
}

// 字頻不低於原來的單字詞頻；先在背景建好（PrepareCharFrequency）、用到才建、兩邊同時到，結果都相同。
func TestCharUnigramsNeverBelowWordFrequencyAndPrepareIsEquivalent(t *testing.T) {
	lazy, prepared, racing := charFreqModel(), charFreqModel(), charFreqModel()
	prepared.PrepareCharFrequency()
	prepared.PrepareCharFrequency() // 建好之後再呼叫不做事
	done := make(chan struct{})
	go func() {
		racing.PrepareCharFrequency()
		close(done)
	}()
	bases := []zhuyin.Syllable{"ㄙㄚ", "ㄒㄧ"}
	for _, w := range []string{"卅", "薩", "撒", "灑", "西"} {
		a, _ := lazy.CharUnigrams(bases).Of(w)
		b, _ := prepared.CharUnigrams(bases).Of(w)
		c, _ := racing.CharUnigrams(bases).Of(w)
		if a != b || a != c {
			t.Errorf("%s：用到才建 %g、預先建 %g、同時建 %g", w, a, b, c)
		}
		if a < lazy.LM.Uni(w) {
			t.Errorf("%s 的字頻 %g 低於單字詞頻 %g", w, a, lazy.LM.Uni(w))
		}
	}
	<-done
}

// 詞庫不能依音節走訪時查不到字頻，呼叫端照原來的詞頻。
func TestCharUnigramsNeedAScannableLexicon(t *testing.T) {
	m := charFreqModel()
	m.Lex = &struct{ lexicon.Source }{m.Lex}
	if _, ok := m.CharUnigrams([]zhuyin.Syllable{"ㄙㄚ"}).Of("薩"); ok {
		t.Error("不能走訪的詞庫不該有字頻")
	}
}

// 同一份詞庫與語言模型的 Model（手機的 bridge 有兩個引擎）共用一張字頻表：只建一次，第二個 Model 的
// PrepareCharFrequency 不做事，兩邊同時要也只有一張；結果相同。自訂詞的下限是各自的，不進共用的表。
func TestCharFrequencyTableIsSharedAcrossModels(t *testing.T) {
	first := charFreqModel()
	second, third := NewModel(first.Lex, first.LM), NewModel(first.Lex, first.LM)
	var wg sync.WaitGroup
	for _, m := range []*Model{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.PrepareCharFrequency()
		}()
	}
	wg.Wait()
	bases := []zhuyin.Syllable{"ㄙㄚ"}
	a, _ := first.CharUnigrams(bases).Of("薩")
	b, _ := second.CharUnigrams(bases).Of("薩")
	c, _ := third.CharUnigrams(bases).Of("薩") // 沒有先建：直接拿到已經建好的那一張
	charFreqMu.Lock()
	shared := first.charFreq != nil && first.charFreq == second.charFreq && first.charFreq == third.charFreq
	rows := len(first.charFreq.rows)
	charFreqMu.Unlock()
	if !shared || rows != 1 {
		t.Fatalf("三個 Model 應共用同一張表與同一份查過的結果（共用 %v、%d 組）", shared, rows)
	}
	if a != b || a != c || a <= first.LM.Uni("薩") {
		t.Fatalf("三個 Model 查到 %g、%g、%g，應相同且高於單字詞頻", a, b, c)
	}
	// 自訂詞的下限只算在加了詞的那個 Model 上。
	if _, err := second.VocabAdd([]vocab.Entry{{Text: "灑", Readings: []string{"ㄙㄚˇ"}}}, "test"); err != nil {
		t.Fatalf("加自訂詞：%v", err)
	}
	plain, _ := first.CharUnigrams(bases).Of("灑")
	floored, _ := second.CharUnigrams(bases).Of("灑")
	if plain != lm.Unseen || floored <= plain {
		t.Fatalf("灑：沒加詞的 Model %g（應為原來的詞頻）、加了詞的 %g（應有下限）", plain, floored)
	}
	// 別的詞庫另外一張。
	other := charFreqModel()
	other.PrepareCharFrequency()
	if other.charFreq == first.charFreq {
		t.Fatal("不同的詞庫不該共用")
	}
}

// 共用的清單只留弱參照：用過那張表的 Model 都放掉之後，表（連同它參照的詞庫）可以被回收，不會留在清單裡。
func TestCharFrequencyTableIsReleasedWithItsModels(t *testing.T) {
	func() {
		for range 3 {
			charFreqModel().PrepareCharFrequency()
		}
	}()
	for range 3 {
		runtime.GC()
	}
	keep := charFreqModel()
	keep.PrepareCharFrequency()
	charFreqMu.Lock()
	n := 0
	for _, w := range charTables {
		if t := w.Value(); t != nil && t != keep.charFreq {
			n++
		}
	}
	charFreqMu.Unlock()
	runtime.KeepAlive(keep)
	if n != 0 {
		t.Fatalf("放掉的 Model 的表還有 %d 張沒被回收", n)
	}
}
