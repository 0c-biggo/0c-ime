package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Nine 是九宮格各讀音的測試詞庫。
func Nine() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", 1e-2}, {"泥", "ㄋㄧˊ", 5e-3}, {"米", "ㄇㄧˇ", 4e-3}, {"買", "ㄇㄞˇ", 3e-3},
		{"咪", "ㄇㄧ", 2e-3}, {"妮", "ㄋㄧ", 1e-3}, {"奶", "ㄋㄞˇ", 1e-3},
		{"好", "ㄏㄠˇ", 5e-3}, {"你好", "ㄋㄧˇ ㄏㄠˇ", 2e-3},
		{"粉", "ㄈㄣˇ", 1e-3}, {"米粉", "ㄇㄧˇ ㄈㄣˇ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

// NineSegment 在 Nine 的詞庫加上「先／西安」等可用不同方式切字的詞。
func NineSegment() (*lexicon.Mem, *lm.Mem) {
	lex, sys := Nine()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"先", "ㄒㄧㄢ", 4e-3}, {"鮮", "ㄒㄧㄢ", 1e-3}, {"西", "ㄒㄧ", 3e-3}, {"安", "ㄢ", 2e-3}, {"西安", "ㄒㄧ ㄢ", 1e-3},
		{"市", "ㄕˋ", 2e-3}, {"西安市", "ㄒㄧ ㄢ ㄕˋ", 5e-4}, {"去", "ㄑㄩˋ", 3e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}
