package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Merge 是合併弧（merge.go）的測試詞庫：你好、好、奧、愛好……
func Merge() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", 1e-2}, {"好", "ㄏㄠˇ", 5e-3}, {"你好", "ㄋㄧˇ ㄏㄠˇ", 2e-3},
		{"奧", "ㄠˋ", 1e-4}, {"懊悔", "ㄠˋ ㄏㄨㄟˇ", 1e-5}, {"會", "ㄏㄨㄟˋ", 2e-3},
		{"愛", "ㄞˋ", 3e-3}, {"愛好", "ㄞˋ ㄏㄠˋ", 1e-3}, {"嗨", "ㄏㄞ", 1e-4},
		{"話", "ㄏㄨㄚˋ", 2e-3}, {"電話", "ㄉㄧㄢˋ ㄏㄨㄚˋ", 2e-3}, {"電", "ㄉㄧㄢˋ", 3e-3},
		{"蝦", "ㄒㄧㄚ", 5e-4}, {"哈", "ㄏㄚ", 2e-3}, {"物", "ㄨˋ", 2e-3},
		{"後衛", "ㄏㄡˋ ㄨㄟˋ", 1e-3}, {"為", "ㄨㄟˋ", 1e-5}, {"做", "ㄗㄨㄛˋ", 3e-3}, {"作", "ㄗㄨㄛˋ", 1e-3}, {"喔", "ㄛ", 1e-4},
		{"向", "ㄒㄧㄤˋ", 3e-3}, {"日", "ㄖˋ", 1e-3}, {"樣", "ㄧㄤˋ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}
