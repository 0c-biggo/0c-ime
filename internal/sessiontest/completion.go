package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Completion 是手機補全的測試詞庫：「一路順風」打到第三個音節就該補，
// 「你」在前面讓補全從句中開始。
func Completion() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", 1e-2}, {"一", "ㄧ", 1e-2}, {"路", "ㄌㄨˋ", 1e-3}, {"順", "ㄕㄨㄣˋ", 1e-3}, {"風", "ㄈㄥ", 1e-3},
		{"一路", "ㄧˊ ㄌㄨˋ", 1e-4}, {"一路順風", "ㄧˊ ㄌㄨˋ ㄕㄨㄣˋ ㄈㄥ", 2e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}
