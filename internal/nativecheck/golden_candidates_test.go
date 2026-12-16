//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 固定分數、順序、分詞及同分排序，預期值不呼叫 Go 解碼器。
func TestNBestGolden(t *testing.T) {
	r := rankReplay(t)
	const top = "八搭:-11.6182860:00/0-1:00:八/1-2:00:搭," +
		"巴搭:-13.9208710:00/0-1:00:巴/1-2:00:搭," +
		"八耷:-13.9208710:00/0-1:00:八/1-2:00:耷,|"
	r.add("nbest\t0,0,0,0,8,3\tㄅㄚ ㄉㄚ", top+top)
	r.run()
}

// 固定快照不透過 Go Session 計算，第二次 Tab 前 Enter 只能送出原文。
func TestRewriteGolden(t *testing.T) {
	for _, accept := range []bool{false, true} {
		r := newReplay(t)
		r.add("s\t0\t0", "0")
		for i, k := range []string{"v", "u", "l", "3", "x", "j", "/", "6"} {
			shown := []string{"ㄒ", "ㄒㄧ", "ㄒㄧㄠ", "小", "小ㄌ", "小ㄌㄨ", "小ㄌㄨㄥ", "小龍"}[i]
			n := len([]rune(shown))
			rest := ""
			if shown == "小" {
				rest = "龍"
			}
			r.add("k\t0,0,0,0\t"+k, fmt.Sprintf("1,1,0,0,0,%d,%d\t%s\t\t%s\t0,0,0,0,0", n, n, shown, rest))
		}
		r.add("key\t0,0,0,0\tTab", "1,1,0,0,0,2,2\t小龍\t\t小龍 → 小籠包\t0,0,0,0,0\tedit=0,2,小籠包")
		commit := "小龍"
		if accept {
			r.add("key\t0,0,0,0\tTab", "1,1,0,0,0,3,3\t小籠包\t\t\t0,0,0,0,0")
			commit = "小籠包"
		}
		r.add("key\t0,0,0,0\tEnter", "1,0,0,0,0,0,0\t\t"+commit+"\t\t0,0,0,0,0")
		r.run()
	}
}

func crossReplay(t *testing.T) *fixedReplay {
	const y = "ㄅㄚ ㄉㄚ"
	r := customReplay(t, []lexicon.Entry{
		{Surface: "八", Reading: zhuyin.ParseReading("ㄅㄚ"), PRW: 1},
		{Surface: "搭", Reading: zhuyin.ParseReading("ㄉㄚ"), PRW: 1},
		{Surface: "八搭橋", Reading: zhuyin.ParseReading(y + " ㄑㄧㄠˊ"), PRW: 1},
	}, map[string]float64{"八": .3, "搭": .2, "八搭橋": .0001, "一二三": .00001}, nil)
	v := vocab.New()
	if _, err := v.Add([]vocab.Entry{{Text: "八搭社", Readings: []string{y + " ㄕㄜˋ"}}}, vocab.SourceManual, 31); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := v.Save(&b); err != nil {
		t.Fatal(err)
	}
	r.Files["custom.json"] = b.Bytes()
	r.add("custom\t$DIR/custom.json\t", "0")
	return r
}

// 兩個高頻單字已完整解碼，仍可跨詞補上自訂詞尾。固定快照不呼叫 Go Session。
func TestCustomCrossGolden(t *testing.T) {
	r := crossReplay(t)
	r.add("s\t0\t0", "0")
	for i, k := range []string{"1", "8", " ", "2", "8", " ", "Tab"} {
		shown := []string{"ㄅ", "ㄅㄚ", "八", "八ㄉ", "八ㄉㄚ", "八搭", "八搭社"}[i]
		n := len([]rune(shown))
		tail := ""
		if shown == "八搭" {
			tail = "社"
		}
		r.add("key\t0,0,0,0\t"+k, fmt.Sprintf("1,1,0,0,0,%d,%d\t%s\t\t%s\t0,0,0,0,0", n, n, shown, tail))
	}
	r.add("key\t0,0,0,0\tEnter", "1,0,0,0,0,0,0\t\t八搭社\t\t0,0,0,0,0")
	r.run()
}

func markReplay(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{}
	for _, x := range []struct {
		w, y string
		p    float64
	}{
		{"我", "ㄨㄛˇ", .01}, {"和", "ㄏㄜˊ", .01}, {"是", "ㄕˋ", .01}, {"世", "ㄕˋ", 4e-5}, {"結", "ㄐㄧㄝˊ", 2e-5}, {"傑", "ㄐㄧㄝˊ", 4e-5},
		{"甲乙", "ㄐㄧㄚˇ ㄧˇ", 1e-6}, {"丙丁", "ㄅㄧㄥˇ ㄉㄧㄥ", 2e-6},
	} {
		entries = append(entries, lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.y), PRW: 1})
		uni[x.w] = x.p
	}
	return customReplay(t, entries, uni, nil)
}

