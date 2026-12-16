//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/internal/simplified"
)

func ranked(t *testing.T) *english.Dictionary {
	d, err := english.NewRanked([]english.Entry{{Text: "iphone", Display: "iPhone", Weight: 80}, {Text: "ipad", Display: "iPad", Weight: 50},
		{Text: "i'm", Display: "I'm", Weight: 72}, {Text: "don't", Weight: 77}, {Text: "wouldn't've", Weight: 2},
		{Text: "receive", Weight: 39}, {Text: "received", Weight: 38}, {Text: "secret", Weight: 99, NoSuggest: true},
		{Text: "ai", Display: "AI", Weight: 70, CorpusOnly: true}, {Text: "aim", Weight: 70}, {Text: "air", Weight: 70},
		{Text: "hello", Weight: 75}, {Text: "hell", Weight: 35}, {Text: "help", Weight: 77}, {Text: "helicopter", Weight: 15},
		{Text: "helmet", Weight: 22}, {Text: "helpful", Weight: 23}, {Text: "held", Weight: 17}, {Text: "hero", Weight: 37},
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// 固定預期結果，日後移除 Go 的 session 仍能重播。
func TestEnglishGolden(t *testing.T) {
	r := newReplay(t)
	r.Files["dict"] = ranked(t).Encode()
	r.add("words\t$DIR/dict\t", "1")
	r.add("query\t0,0,3\tip", "0,0|iPhone,0,80 iPad,0,50 |")
	r.add("query\t0,0,3\trecieve", "0,1||receive,1,39 received,2,38 ")
	r.add("query\t0,0,3\tsecret", "1,0||")
	r.add("s\t0\t3", "0")
	r.add("k\t0,0,0,0\ts", "1,1,0,0,0,1,1\tㄋ\t\t\t0,0,0,0,0")
	r.add("k\t0,0,0,0\tu", "1,1,0,0,0,2,2\tㄋㄧ\t\t\t0,0,0,0,0")
	r.add("k\t0,0,0,0\t3", "1,1,0,0,0,1,1\t你\t\t\t0,0,0,0,0")
	r.add("k\t0,0,0,0\tDown", "1,1,0,0,0,1,1\t你\t\t\t0,1,0,0,1\t你\t妳\tsu3\tㄋㄧˇ")
	r.add("k\t0,0,0,0\t3", "1,1,0,0,0,3,3\tsu3\t\t\t0,0,0,0,0")
	r.add("k\t0,0,0,0\tEnter", "1,0,0,0,0,0,0\t\tsu3\t\t0,0,0,0,0")
	r.run()
}

// 不依賴 Go 引擎的固定回歸。排序前後同一個 ID 都必須選到同一個 Emoji。
func TestPaletteGolden(t *testing.T) {
	r := newReplay(t)
	r.add("s\t0\t262144", "0")
	for _, recent := range []bool{false, true} {
		page := "1,1,0,0,0,0,0\t\t\t\t0,12,0,0,0"
		items := []string{"😀", "😃", "😄", "😁", "😆", "😅", "😂", "🤣", "😊", "🙂"}
		ids := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
		if recent {
			ids = []int{6, 0, 1, 2, 3, 4, 5, 7, 8, 9}
		}
		for _, id := range ids {
			page += "\t" + items[id]
		}
		page += "\tmenu=5,0,Tab → 顏文字\tkind=emoji"
		for i, id := range ids {
			page += fmt.Sprintf("\t%d,%d,,", id, (i+1)%10)
		}
		r.add("keymark\t0,0,0,0\t=", page+"\tmark=0,0,0,0,0")
		r.add("keymark\t9,0,0,6\t", "1,0,0,0,0,0,0\t\t😂\t\t0,0,0,0,0\tmark=0,0,0,0,1")
	}
	r.run()
}

func TestOutputSpacingGolden(t *testing.T) {
	r := markReplay(t)
	r.add("s\t0\t805699584", "0")
	r.add("keymark\t0,0,0,0\tj", "1,1,0,0,0,1,1\tㄨ\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\ti", "1,1,0,0,0,2,2\tㄨㄛ\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\t3", "1,1,0,0,0,1,1\t我\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t5,1,0,0\t", "1,1,1,0,0,1,1\t我\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\t5", "1,1,1,0,0,2,2\t我5\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\t0", "1,1,1,0,0,3,3\t我50\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\t%", "1,1,1,0,0,4,4\t我50%\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t5,0,0,0\t", "1,1,0,0,0,4,4\t我50%\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\tc", "1,1,0,0,0,5,5\t我50%ㄏ\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\tk", "1,1,0,0,0,6,6\t我50%ㄏㄜ\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\t6", "1,1,0,0,0,5,5\t我50%和\t\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.add("keymark\t0,0,0,0\tEnter", "1,0,0,0,0,0,0\t\t我 50% 和\t\t0,0,0,0,0\tmark=0,0,0,0,0")
	r.run()
}

func TestTW2SFixture(t *testing.T) {
	r := newReplay(t)
	data, err := os.ReadFile("../../testdata/simplified/tw2s.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		src, want, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("缺少預期結果 %q", line)
		}
		r.add("tw2s\t\t"+src, want)
	}
	if len(r.Steps) < 2000 {
		t.Fatal(len(r.Steps))
	}
	r.run()
}

func TestTW2SDictionaries(t *testing.T) {
	r := newReplay(t)
	conv, err := simplified.TW2S()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"CJK_Compatibility_Ideographs", "TWVariants", "TWVariantsRevPhrases", "TSPhrases", "TSCharacters"} {
		data, err := os.ReadFile(filepath.Join("../simplified/opencc", name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			src, vals, ok := strings.Cut(line, "\t")
			if !ok {
				t.Fatal(line)
			}
			for _, key := range append([]string{src}, strings.Fields(vals)...) {
				text := "顯著" + key + "乾隆" + key + "計畫👍"
				r.add("tw2s\t\t"+text, conv.Convert(text))
			}
		}
	}
	for _, text := range []string{"", "𝓐👩‍🔬漢字1aㄩ", "éＡ豈", "顯著看著", "梁橋樑", strings.Repeat("計畫", 1200)} {
		r.add("tw2s\t\t"+text, conv.Convert(text))
	}
	r.run()
}
