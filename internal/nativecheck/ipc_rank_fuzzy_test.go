//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func fuzzyRank(t *testing.T, m rankModel, typed string, extra ...fzWord) *sessionBox {
	t.Helper()
	return modelBox(t, func() (*lexicon.Mem, *lm.Mem) {
		return sessiontest.FuzzyLexicon(append(sessiontest.FuzzyFillers(typed), extra...)...)
	}, 0, m)
}

func TestFuzzyNoteFormat(t *testing.T) {
	s := fuzzySession(t, allPairs())
	fzType(s, "ㄗ ㄕˋ")
	items := fzList(s, 0, 1)
	if exact, ok := fzFind(items, "資"); !ok || exact.Note != "" {
		t.Fatalf("原音附註 %v", items)
	}
	if near, ok := fzFind(items, "知"); !ok || near.Note != "近音 ㄓ" {
		t.Fatalf("近音附註 %v", items)
	}
	s.send(proto.Request{Type: proto.Close})
	items = fzList(s, 0, 2)
	if near, ok := fzFind(items, "知識"); !ok || near.Note != "近音 ㄓ ㄕˋ" {
		t.Fatalf("多音節附註 %v", items)
	}
}

// 檢查模型實際接收的讀音與文字。序列模型拒收標成 Correction 的分段。
func checkExactRank(t *testing.T, s *sessionBox, bases []string, tones []int, forbidden string) {
	t.Helper()
	packets := rankPackets(s)
	if len(packets) == 0 {
		t.Fatal("原音候選應送模型")
	}
	for _, r := range packets {
		if !slices.Equal(r.bases, bases) || !slices.Equal(r.tones, tones) {
			t.Fatalf("模型收到不同的讀音 %q %v", r.bases, r.tones)
		}
		for _, c := range r.texts {
			if strings.ContainsAny(c, forbidden) {
				t.Fatalf("近音候選 %q 不得送進模型", c)
			}
		}
	}
}

