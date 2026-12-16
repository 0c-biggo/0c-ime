package fuzzyeval

import (
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func allSelect() fuzzy.Config {
	var c fuzzy.Config
	for _, p := range fuzzy.Pairs() {
		c = c.With(p, fuzzy.Select)
	}
	return c
}

func TestNoiseIsDeterministicLegalAndOnlyTouchesEligibleSyllables(t *testing.T) {
	reading := zhuyin.ParseReading("ㄓ ㄕˋ ㄅㄚˋ ㄔ ㄈㄢˋ ㄧㄥ ㄍㄞ")
	a, sa := Noise(allSelect(), reading, 1, rand.New(rand.NewSource(7)))
	b, sb := Noise(allSelect(), reading, 1, rand.New(rand.NewSource(7)))
	if !slices.Equal(a, b) || !slices.Equal(sa, sb) {
		t.Fatal("同一個種子必須得到同一份錯音")
	}
	if slices.Contains(sa, 2) || slices.Contains(sa, 4) {
		t.Errorf("沒有近音替代的音節（ㄅㄚˋ、ㄈㄢˋ）不得被換：%v", sa)
	}
	for _, at := range sa {
		if a[at] == reading[at] || !a[at].Legal() {
			t.Errorf("位置 %d：%s → %s 不是合法的近音", at, reading[at], a[at])
		}
	}
	if n, _ := Noise(allSelect(), reading, 0, rand.New(rand.NewSource(7))); !slices.Equal(n, reading) {
		t.Error("比例 0 不得改動")
	}
	if !Eligible(allSelect(), reading) || Eligible(allSelect(), zhuyin.ParseReading("ㄅㄚˋ ㄈㄢˋ")) {
		t.Error("Eligible")
	}
}

func toyRunner(t *testing.T) *Runner {
	t.Helper()
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行模糊音評測")
	}
	dir := t.TempDir()
	lex := "吃飯\tㄔ ㄈㄢˋ\t1\n飯\tㄈㄢˋ\t1\n吃\tㄔ\t1\n疵\tㄘ\t1\n知識\tㄓ ㄕˋ\t1\n資\tㄗ\t1\n是\tㄕˋ\t1\n"
	lm := "吃飯\t1e-3\n飯\t2e-3\n吃\t2e-3\n疵\t1e-6\n知識\t1e-3\n資\t1e-6\n是\t1e-6\n"
	lex += "指派\tㄓˇ ㄆㄞˋ\t1\n指\tㄓˇ\t1\n只\tㄓˇ\t1\n子\tㄗˇ\t1\n派\tㄆㄞˋ\t1\n"
	lm += "指派\t0.1\n指\t0.001\n只\t0.01\n子\t0.001\n派\t0.001\n"
	lex += "一年難近\tㄧ ㄋㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ\t1\n一言難盡\tㄧ ㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ\t1\n一言難進\tㄧ ㄧㄢˇ ㄋㄢˊ ㄐㄧㄣˋ\t1\n一言南靖\tㄧ ㄧㄢˊ ㄋㄢˊ ㄐㄧㄥˋ\t1\n"
	lm += "一年難近\t0.001\n一言難盡\t0.01\n一言難進\t0.01\n一言南靖\t0.01\n"
	for name, body := range map[string]string{"lexicon.tsv": lex, "lm.tsv": lm} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(dir, "data")
	if err := datapack.CompileTSV(dir, data); err != nil {
		t.Fatal(err)
	}
	return &Runner{Data: data}
}

func TestSingleSymbolCandidate(t *testing.T) {
	runner := toyRunner(t)
	for _, tc := range []struct{ typed, exact, near, note string }{
		{"ㄧ ㄋㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ", "一年難近", "一言難盡", "近音 ㄧ ㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ"},
		{"ㄧ ㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ", "一言難盡", "一年難近", "近音 ㄧ ㄋㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ"},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			e, err := nativeinput.OpenFuzzy("", runner.Data, fuzzy.Config{}, fuzzy.DefaultAutoPolicy(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer e.Close()
			e.Type(zhuyin.ParseReading(tc.typed))
			e.Do(proto.Request{Type: proto.Cursor, To: 0})
			choices := e.Do(proto.Request{Type: proto.Candidates, Length: 4}).Candidates
			if e.Err() != nil || choices == nil || len(choices.Items) < 2 || choices.Items[0].Text != tc.exact || choices.Items[0].Note != "" {
				t.Fatalf("原音排在近音之前 %v %+v", e.Err(), choices)
			}
			if tc.exact == "一年難近" && len(choices.Items) != 3 {
				t.Fatalf("不得換聲調或改兩個符號 %+v", choices)
			}
			for _, c := range choices.Items[1:] {
				if c.Text != tc.near || c.Note != tc.note {
					continue
				}
				e.Do(proto.Request{Type: proto.Select, Index: c.ID})
				if s := e.Do(proto.Request{Type: proto.Commit}); s.Commit != tc.near {
					t.Fatalf("提交 %+v %v", s, e.Err())
				}
				if total, err := e.Total(); err != nil || total != 0 {
					t.Fatalf("跨音手選不學習 %v %v", total, err)
				}
				return
			}
			t.Fatalf("未列出近音 %+v", choices)
		})
	}
}

