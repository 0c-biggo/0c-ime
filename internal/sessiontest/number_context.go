package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

var NumberLefts = []string{"一", "兩", "三", "五", "八", "十", "二十", "百", "幾"}

// NumberContext 模擬真實資料包的情況：句首時量詞的常用同音字（為、原、各、越、典）比較常見，
// 只有接在中文數詞後面（bigram）量詞才勝出。資料包沒有阿拉伯數字，所以這些 bigram 都以中文數詞為前詞。
// 也收了「單位」「八個」「之後」，確認只用數字鍵拼成的一聲字（#162）與數字語境互不影響。
func NumberContext() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"有", "ㄧㄡˇ", 5e-3}, {"很", "ㄏㄣˇ", 3e-3}, {"好", "ㄏㄠˇ", 3e-3}, {"很好", "ㄏㄣˇ ㄏㄠˇ", 1e-3},
		{"為", "ㄨㄟˋ", 2e-3}, {"位", "ㄨㄟˋ", 3e-4},
		{"原", "ㄩㄢˊ", 1e-3}, {"元", "ㄩㄢˊ", 3e-4},
		{"各", "ㄍㄜˋ", 2e-3}, {"個", "ㄍㄜˋ", 3e-4},
		{"越", "ㄩㄝˋ", 2e-3}, {"月", "ㄩㄝˋ", 3e-4},
		{"典", "ㄉㄧㄢˇ", 2e-3}, {"點", "ㄉㄧㄢˇ", 3e-4},
		{"黏", "ㄋㄧㄢˊ", 2e-3}, {"年", "ㄋㄧㄢˊ", 3e-4},
		{"單", "ㄉㄢ", 2e-4}, {"單位", "ㄉㄢ ㄨㄟˋ", 3e-4},
		{"八", "ㄅㄚ", 5e-4}, {"八個", "ㄅㄚ ㄍㄜˋ", 4e-5},
		{"之", "ㄓ", 1e-3}, {"後", "ㄏㄡˋ", 1e-3}, {"之後", "ㄓ ㄏㄡˋ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	for _, left := range NumberLefts {
		// 編譯資料包時詞對的兩端都要有單詞記錄，保留未見詞的機率。
		sys.SetUni(left, sys.Uni(left))
		for _, w := range []string{"位", "元", "個", "月", "點", "年"} {
			sys.SetBi(left, w, 0.05)
		}
	}
	return lex, sys
}

// 中英混打：句首或英文後面的字面數字（含後面一個空白）接量詞時，量詞以數字當左語境解碼，
// 不再是句首最常見的同音字（「15 為」「15 原」「12 各」）。#162 起只用數字鍵拼得成一聲字的 20、18 接空白是中文，
// 這裡用拼不成音節的 15、12（ㄅㄓ、ㄅㄉ）。
