package sessiontest

import (
	"slices"
	"strings"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// FuzzyWord 描述模糊音測試中的詞面、詞庫讀音與 unigram 機率。
type FuzzyWord = struct {
	Surface, Reading string
	Probability      float64
}

// 每個目標詞都以詞庫的正常讀音列出（issue #45 的規格：缺詞另算詞庫缺口，不算規則失效）。
var fuzzyWords = []FuzzyWord{
	{"知識", "ㄓ ㄕˋ", 1e-3}, {"知", "ㄓ", 2e-3}, {"是", "ㄕˋ", 5e-3}, {"資", "ㄗ", 1e-3},
	{"之後", "ㄓ ㄏㄡˋ", 1e-3}, {"後", "ㄏㄡˋ", 3e-3},
	{"子女", "ㄗˇ ㄋㄩˇ", 1e-3}, {"自己", "ㄗˋ ㄐㄧˇ", 1e-3}, {"己", "ㄐㄧˇ", 1e-3},
	{"吃飯", "ㄔ ㄈㄢˋ", 1e-3}, {"吃", "ㄔ", 2e-3}, {"飯", "ㄈㄢˋ", 2e-3}, {"出門", "ㄔㄨ ㄇㄣˊ", 1e-3},
	{"材料", "ㄘㄞˊ ㄌㄧㄠˋ", 1e-3}, {"草莓", "ㄘㄠˇ ㄇㄟˊ", 1e-3},
	{"生活", "ㄕㄥ ㄏㄨㄛˊ", 1e-3}, {"身體", "ㄕㄣ ㄊㄧˇ", 1e-3},
	{"三天", "ㄙㄢ ㄊㄧㄢ", 1e-3}, {"送信", "ㄙㄨㄥˋ ㄒㄧㄣˋ", 1e-3},
	{"朋友", "ㄆㄥˊ ㄧㄡˇ", 1e-3}, {"因為", "ㄧㄣ ㄨㄟˋ", 2e-3}, {"因", "ㄧㄣ", 8e-4}, {"應", "ㄧㄥ", 4e-4},
	{"應該", "ㄧㄥ ㄍㄞ", 2e-3}, {"本來", "ㄅㄣˇ ㄌㄞˊ", 1e-3},
	{"星星", "ㄒㄧㄥ ㄒㄧㄥ", 1e-3}, {"長城", "ㄔㄤˊ ㄔㄥˊ", 1e-3}, {"聲音", "ㄕㄥ ㄧㄣ", 1e-3},
	{"我", "ㄨㄛˇ", 1e-2}, {"爸", "ㄅㄚˋ", 1e-3},
}

func FuzzyLexicon(extra ...FuzzyWord) (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range append(slices.Clone(fuzzyWords), extra...) {
		lex.Add(lexicon.Entry{Surface: e.Surface, Reading: zhuyin.ParseReading(e.Reading), PRW: 1})
		sys.SetUni(e.Surface, e.Probability)
	}
	return lex, sys
}

// FuzzyFillers 為輸入的每個合法音節補一個專屬單字：真實詞庫每個合法音節都有字，沒有字的音節會被輸入端
// 當成按錯鍵還原（見 symbol）。不在音節表的音節不補——那正是「只能靠近音成詞」的情形。
func FuzzyFillers(typed string) []FuzzyWord {
	var out []FuzzyWord
	for i, y := range strings.Fields(typed) {
		if zhuyin.Syllable(y).Legal() {
			out = append(out, FuzzyWord{string(rune(0x6000 + i)), y, 1e-6})
		}
	}
	return out
}

const TypoReading = "ㄧ ㄋㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ"
const IdiomReading = "ㄧ ㄧㄢˊ ㄋㄢˊ ㄐㄧㄣˋ"

// SplitTypo 組出「一年難盡」，另收錄差一個注音符號的「一言難盡」。
func SplitTypo(prob float64) (*lexicon.Mem, *lm.Mem) {
	words := append(FuzzyFillers(TypoReading),
		FuzzyWord{"一年", "ㄧ ㄋㄧㄢˊ", .01}, FuzzyWord{"難盡", "ㄋㄢˊ ㄐㄧㄣˋ", .01},
		FuzzyWord{"一言難盡", IdiomReading, prob})
	for _, ch := range "盡近進禁僅勁儘晉燼浸靳噤" {
		words = append(words, FuzzyWord{string(ch), "ㄐㄧㄣˋ", .001})
	}
	lex, sys := FuzzyLexicon(words...)
	sys.SetUni("我", .1)
	return lex, sys
}
