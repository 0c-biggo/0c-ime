package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/datapack"
)

// 「ㄅㄨ˙」沒有單字，也沒有「不消」這個詞。打完最後一音時須接回「吃不消」。
// 同音的「吃不銷」只在量首選時列入錯誤。重複、非漢字及詞庫未收的詞不列入。
func TestReadingEval(t *testing.T) {
	src, data := t.TempDir(), t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(src, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// 兩個輕聲之間的「言」本身有字，但前四音仍只是長詞前綴。
	// 舊版在這裡留下字面注音，下一個輕聲又退回一聲，提交「名不正ㄧㄢˊ餔順」。
	var lex, lm strings.Builder
	for _, w := range []struct{ word, reading, prob string }{
		{"吃", "ㄔ", "0.01"}, {"消", "ㄒㄧㄠ", "0.01"},
		{"吃不消", "ㄔ ㄅㄨ˙ ㄒㄧㄠ", "0.02"}, {"吃不銷", "ㄔ ㄅㄨ˙ ㄒㄧㄠ", "1e-8"},
		{"名", "ㄇㄧㄥˊ", "0.01"}, {"正", "ㄓㄥˋ", "0.01"}, {"言", "ㄧㄢˊ", "0.01"},
		{"餔", "ㄅㄨ", "0.01"}, {"順", "ㄕㄨㄣˋ", "0.01"},
		{"名不正言不順", "ㄇㄧㄥˊ ㄅㄨ˙ ㄓㄥˋ ㄧㄢˊ ㄅㄨ˙ ㄕㄨㄣˋ", "0.01"},
	} {
		fmt.Fprintf(&lex, "%s\t%s\t1\n", w.word, w.reading)
		fmt.Fprintf(&lm, "%s\t%s\n", w.word, w.prob)
	}
	write("lexicon.tsv", lex.String())
	write("lm.tsv", lm.String())
	if err := datapack.CompileTSV(src, data); err != nil {
		t.Fatal(err)
	}
	dict := write("dict.csv", `吃不消,,ㄔ ㄅㄨ˙ ㄒㄧㄠ
吃不銷,,ㄔ ㄅㄨ˙ ㄒㄧㄠ
吃不銷,,ㄔ ㄅㄨ˙ ㄒㄧㄠ
吃不消,,ㄔ ㄅㄨˋ ㄒㄧㄠ
名不正言不順,,ㄇㄧㄥˊ ㄅㄨ˙ ㄓㄥˋ ㄧㄢˊ ㄅㄨ˙ ㄕㄨㄣˋ
字面,,ㄗˋ ㄇㄧㄢˋ
abc,,xxx
`)
	for _, tc := range []struct {
		name  string
		first bool
		extra string
	}{
		{"lexicon", false, ""},
		{"native", true, "非首選\t吃不銷\tㄔ ㄅㄨ˙ ㄒㄧㄠ\t吃不消\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := filepath.Join(src, "no-server")
			if tc.first {
				if os.Getenv("ZC_NATIVE_BIN") == "" {
					t.Skip("請以 make test-native 或指定 ZC_NATIVE_BIN 執行首選測試")
				}
				server = ""
			}
			path := filepath.Join(t.TempDir(), "errors")
			if err := evaluate(server, data, dict, path, tc.first); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			want := "打不出\t吃不消\tㄔ ㄅㄨˋ ㄒㄧㄠ\tㄔ ㄅㄨ˙ ㄒㄧㄠ\n" + tc.extra
			if err != nil || string(got) != want {
				t.Fatalf("%v\n得到 %q\n預期 %q", err, got, want)
			}
		})
	}
}
