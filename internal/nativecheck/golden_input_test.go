//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func nineReplay(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{}
	for _, v := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", .01}, {"泥", "ㄋㄧˊ", .005}, {"米", "ㄇㄧˇ", .004}, {"買", "ㄇㄞˇ", .003},
		{"咪", "ㄇㄧ", .002}, {"妮", "ㄋㄧ", .001}, {"奶", "ㄋㄞˇ", .001}, {"好", "ㄏㄠˇ", .005},
		{"你好", "ㄋㄧˇ ㄏㄠˇ", .002}, {"粉", "ㄈㄣˇ", .001}, {"米粉", "ㄇㄧˇ ㄈㄣˇ", .001},
		{"先", "ㄒㄧㄢ", .004}, {"鮮", "ㄒㄧㄢ", .001}, {"西", "ㄒㄧ", .003}, {"安", "ㄢ", .002}, {"西安", "ㄒㄧ ㄢ", .001},
		{"市", "ㄕˋ", .002}, {"西安市", "ㄒㄧ ㄢ ㄕˋ", .0005}, {"去", "ㄑㄩˋ", .003},
	} {
		entries = append(entries, lexicon.Entry{Surface: v.w, Reading: zhuyin.ParseReading(v.r), PRW: 1})
		uni[v.w] = v.p
	}
	return customReplay(t, entries, uni, nil)
}

func TestNineGolden(t *testing.T) {
	r := nineReplay(t)
	r.add("s\t0\t0", "0")
	r.add("keynine\t16,0,0,0,0\t\tㄇㄋㄜㄝ", "1,1,0,0,0,1,1\tㄋ\t\t\t0,0,0,0,0\tnine=0,1,0,ㄋ,ㄇ,ㄜ,ㄝ")
	r.add("keynine\t16,0,0,0,0\t\tㄍㄐㄞㄧ", "1,1,0,0,0,2,2\tㄋㄧ\t\t\t0,0,0,0,0\tnine=0,1,0,ㄋㄧ,ㄇㄧ,ㄇㄞ,ㄋㄞ")
	r.add("keynine\t16,0,0,0,0\t\tˊˇˋ˙", "1,1,0,0,0,1,1\t你\t\t\t0,0,0,0,0\tnine=0,0,0,ㄋㄧ,ㄇㄧ,ㄇㄞ,ㄋㄞ\t0=ㄋㄧ,ㄋㄧ,ㄇㄧ,ㄇㄞ,ㄋㄞ")
	r.add("keynine\t17,0,0,0,0\tㄇㄧ", "1,1,0,0,0,1,1\t米\t\t\t0,0,0,0,0\t0=ㄇㄧ")
	r.add("keynine\t3,0,0,0,0\t", "1,0,0,0,0,0,0\t\t米\t\t0,0,0,0,0")
	r.run()
}