// 固定的省調加詞快照和批次，不呼叫 Go Session 或 Add。
func TestCustomMarkGolden(t *testing.T) {
	r := markReplay(t)
	r.add("s\t0\t131076", "0")
	push := func(key, expected string) { r.add("keyreadmark\t0,0,0,0\t"+key, expected) }
	for i, k := range []string{"j", "i", "c", "k", "'"} {
		shown := []string{"ㄨ", "ㄨㄛ", "我ㄏ", "我ㄏㄜ", "我和"}[i]
		n := len([]rune(shown))
		push(k, fmt.Sprintf("1,1,0,0,0,%d,%d\t%s\t\t\t0,0,0,0,0\tmark=0,0,0,0,0", n, n, shown))
	}
	push("ShiftLeft", "1,1,0,0,0,1,1\t我和\t\t\t0,0,0,0,0\tmark=1,2,0,0,0\t再多選一個字（單字的讀音請到設定程式「我的詞彙」加入）")
	push("ShiftLeft", "1,1,0,0,0,0,0\t我和\t\t\t0,0,0,0,0\tmark=0,2,0,0,0\tEnter 加入詞庫：我和（ㄨㄛˇ ㄏㄜˊ）　Esc 取消")
	push("Enter", "1,1,0,0,0,2,2\t我和\t\t\t0,0,0,0,0\tmark=0,0,1,0,0\t已加入詞庫：我和")
	push("Enter", "1,0,0,0,0,0,0\t\t我和\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	const w = `{"word":"我和","readings":["ㄨㄛˇ ㄏㄜˊ"],"source":"compose","batch":1}`
	v, err := vocab.Load(strings.NewReader(`{"format":1,"version":1,"words":[` + w + `],"batches":[{"id":1,"op":"add","source":"compose","time":0,"changes":[{"after":` + w + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := v.Save(&b); err != nil {
		t.Fatal(err)
	}
	r.add("savecustom\t\t", b.String())
	r.run()
}

func predictions(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{"我": .02, "ㄅ": .01, "書": .005, "嗎": .001, "朋友": .0002, "啊": .0005, "們": .0001, "呢": .0004}
	for _, p := range [][2]string{{"你", "ㄋㄧˇ"}, {"好", "ㄏㄠˇ"}, {"你好", "ㄋㄧˇ ㄏㄠˇ"}, {"計", "ㄐㄧˋ"}, {"畫", "ㄏㄨㄚˋ"}, {"計畫", "ㄐㄧˋ ㄏㄨㄚˋ"}} {
		entries = append(entries, lexicon.Entry{Surface: p[0], Reading: zhuyin.ParseReading(p[1]), PRW: 1})
		uni[p[0]] = .001
	}
	bi := map[[2]string]float64{{"你好", "嗎"}: .3, {"你好", "啊"}: .1, {"你好", "朋友"}: .05, {"你好", "ㄅ"}: .5, {"朋友", "們"}: .4, {"你", "好"}: .2, {"計畫", "書"}: .3, {"我", "們"}: .6}
	return customReplay(t, entries, uni, bi)
}

// 組字、聯想詞保留繁體，送出轉簡體。取消前文後回到句首詞。
func TestDocumentGolden(t *testing.T) {
	r := predictions(t)
	r.add("s\t0\t1073741824", "0")
	r.add("keydoc\t20,0,0,0,1,0\t", "1,0\t1,0,0,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tㄐ", "2,0\t1,1,0,0,0,1,1\tㄐ\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tㄧ", "3,0\t1,1,0,0,0,2,2\tㄐㄧ\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tˋ", "4,0\t1,1,0,0,0,1,1\t計\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tㄏ", "5,0\t1,1,0,0,0,2,2\t計ㄏ\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tㄨ", "6,0\t1,1,0,0,0,3,3\t計ㄏㄨ\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tㄚ", "7,0\t1,1,0,0,0,4,4\t計ㄏㄨㄚ\t\t\t0,0,0,0,0")
	r.add("keydoc\t16,0,0,0,0,0\tˋ", "8,0\t1,1,0,0,0,2,2\t計畫\t\t\t0,0,0,0,0")
	r.add("keydoc\t3,0,0,0,0,0\t", "9,9\t1,0,0,0,0,0,0\t\t计划\t\t0,0,0,0,0")
	r.add("keydoc\t20,1,0,0,0,9\t", "10,0\t1,0,0,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keydoc\t21,0,0,0,0,0\t", "11,0\t1,0,0,0,0,0,0\t\t\t\t0,1,0,0,0\t書\tmenu=0,0,\t0, ,,")
	r.add("keydoc\t9,0,0,0,0,0\t", "12,12\t1,0,0,0,0,0,0\t\t书\t\t0,0,0,0,0")
	r.add("keydoc\t20,0,0,0,0,0\t", "13,0\t1,0,0,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keydoc\t21,0,0,0,0,0\t", "14,0\t1,0,0,0,0,0,0\t\t\t\t0,1,0,0,0\t我\t你\t好\t謝謝\t對\t那\t這\t可以\tmenu=0,0,\tkind=start\t0, ,,\t1, ,,\t2, ,,\t3, ,,\t4, ,,\t5, ,,\t6, ,,\t7, ,,")
	r.run()
}
