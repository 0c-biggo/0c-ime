//go:build nativecheck || nativegolden

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func rankReplay(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{lm.BOS: .01}
	add := func(word, y string, prob float64) {
		entries = append(entries, lexicon.Entry{Surface: word, Reading: zhuyin.ParseReading(y), PRW: 1})
		uni[word] = prob
	}
	for i, y := range strings.Fields("ㄅㄚ ㄉㄚ ㄇㄚ ㄈㄚ ㄊㄚ ㄇㄚˇ ㄇㄚ˙") {
		add(string([]rune("八搭媽發他馬嗎")[i]), y, .01)
		add(string([]rune("巴耷抹罰塌碼嘛")[i]), y, .001)
	}
	add("好", "ㄏㄠˇ", .01)
	add("吧", "ㄅㄚ", .0001) // 不在模型字表
	return customReplay(t, entries, uni, nil)
}