func TestNineSegmentGolden(t *testing.T) {
	r := nineReplay(t)
	r.add("s\t0\t67108864", "0")
	r.add("keynine\t16,0,0,0,0\t\tㄏㄒㄠㄩ", "1,1,0,0,0,1,1\t好\t\t\t0,0,0,0,0\tnine=0,1,0,ㄏ,ㄒ,ㄠ,ㄩ\tkeys=0,1,1,1,1\tseg=0,0,1,ㄏ,0,0,1\t0=ㄏㄠ,ㄠ,ㄩ,ㄏㄠ,ㄒㄧㄢ,ㄒㄧ,ㄏㄚ,ㄏㄜ,ㄏㄞ,ㄏㄟ,ㄏㄡ,ㄏㄢ,ㄏㄣ,ㄏㄤ,ㄏㄥ")
	r.add("keynine\t16,0,0,0,0\t\tㄍㄐㄞㄧ", "1,1,0,0,0,1,1\t西\t\t\t0,0,0,0,0\tnine=0,0,0,ㄒㄧ,ㄏㄞ,ㄠ,ㄩ\tkeys=0,2,2,1,1\tseg=0,0,2,ㄒㄧ,0,0,0\t0=ㄒㄧ,ㄒㄧ,ㄏㄞ")
	r.add("keynine\t16,0,0,0,0\t\tㄓㄗㄢㄦ", "1,1,0,0,0,1,1\t先\t\t\t0,0,0,0,0\tnine=0,0,0,ㄒㄧㄢ,ㄠ,ㄩ,ㄒㄧ,ㄏㄞ\tkeys=0,3,1,1,2,2\tseg=0,0,3,ㄒㄧㄢ,0,0,0\t0=ㄒㄧㄢ,ㄒㄧㄢ")
	r.add("keynine\t16,0,0,0,0\t\tㄕㄙㄤㄥ", "1,1,0,0,0,3,3\t西安市\t\t\t0,0,0,0,0\tnine=0,0,0,ㄒㄧ,ㄏㄞ,ㄠ,ㄩ,ㄒㄧㄢ\tkeys=0,2,2,1,1,3\tseg=0,0,2,ㄒㄧ,0,0,0\tseg=1,2,1,ㄢ,0,0,0\tseg=2,3,1,ㄕ,0,0,0\t0=ㄒㄧ,ㄒㄧ,ㄏㄞ\t1=ㄢ,ㄢ,ㄓ,ㄗ,ㄦ\t2=ㄕ,ㄕ,ㄙ,ㄤ,ㄥ")
	r.add("keynine\t19,0,0,0,2\t先", "1,1,0,0,0,2,2\t先市\t\t\t0,0,0,0,0\tnine=1,0,0,ㄕ,ㄙ,ㄤ,ㄥ\tkeys=3,1,1,1,1\tseg=0,0,3,ㄒㄧㄢ,0,1,0\tseg=1,3,1,ㄕ,0,0,0\t0=ㄒㄧㄢ,ㄒㄧㄢ\t1=ㄕ,ㄕ,ㄙ,ㄤ,ㄥ")
	r.add("keynine\t3,0,0,0,0\t", "1,0,0,0,0,0,0\t\t先市\t\t0,0,0,0,0")
	r.run()
}

func spatialReplay(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{}
	for _, v := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", .01}, {"好", "ㄏㄠˇ", .005}, {"你好", "ㄋㄧˇ ㄏㄠˇ", .002},
		{"哈", "ㄏㄚ", .002}, {"哈哈", "ㄏㄚ ㄏㄚ", .001}, {"蝦", "ㄒㄧㄚ", .0005},
		{"小", "ㄒㄧㄠˇ", .004}, {"漢", "ㄏㄢˋ", .001}, {"兒", "ㄦˊ", .001},
		{"奧", "ㄠˋ", .0001}, {"懊悔", "ㄠˋ ㄏㄨㄟˇ", .00001}, {"會", "ㄏㄨㄟˋ", .002},
		{"愛", "ㄞˋ", .003}, {"愛好", "ㄞˋ ㄏㄠˋ", .001}, {"嗨", "ㄏㄞ", .0001},
		{"話", "ㄏㄨㄚˋ", .002}, {"電話", "ㄉㄧㄢˋ ㄏㄨㄚˋ", .002}, {"電", "ㄉㄧㄢˋ", .003},
		{"物", "ㄨˋ", .002}, {"後衛", "ㄏㄡˋ ㄨㄟˋ", .001}, {"為", "ㄨㄟˋ", .00001},
		{"做", "ㄗㄨㄛˋ", .003}, {"作", "ㄗㄨㄛˋ", .001}, {"喔", "ㄛ", .0001},
		{"向", "ㄒㄧㄤˋ", .003}, {"日", "ㄖˋ", .001}, {"樣", "ㄧㄤˋ", .001},
	} {
		entries = append(entries, lexicon.Entry{Surface: v.w, Reading: zhuyin.ParseReading(v.r), PRW: 1})
		uni[v.w] = v.p
	}
	return customReplay(t, entries, uni, nil)
}

