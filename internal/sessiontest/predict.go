package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func Predict() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"你好", "ㄋㄧˇ ㄏㄠˇ", 1e-3}, {"嗎", "ㄇㄚ˙", 1e-3}, {"啊", "ㄚ˙", 5e-4}, {"呢", "ㄋㄜ˙", 4e-4},
		{"朋友", "ㄆㄥˊ ㄧㄡˇ", 2e-4}, {"們", "ㄇㄣ˙", 1e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	sys.SetBi("你好", "嗎", 0.3)
	sys.SetBi("你好", "啊", 0.1)
	sys.SetBi("你好", "朋友", 0.05)
	sys.SetUni("ㄅ", lm.Unseen)
	sys.SetBi("你好", "ㄅ", 0.5) // not a word of Han characters: never offered
	sys.SetBi("朋友", "們", 0.4)
	return lex, sys
}
