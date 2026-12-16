package session

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/fuzzy"
)

func autoConfig(pairs ...fuzzy.Pair) fuzzy.Config {
	var c fuzzy.Config
	for _, p := range pairs {
		c = c.With(p, fuzzy.Auto)
	}
	return c
}

func autoSession(cfg fuzzy.Config, typed string, extra ...word) *Session {
	s := fuzzySession(cfg, append(fillers(typed), extra...)...)
	s.Opt.PrefixAware = false
	return s
}

// 改的只有那一處：區塊外保留原音路徑的詞，不因整段重新解碼而換掉不相干的同音詞。
func TestAutoSpliceKeepsTheBaseOutsideTheBlock(t *testing.T) {
	if !neuralTouched([]decode.Seg{{Word: "a", Start: 0, End: 1}}, []decode.Seg{{Word: "b", Start: 0, End: 1}}, autoBlock{0, 1}) ||
		neuralTouched([]decode.Seg{{Word: "a", Start: 0, End: 1}}, []decode.Seg{{Word: "a", Start: 0, End: 1}}, autoBlock{0, 1}) ||
		neuralTouched([]decode.Seg{{Word: "a", Start: 0, End: 1}}, nil, autoBlock{0, 1}) {
		t.Error("neuralTouched")
	}
	seg := func(w string, a, b int, m string) decode.Seg {
		return decode.Seg{Word: w, Start: a, End: b, Matched: m}
	}
	base := []decode.Seg{seg("油氣", 0, 2, ""), seg("成", 2, 3, ""), seg("琫", 3, 4, "")}
	final := []decode.Seg{seg("遊憩", 0, 2, ""), seg("成本", 2, 4, "ㄔㄥˊ ㄅㄣˇ")}
	got, ok := splice(base, final, []autoBlock{{2, 4}})
	if !ok || len(got) != 2 || got[0].Word != "油氣" || got[1].Word != "成本" {
		t.Fatalf("splice = %+v %v", got, ok)
	}
	// final 的詞跨過區塊邊界：拒絕，不拼出不連貫的路徑。
	if _, ok := splice(base, []decode.Seg{seg("遊憩成", 0, 3, ""), seg("本", 3, 4, "ㄅㄣˇ")}, []autoBlock{{2, 4}}); ok {
		t.Error("final 的詞跨過區塊邊界時應拒絕")
	}
	// 區塊沒有被 final 鋪滿：拒絕。
	if _, ok := splice(base, []decode.Seg{seg("遊憩", 0, 2, ""), seg("成", 2, 3, "")}, []autoBlock{{2, 4}}); ok {
		t.Error("區塊未鋪滿時應拒絕")
	}
}

// F35：規則、模式與門檻都在簽章裡；換設定後下一次重新解碼就採用新設定，不沿用舊決策。
func TestFuzzyAutoSignatureCoversPolicy(t *testing.T) {
	off := autoSession(fuzzy.Config{}, "ㄘ ㄈㄢˋ")
	if sig := off.signature(); strings.Contains(sig, "fuzzy:") {
		t.Fatalf("關閉時簽章不得含模糊音欄位：%q", sig)
	}

	const typed = "ㄘ ㄈㄢˋ"
	s := autoSession(autoConfig(fuzzy.CCh), typed)
	if fzType(s, typed).Text() != "吃飯" {
		t.Fatal("前提：先自動改成吃飯")
	}
	sig := s.signature()
	s.Opt.FuzzyAuto.Margin = 1e6
	if s.signature() == sig {
		t.Fatal("門檻不在簽章裡，換門檻會沿用舊決策")
	}
	s.refresh()
	if got := s.snapshot().Text(); got == "吃飯" {
		t.Fatalf("換成不可能達到的門檻後仍顯示 %q", got)
	}
	s.Fuzzy = fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Select)
	if strings.Contains(s.signature(), "fuzzy:") {
		t.Fatal("沒有 auto 配對時簽章不得含模糊音欄位")
	}
}