func TestSpatialGolden(t *testing.T) {
	r := spatialReplay(t)
	r.add("s\t0,1,2,0,0,3,0,0\t134217732,0", "0")
	r.add("keyreadtouch\t16,0,0,0,0\tㄋ\t", "1,1,0,0,0,1,1\tㄋ\t\t\t0,0,0,0,0")
	r.add("keyreadtouch\t16,0,0,0,0\tㄧ\t", "1,1,0,0,0,2,2\tㄋㄧ\t\t\t0,0,0,0,0")
	r.add("keyreadtouch\t16,0,0,0,0\tˇ\t", "1,1,0,0,0,1,1\t你\t\t\t0,0,0,0,0\t0=ㄋㄧˇ,ㄋㄧˇ")
	r.add("keyreadtouch\t16,0,0,0,0\tㄠ\t", "1,1,0,0,0,2,2\t你ㄠ\t\t\t0,0,0,0,0\t0=ㄋㄧˇ,ㄋㄧˇ")
	r.add("keyreadtouch\t16,0,0,0,0\tㄏ\t", "1,1,0,0,0,3,3\t你奧ㄏ\t\t\t0,0,0,0,0\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄠ,ㄠ")
	r.add("keyreadtouch\t16,0,0,0,0\tˇ\t", "1,1,0,0,0,2,2\t你好\t\t\t0,0,0,0,0\tchange=0,2\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄏㄠˇ,ㄠ,ㄏˇ")
	r.add("keyreadtouch\t10,0,0,1,0\t", "1,1,0,0,0,1,1\t你好\t\t\t0,0,0,0,0\tchange=0,2\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄏㄠˇ,ㄠ,ㄏˇ")
	r.add("keyreadtouch\t11,0,0,1,1\t", "1,1,0,0,0,1,1\t你好\t\t\t0,1,0,1,1\t好\tㄏㄠˇ\tmenu=0,1,修改「好」 · Tab 切換詞長\t0,1,corrected,\t1,2,reading,\tchange=0,2\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄏㄠˇ,ㄠ,ㄏˇ")
	r.add("keyreadtouch\t14,0,0,0,0\t", "1,1,0,0,0,1,1\t你好\t\t\t0,0,0,0,0\tchange=0,2\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄏㄠˇ,ㄠ,ㄏˇ")
	r.add("keyreadtouch\t0,0,0,0,0\tEnd", "1,1,0,0,0,2,2\t你好\t\t\t0,0,0,0,0\tchange=0,2\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄏㄠˇ,ㄠ,ㄏˇ")
	r.add("keyreadtouch\t18,0,0,0,0\t", "1,1,0,0,0,2,2\t你奧\t\t\t0,0,0,0,0\t0=ㄋㄧˇ,ㄋㄧˇ\t1=ㄠ,ㄠ")
	r.add("keyreadtouch\t3,0,0,0,0\t", "1,0,0,0,0,0,0\t\t你奧\t\t0,0,0,0,0")
	r.run()
}

