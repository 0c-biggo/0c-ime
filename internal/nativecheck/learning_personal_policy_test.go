//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #358：英文學習判斷疑似錯字的常用詞門檻，格式 2 為 39，舊字典為 50。
func TestEnglishCommonPriorFollowsTheDictionaryScale(t *testing.T) {
	p := newLearningProbe(t)
	type check struct {
		dict, query int
		want        bool
	}
	var checks []check
	add := func(d *english.Dictionary, want bool) {
		dict := p.dictionary(d)
		q := p.add("query\t0,0,1\trecieve")
		checks = append(checks, check{dict, q, want})
	}
	for _, weight := range []float64{38, 39, 45, 49, 50} {
		ranked, err := english.NewRanked([]english.Entry{{Text: "receive", Weight: weight}})
		if err != nil {
			t.Fatal(err)
		}
		add(ranked, weight >= 39)
		add(english.New([]english.Word{{Text: "receive", Weight: weight}}), weight >= 50)
	}
	p.run()
	for _, c := range checks {
		p.want(c.dict, "1")
		prefix := "0,0|"
		if c.want {
			prefix = "0,1|"
		}
		if !strings.HasPrefix(p.replies[c.query], prefix) {
			t.Fatalf("第 %d 步疑似錯字應為 %v：%q", c.query, c.want, p.replies[c.query])
		}
	}
}

// 先手選「麻婆豆腐」，再只保留更正資料。兩個詞同分，若證據也套到更長的詞，
// 或換左鄰仍套用，補全信心就不會是預期值。
func TestScopedUsageDoesNotPromoteOtherWordsOrContexts(t *testing.T) {
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for _, e := range [][2]string{{"麻婆豆腐", "ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ"}, {"麻婆豆腐店", "ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ ㄉㄧㄢˋ"}, {"是", "ㄕˋ"}} {
		entries = append(entries, lexicon.Entry{Surface: e[0], Reading: zhuyin.ParseReading(e[1]), PRW: 1})
		sys.SetUni(e[0], 1e-4)
	}
	p := learningPack(t, entries, sys)
	p.day(100)
	p.submit("", "麻婆豆腐", learnManual)
	saved := p.snapshot()
	p.run()
	st := p.store(saved)
	delete(st, "EvidenceByWord")
	delete(st, "EvidenceByContext")
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	p = &learningProbe{t: t, dir: p.dir}
	p.load(string(data), 0)
	chosen := p.add("personal_probe\tcompletion\t\tㄇㄚˊ ㄆㄛˊ")
	other := p.add("personal_probe\tcompletion\t是\tㄕˋ ㄇㄚˊ ㄆㄛˊ")
	p.day(130)
	later := p.add("personal_probe\tcompletion\t\tㄇㄚˊ ㄆㄛˊ")
	p.run()
	confidence := func(i int) float64 {
		t.Helper()
		word, value, ok := strings.Cut(p.replies[i], "\t")
		f, err := strconv.ParseFloat(value, 64)
		if !ok || err != nil || i != other && word != "麻婆豆腐" {
			t.Fatalf("補全結果 %q", p.replies[i])
		}
		return f
	}
	if a, b, c := confidence(chosen), confidence(other), confidence(later); !(a > c && c > .5 && b == .5) {
		t.Fatalf("更正信心應只提高原詞並隨時間衰減：當下 %g，換左鄰 %g，30 天後 %g", a, b, c)
	}

	p = newCorrectionProbe(t)
	p.pickBefore("在", "海")
	alone := p.personalChoice("在", "ㄗㄞˋ")
	matched := p.personalChoice("在", zaiHai)
	p.run()
	if p.numbers(alone, 2)[1] != 0 || p.numbers(matched, 2)[1] <= 0 {
		t.Fatal("右鄰限定的更正只應在相符的右鄰生效")
	}
}

// 用不同的句首、前文提交次數，檢查各自除以對應分母後才混合，句中的詞對不受影響。
func TestDocumentMixturePreservesPersonalMassAndInteriorPairs(t *testing.T) {
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for _, e := range [][2]string{{"風", "ㄈㄥ"}, {"景", "ㄐㄧㄥˇ"}, {"井", "ㄐㄧㄥˇ"}} {
		entries = append(entries, lexicon.Entry{Surface: e[0], Reading: zhuyin.ParseReading(e[1]), PRW: 1})
		sys.SetUni(e[0], .01)
	}
	sys.SetUni("景", .001)
	sys.SetBi("風", "景", .9)
	p := learningPack(t, entries, sys)
	p.day(100)
	for range 10 {
		p.submit("", "井", learnManual)
	}
	for range 3 {
		p.submit("風", "景", learnManual)
	}
	before := p.snapshot()
	a := p.documentTerms("風", "井")
	b := p.documentTerms("風", "景")
	p.day(130)
	aged := p.documentTerms("風", "景")
	p.run()
	p.checkDocumentTerms(a, b, aged)
	if n, m := p.numbers(b, 20), p.numbers(aged, 20); n[14] <= m[14] || m[14] <= 0 {
		t.Fatalf("前文的使用證據未衰減：%g → %g", n[14], m[14])
	}
	if len(tableOf(p.store(before), "Ctx")) != 2 {
		t.Fatal("測試前提：須有兩種前詞的計數")
	}
}

