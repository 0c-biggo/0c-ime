//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func phoneticReplay(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{}
	for _, v := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", .01}, {"窩", "ㄨㄛˇ", .0001}, {"天", "ㄊㄧㄢ", .003}, {"有", "ㄧㄡˇ", .005}, {"第", "ㄉㄧˋ", .003}, {"名", "ㄇㄧㄥˊ", .001},
		{"之", "ㄓ", .004}, {"支", "ㄓ", .001}, {"知", "ㄓ", .0008}, {"前", "ㄑㄧㄢˊ", .002}, {"之前", "ㄓ ㄑㄧㄢˊ", .001},
		{"兒", "ㄦ", .001}, {"吃", "ㄔ", .002}, {"真", "ㄓㄣ", .003}, {"八", "ㄅㄚ", .01}, {"搭", "ㄉㄚ", .01}, {"巴", "ㄅㄚ", .001}, {"耷", "ㄉㄚ", .001},
	} {
		entries = append(entries, lexicon.Entry{Surface: v.w, Reading: zhuyin.ParseReading(v.r), PRW: 1})
		uni[v.w] = v.p
	}
	return customReplay(t, entries, uni, nil)
}

// 固定快照不呼叫 Go session，保留「我2 」來回換成「我ㄉ」的選單、游標與提交結果。
func TestPhoneticKeyGolden(t *testing.T) {
	r := phoneticReplay(t)
	r.add("s\t0\t2", "0")
	key := func(k string, cursor int, text, menu string) {
		if menu == "" {
			menu = "0,0,0,0,0"
		}
		r.add("key\t0,0,0,0\t"+k, fmt.Sprintf("1,1,0,0,0,%d,%d\t%s\t\t\t%s", cursor, cursor, text, menu))
	}
	for pass := 0; pass < 3; pass++ {
		key("j", 1, "ㄨ", "")
		key("i", 2, "ㄨㄛ", "")
		key("3", 1, "我", "")
		key("2", 2, "我2", "")
		commit := "我2 "
		if pass == 1 {
			key(" ", 2, "我ㄉ", "")
			key("Down", 2, "我ㄉ", "0,1,0,1,1\tㄉ\t2 \tㄉˊ\tㄉˇ\tㄉˋ\tㄉ˙\tmenu=0,1,\t0,1,,\t1,2,,原始按鍵\t2,3,,\t3,4,,\t4,5,,\t5,6,,")
			key("2", 3, "我2 ", "")
		} else {
			key(" ", 3, "我2 ", "")
			if pass == 0 {
				key("Left", 2, "我2 ", "")
				key("Left", 1, "我2 ", "")
				key("Down", 1, "我2 ", "0,1,0,1,1\t2\tㄉ\tmenu=0,1,\t0,1,,\t1,2,,")
				key("2", 2, "我ㄉ", "")
				commit = "我ㄉ"
			}
		}
		r.add("key\t0,0,0,0\tEnter", "1,0,0,0,0,0,0\t\t"+commit+"\t\t0,0,0,0,0")
	}
	r.run()
}