// 端到端：玩具詞庫上，錯音輸入在原版本是錯的，auto 修回來；乾淨輸入兩邊都對、auto 沒有誤改；
// 僅供選字能在候選中找到目標詞。
func TestRunOnToyLexicon(t *testing.T) {
	cases := []Case{
		{Ref: "吃飯", Reading: zhuyin.ParseReading("ㄔ ㄈㄢˋ"), Words: []string{"吃飯"}},
		{Ref: "知識", Reading: zhuyin.ParseReading("ㄓ ㄕˋ"), Words: []string{"知識"}},
	}
	var auto fuzzy.Config
	for _, p := range fuzzy.Pairs() {
		auto = auto.With(p, fuzzy.Auto)
	}
	p := Params{Auto: auto, Policy: fuzzy.DefaultAutoPolicy(), Rate: 1, Seed: 3}
	runner := toyRunner(t)
	bases, err := runner.RunBase(cases, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	autos, err := runner.RunAuto(bases, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	r := Summarize(bases, autos)
	if r.Sentences != 2 || r.Noisy.Sentences != 2 {
		t.Fatalf("句數：%+v", r)
	}
	if r.Clean.Applicable != 2 || r.Clean.FalseChanges != 0 {
		t.Errorf("乾淨輸入：%+v", r.Clean)
	}
	if r.Noisy.OffExact != 0 || r.Noisy.AutoExact != 2 || r.Noisy.Fixed != 2 || r.Noisy.Harmed != 0 {
		t.Errorf("錯音輸入：%+v", r.Noisy)
	}
	if r.Noisy.RepairRate != 1 || r.Noisy.Precision != 1 || r.Noisy.AutoCER != 0 || r.Noisy.OffCER == 0 {
		t.Errorf("比率：%+v", r.Noisy)
	}
	if r.Recall.Words != 2 || r.Recall.Any != 1 || r.Recall.AtPage1 != 1 {
		t.Errorf("候選可達：%+v", r.Recall)
	}
}

// 門檻拉到不可能達到時，auto 什麼都不改，等同原版本：誤改與修復都是零。
func TestRunWithAnImpossibleThresholdChangesNothing(t *testing.T) {
	cases := []Case{{Ref: "吃飯", Reading: zhuyin.ParseReading("ㄔ ㄈㄢˋ"), Words: []string{"吃飯"}}}
	p := Params{Auto: fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Auto), Policy: fuzzy.AutoPolicy{Margin: 1e9}, Rate: 1, Seed: 1}
	runner := toyRunner(t)
	bases, err := runner.RunBase(cases, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	autos, err := runner.RunAuto(bases, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	r := Summarize(bases, autos)
	if r.Noisy.Fixed != 0 || r.Noisy.Changed != 0 || r.Clean.FalseChanges != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestZeroMarginAndNearOrder(t *testing.T) {
	runner := toyRunner(t)
	cfg := fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Auto).With(fuzzy.ZZh, fuzzy.Auto)
	p := Params{Auto: cfg, Rate: 1, Seed: 1}
	cases := []Case{{Ref: "吃飯", Reading: zhuyin.ParseReading("ㄔ ㄈㄢˋ"), Words: []string{"吃飯"}},
		{Ref: "只派", Reading: zhuyin.ParseReading("ㄓˇ ㄆㄞˋ"), Words: []string{"只", "派"}}}
	base, err := runner.RunBase(cases, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	// 換音後才能組成的「指派」不該替「指」加分。
	if got := base[1].WordRank; len(got) != 1 || got[0].Rank != 2 || !got[0].Near {
		t.Fatalf("近音候選 %+v", got)
	}
	auto, err := runner.RunAuto(base, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(auto[0].NoisyWhy) != 1 || !strings.Contains(auto[0].NoisyWhy[0], "門檻 0.0") {
		t.Fatalf("零門檻修正 %v", auto[0].NoisyWhy)
	}
}