func (p *learningProbe) documentTerms(left, word string) int {
	return p.add(fmt.Sprintf("personal_probe\tdocument\t%d\t%s", p.entry(word), left))
}

func (p *learningProbe) checkDocumentTerms(ids ...int) {
	p.t.Helper()
	for _, i := range ids {
		n := p.numbers(i, 20)
		for j := range 5 {
			if want := .9*n[j] + .1*n[5+j]; math.Abs(n[10+j]-want) > 1e-15 || n[15+j] != n[5+j] {
				p.t.Fatalf("%s 第 %d 欄前文混合或句中詞對錯誤：%v", p.commands[i], j, n)
			}
		}
	}
}

// 查整詞時仍看全部計數，查次要讀音時只用該音的計數。兩種查詢都應保留前文混合。
func TestDocumentMixtureKeepsReadingSpecificCounts(t *testing.T) {
	p := newReadingProbe(t)
	p.submit("", "得\tㄉㄜˊ", learnPassive)
	p.submit("跑", "得\tㄉㄜ˙", learnPassive)
	plain := p.documentTerms("跑", "得\tㄉㄜˊ")
	minor := p.documentTerms("跑", "得\tㄉㄜ˙")
	p.run()
	p.checkDocumentTerms(plain, minor)
	a, b := p.numbers(plain, 20), p.numbers(minor, 20)
	if a[10] != b[10] || a[11] >= a[10] || b[11] >= b[10] || a[11] == b[11] {
		t.Fatalf("整詞機率應相同，兩個讀音各自計分：%v %v", a, b)
	}
}

// 同一段手選被「我知識」包住。精確讀音須記下手選，跨音手選則不記。
func TestFuzzyEnclosedSelectionIsNotLearned(t *testing.T) {
	sys := lm.NewMem()
	var entries []lexicon.Entry
	for _, w := range [][2]string{{"我", "ㄨㄛˇ"}, {"知", "ㄓ"}, {"資", "ㄗ"}, {"是", "ㄕˋ"}, {"識", "ㄕˋ"}, {"知識", "ㄓ ㄕˋ"}, {"我知識", "ㄨㄛˇ ㄓ ㄕˋ"}} {
		entries = append(entries, lexicon.Entry{Surface: w[0], Reading: zhuyin.ParseReading(w[1]), PRW: 1})
		sys.SetUni(w[0], 1e-4)
	}
	p := learningPack(t, entries, sys)
	query := func(y string) int {
		return p.add("personal_probe\tenclosed\t" + standardKeys(y)[1:] + "\t知識")
	}
	near := query("ㄨㄛˇ ㄗ ㄕˋ")
	fuzzy := p.snapshot()
	exact := query("ㄨㄛˇ ㄓ ㄕˋ")
	selected := p.snapshot()
	p.run()
	p.want(near, "1\t1\t我知識")
	p.want(exact, "1\t0\t我知識")
	for _, key := range []string{"Readings", "Corrections"} {
		if len(tableOf(p.store(fuzzy), key)) != 0 || len(tableOf(p.store(selected), key)) == 0 {
			t.Fatalf("跨音手選不記、精確手選須記錄 %s：%s / %s", key, p.replies[fuzzy], p.replies[selected])
		}
	}
}

// 次要讀音沒有自己的計數。數字後與單打省調時，查整詞應包含既有的學習，
// 查次要讀音時不能挪用這些計數。兩種查法的系統先驗必須相同。
func TestScorerWrappersKeepMinorReadingIsolated(t *testing.T) {
	p := newReadingProbe(t)
	p.submit("", "喔\tㄛ", learnPassive)
	step := p.add(fmt.Sprintf("personal_probe\twrappers\t%d", p.entry("喔\tㄨㄛˋ")))
	p.run()
	values := p.numbers(step, 8)
	for i, kind := range []string{"數字後", "單音節"} {
		n := values[i*4 : i*4+4]
		if n[0] <= n[1] || n[1] > n[2] || n[2] <= 0 || n[2] != n[3] {
			t.Errorf("%s 整詞、次要讀音與先驗不符：%v", kind, n)
		}
	}
}

// 已有確認的前文時，無效權重與標點邊界都必須停用前文，不能沿用上一筆設定。
func TestDocumentScorerBypassKeepsStore(t *testing.T) {
	p := newLearningProbe(t)
	p.submit("", "親子", learnManual)
	before := p.snapshot()
	weights := p.add("personal_probe\tdocument_weights\t親子")
	after := p.snapshot()
	p.run()
	p.want(weights, "0\t0\t0\t0\t0\t1\t0")
	if p.replies[before] != p.replies[after] {
		t.Fatal("前文設定改動了個人資料")
	}
}
