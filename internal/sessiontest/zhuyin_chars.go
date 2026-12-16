package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func ZhuyinChars() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"之", "ㄓ", 4e-3}, {"支", "ㄓ", 1e-3}, {"知", "ㄓ", 8e-4}, {"前", "ㄑㄧㄢˊ", 2e-3}, {"之前", "ㄓ ㄑㄧㄢˊ", 1e-3},
		{"是", "ㄓˋ", 1e-2}, {"至", "ㄓˋ", 1e-3}, {"吃", "ㄔ", 2e-3}, {"我", "ㄨㄛˇ", 1e-2}, {"窩", "ㄨㄛˇ", 1e-4}, {"天", "ㄊㄧㄢ", 3e-3},
		{"真", "ㄓㄣ", 2e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}
