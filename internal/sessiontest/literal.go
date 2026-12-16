package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

type literalWord struct {
	w, r string
	p    float64
}

func LiteralSyllables() (*lexicon.Mem, *lm.Mem) { return literalWords() }
func literalWords(extra ...literalWord) (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range append([]literalWord{
		{"我", "ㄨㄛˇ", 1e-2}, {"想", "ㄒㄧㄤˇ", 3e-3}, {"吃", "ㄔ", 2e-3}, {"欠", "ㄑㄧㄢˋ", 1e-3}, {"喔", "ㄛ", 1e-3},
	}, extra...) {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}
func PrefixOnly() (*lexicon.Mem, *lm.Mem) {
	return literalWords(
		literalWord{"你", "ㄋㄧˇ", 5e-3}, literalWord{"欸", "ㄟˋ", 1e-4}, literalWord{"工口", "ㄟ ㄌㄨㄛˊ", 1e-5},
		literalWord{"子", "ㄗˇ", 1e-3}, literalWord{"妮子", "ㄋㄧ ㄗ˙", 1e-5}, literalWord{"妮維雅", "ㄋㄧ ㄨㄟˊ ㄧㄚˇ", 1e-5},
		literalWord{"維", "ㄨㄟˊ", 1e-4},
	)
}

func SingleSymbol() (*lexicon.Mem, *lm.Mem) {
	return literalWords(
		literalWord{"你", "ㄋㄧˇ", 5e-3}, literalWord{"在", "ㄗㄞˋ", 5e-3}, literalWord{"哪裡", "ㄋㄚˇ ㄌㄧˇ", 1e-3}, literalWord{"倆", "ㄌㄧㄚˇ", 1e-4},
	)
}