func pinyinReplay(t *testing.T) *fixedReplay {
	var entries []lexicon.Entry
	uni := map[string]float64{}
	for _, v := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", .01}, {"好", "ㄏㄠˇ", .005}, {"你好", "ㄋㄧˇ ㄏㄠˇ", .002},
		{"是", "ㄕˋ", .01}, {"世", "ㄕˋ", .001}, {"界", "ㄐㄧㄝˋ", .001}, {"世界", "ㄕˋ ㄐㄧㄝˋ", .002},
		{"先", "ㄒㄧㄢ", .001}, {"現", "ㄒㄧㄢˋ", .003}, {"西", "ㄒㄧ", .001}, {"安", "ㄢ", .001}, {"西安", "ㄒㄧ ㄢ", .008},
		{"方", "ㄈㄤ", .002}, {"反", "ㄈㄢˇ", .003}, {"案", "ㄢˋ", .001}, {"乾", "ㄍㄢ", .001}, {"方案", "ㄈㄤ ㄢˋ", .003},
		{"略", "ㄌㄩㄝˋ", .003}, {"女", "ㄋㄩˇ", .003}, {"黑", "ㄏㄟ", .002}, {"句", "ㄐㄩˋ", .001},
		{"媽", "ㄇㄚ", .003}, {"嗎", "ㄇㄚ˙", .005}, {"的", "ㄉㄜ˙", .006},
	} {
		entries = append(entries, lexicon.Entry{Surface: v.w, Reading: zhuyin.ParseReading(v.r), PRW: 1})
		uni[v.w] = v.p
	}
	return customReplay(t, entries, uni, nil)
}

// 保留獨立於 Go 解碼器的固定快照。fangan 若只照拼音正詞法切，會變成「反乾」。
func TestPinyinGolden(t *testing.T) {
	r := pinyinReplay(t)
	r.add("s\t3\t4", "0")
	for i, k := range "fangan" {
		r.add("key\t0,0,0,0\t"+string(k), fmt.Sprintf("1,1,0,0,0,%d,%d\t%s\t\t\t0,0,0,0,0", i+1, i+1, "fangan"[:i+1]))
	}
	r.add("key\t0,0,0,0\t ", "1,0,0,0,0,0,0\t\t方案\t\t0,0,0,0,0")
	r.add("s\t4\t4", "0")
	for _, v := range []struct {
		k, w   string
		cursor int
	}{
		{"n", "n", 1}, {"i", "你", 1}, {"h", "你h", 2}, {"c", "你好", 2}, {"Backspace", "你h", 2}, {"c", "你好", 2},
	} {
		r.add("key\t0,0,0,0\t"+v.k, fmt.Sprintf("1,1,0,0,0,%d,%d\t%s\t\t\t0,0,0,0,0", v.cursor, v.cursor, v.w))
	}
	r.add("key\t0,0,0,0\t ", "1,0,0,0,0,0,0\t\t你好\t\t0,0,0,0,0")
	r.run()
}

func TestSessionEdits(t *testing.T) {
	args := modelFiles(t, t.TempDir())
	rng := rand.New(rand.NewSource(415))
	keys := []string{"Left", "Right", "Backspace", "Enter", "Delete", "Home", "End", "Escape", "Tab", "Down", "Up", "PageDown", "PageUp", " ", "s", "u", "3", "4", "6", "7", "c", "l", "5", "j", "i", "1", "2", "<", "^", "q", "z"}
	var input bytes.Buffer
	for layout := 0; layout < 4; layout++ {
		fmt.Fprintf(&input, "s\t%d\t%d\n", layout%3, 1+2*btoi(layout == 3))
		for i := range 4000 {
			if i%101 == 0 {
				input.WriteString("B\t\t\n")
			}
			if i%241 == 0 {
				input.WriteString("k\t4,0,0,0\t\n")
			}
			fmt.Fprintf(&input, "k\t0,0,%d,0\t%s\n", btoi(i%173 == 0), keys[rng.Intn(len(keys))])
		}
	}
	cmd := driver(t, "decode", args...)
	cmd.Stdin = &input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("%v %s", err, stderr.String())
	}
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		if line == "0" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 5 {
			t.Fatalf("%d: %q", i, line)
		}
		var handled, composing, mode, caps, bell, cursor, wide int
		if _, err := fmt.Sscanf(parts[0], "%d,%d,%d,%d,%d,%d,%d", &handled, &composing, &mode, &caps, &bell, &cursor, &wide); err != nil {
			t.Fatal(err)
		}
		text := []rune(parts[1])
		if cursor > len(text) || wide != len(utf16.Encode(text[:cursor])) {
			t.Fatalf("%d: %q", i, line)
		}
	}
}
