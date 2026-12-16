package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// ReadingHabit 用 #218 回報時的分差：的／這個後面系統偏好「城市」（bigram 差二十倍），
// 改 是「改成」的前綴，「大」後面「城市」的系統優勢遠超過習慣分數。
func ReadingHabit() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"程式", "ㄔㄥˊ ㄕˋ", 1e-4}, {"城市", "ㄔㄥˊ ㄕˋ", 1.2e-4}, {"成", "ㄔㄥˊ", 3e-4}, {"是", "ㄕˋ", 1e-2}, {"市", "ㄕˋ", 1e-4}, {"式", "ㄕˋ", 1e-5},
		{"的", "ㄉㄜ˙", 3e-2}, {"這", "ㄓㄜˋ", 1e-3}, {"個", "ㄍㄜ˙", 1e-3}, {"這個", "ㄓㄜˋ ㄍㄜ˙", 1e-3}, {"大", "ㄉㄚˋ", 2e-3},
		{"改", "ㄍㄞˇ", 2e-4}, {"改成", "ㄍㄞˇ ㄔㄥˊ", 2e-2}, {"用", "ㄩㄥˋ", 1e-3}, {"寫", "ㄒㄧㄝˇ", 5e-4},
		{"過", "ㄍㄨㄛˋ", 1e-3}, {"過程", "ㄍㄨㄛˋ ㄔㄥˊ", 3e-4}, {"看", "ㄎㄢˋ", 1e-3}, {"跑", "ㄆㄠˇ", 1e-3}, {"新", "ㄒㄧㄣ", 1e-3}, {"修", "ㄒㄧㄡ", 1e-3}, {"嗎", "ㄇㄚˇ", 1e-3}, {"碼", "ㄇㄚˇ", 1e-5}, {"程式碼", "ㄔㄥˊ ㄕˋ ㄇㄚˇ", 1e-5},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	sys.SetBi("的", "城市", 1.1e-3)
	sys.SetBi("的", "程式", 5.3e-5)
	sys.SetBi("這個", "城市", 1e-3)
	sys.SetBi("這個", "程式", 1e-4)
	sys.SetBi("大", "城市", .02)
	sys.SetBi("新", "城市", 2e-3)
	sys.SetBi("修", "程式", .05)
	sys.SetBi("程式", "嗎", .02)
	sys.SetBi("過", "程式", 1e-5)
	sys.SetBi("過程", "是", .02)
	sys.SetBi("改成", "是", .5)
	sys.SetBi("改", "程式", 1e-3)
	return lex, sys
}