func TestFuzzyNeverReachesTheNeuralScorer(t *testing.T) {
	s := fuzzyRank(t, rankModel{FuzzySelect: 15}, "ㄗ ㄕˋ ㄅㄚˋ")
	fzType(s, "ㄗ ㄕˋ")
	checkExactRank(t, s, []string{"ㄗ", "ㄕ"}, []int{1, 4}, "知之")
	fzSelect(t, s, 0, 2, "知識")
	calls := len(rankPackets(s))
	if snap := s.reading("ㄅㄚˋ"); snap.Text() != "知識爸" || len(rankPackets(s)) != calls {
		t.Fatalf("鎖定後不得有模型回呼改寫：%q，評分器呼叫 %d → %d", snap.Text(), calls, len(rankPackets(s)))
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "知識爸" {
		t.Fatalf("提交 %q", got)
	}
}

func TestFuzzyNearOnlySyllableTextIsReranked(t *testing.T) {
	s := fuzzyRank(t, rankModel{FuzzySelect: 1 << fuzzy.SSh, Bonus: map[string]float64{"她": 1000}}, "", fzWord{"送", "ㄙㄨㄥˋ", 1e-3}, fzWord{"給", "ㄍㄟˇ", 1e-3}, fzWord{"他", "ㄊㄚ", 1e-3}, fzWord{"她", "ㄊㄚ", 1e-4})
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	confirmedRank(t, s, "ㄨㄛˇ")
	snap := fzType(s, "ㄕㄨㄥˋ ㄍㄟˇ ㄊㄚ")
	if snap.Text() != "ㄕㄨㄥˋ給她" || snap.Suggestion != "" {
		t.Fatalf("保底文字應採用模型的選擇、不留提示：%q 提示 %q", snap.Text(), snap.Suggestion)
	}
	if r := lastRank(s); r.context != "" || !slices.Equal(r.bases, []string{"ㄍㄟ", "ㄊㄚ"}) {
		t.Fatalf("原樣注音之後的段落不得帶文件前文：%q %q", r.context, r.bases)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "ㄕㄨㄥˋ給她" {
		t.Fatalf("提交 %q", got)
	}
	if st := s.learning(); st.Uni["給"] != 0 || st.Uni["她"] != 0 || st.Bi["給\t她"] != 0 {
		t.Fatalf("保底文字不應學習：%+v", st)
	}
}

func TestFuzzyAutoKeepsAnExactChoiceTheContextSupports(t *testing.T) {
	for _, zero := range []bool{false, true} {
		m := rankModel{FuzzyAuto: 1 << fuzzy.EnEng, NoScorer: true}
		if zero {
			m.AutoPolicy = &fuzzy.AutoPolicy{}
		}
		s := fuzzyRank(t, m, "ㄧㄣ", fzWord{"嬴", "ㄧㄥ", 1e-2})
		if got := fzType(s, "ㄧㄣ").Text(); (got == "嬴") != zero {
			t.Fatalf("門檻歸零 %v，顯示 %q", zero, got)
		}
	}
}

func TestFuzzyAutoNeverReachesTheNeuralScorer(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := fuzzyRank(t, rankModel{FuzzyAuto: 1 << fuzzy.CCh}, typed)
	if got := fzType(s, typed).Text(); got != "吃飯" {
		t.Fatalf("顯示 %q", got)
	}
	checkExactRank(t, s, []string{"ㄘ", "ㄈㄢ"}, []int{1, 4}, "吃")
}

func TestFuzzyAutoKeepsTheNeuralChoiceOutsideTheBlockItChanges(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ ㄅㄚˋ"
	tail := string(rune(0x6000 + 2))
	s := fuzzyRank(t, rankModel{FuzzyAuto: 1 << fuzzy.CCh, Bonus: map[string]float64{tail: 100}}, typed)
	if got := fzType(s, typed).Text(); got != "吃飯"+tail {
		t.Fatalf("自動修正不應換掉模型選過的結尾 %q", got)
	}
}

func TestFuzzyAutoNeuralExtraOnlyAppliesWhereNeuralChanged(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	for _, c := range []struct {
		extra           float64
		scorer, correct bool
	}{{0, true, true}, {1e6, true, false}, {1e6, false, true}} {
		policy := fuzzy.DefaultAutoPolicy()
		policy.NeuralExtra = c.extra
		s := fuzzyRank(t, rankModel{FuzzyAuto: 1 << fuzzy.CCh, AutoPolicy: &policy, PreferSecond: true, NoScorer: !c.scorer}, typed)
		if got := fzType(s, typed).Text(); (got == "吃飯") != c.correct {
			t.Errorf("NeuralExtra=%g，有模型 %v：顯示 %q", c.extra, c.scorer, got)
		}
	}
}

func TestFuzzyAutoLeavesAnExistingCorrectionAlone(t *testing.T) {
	const typed = "ㄧㄣ ㄍㄞ"
	lex, sys := sessiontest.FuzzyLexicon(sessiontest.FuzzyFillers(typed)...)
	lex.Add(lexicon.Entry{Surface: "應該", Reading: zhuyin.ParseReading(typed), PRW: 1, Correction: true})
	opts := nativeinput.Options{Replay: true, Layout: "standard"}
	opts.SetFuzzy(autoConfig(fuzzy.EnEng))
	in, err := nativeinput.Open("", mixedData(t, lex, sys, nil), "", opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := in.Close(); err != nil {
			t.Error(err)
		}
	})
	s := changeSession{t, in}
	var got proto.Snapshot
	for _, k := range standardKeys(typed)[1:] {
		got = s.send(proto.Request{Type: proto.Key, Key: string(k)})
	}
	if got.Text() != "應該" || len(s.changes()) != 0 {
		t.Fatalf("既有修正不得標成近音：%q %+v", got.Text(), s.changes())
	}
}

func TestFuzzyAutoDoesNotDependOnTheScorer(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := fuzzyRank(t, rankModel{FuzzyAuto: 1 << fuzzy.CCh, Failure: "error"}, typed)
	if got := fzType(s, typed).Text(); got != "吃飯" || len(rankPackets(s)) == 0 {
		t.Fatalf("評分器失敗時顯示 %q", got)
	}
}

func TestFuzzyAutoAddsNoWorkWithoutCandidates(t *testing.T) {
	s := changeBox(t, autoConfig(fuzzy.CCh), "ㄅㄚˋ")
	if got := s.changes(); len(got) != 0 {
		t.Fatalf("沒有可換音的音節，不應有自動修正：%+v", got)
	}
}
