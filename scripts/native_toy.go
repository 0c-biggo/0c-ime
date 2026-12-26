//go:build ignore

// 將桌面測試使用的 testdata/toy 轉成 C 服務讀取的格式 1，保留原本的詞條與機率，並加上小份的字根詞庫與碼表。
package main

import (
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

func main() {
	if len(os.Args) != 2 {
		panic("go run scripts/native_toy.go 輸出目錄")
	}
	must(datapack.CompileTSV("testdata/toy", os.Args[1]))
	roots(os.Args[1])
}

// 「我」hqi 與「風」hni 的速成碼都是 hi；「牛」hq 是「我」少打一碼。
func roots(dir string) {
	codes := map[rune]string{'我': "hqi", '風': "hni", '牛': "hq", '想': "dup", '景': "ayrf", '井': "tt", '丼': "tbt"}
	full, quick := map[rune][]string{}, map[rune][]string{}
	for _, c := range "甲乙丙丁戊己庚辛壬癸子丑" { // 同一碼超過一頁，測翻頁用
		codes[c] = "zz"
	}
	words := []lexicon.Entry{{Surface: "風景"}}
	for c, code := range codes {
		if code != "zz" {
			full[c] = []string{code}
		}
		quick[c] = []string{code[:1] + code[len(code)-1:]}
		words = append(words, lexicon.Entry{Surface: string(c)})
	}
	uni := func(w string) float64 { return map[string]float64{"我": 0.1, "想": 0.05, "牛": 0.02}[w] + 0.001 }
	lexicons := map[string]*lexicon.Compact{}
	for name, entries := range map[string][]lexicon.Entry{"quick.bin": zigen.Entries(words, quick), "cangjie.bin": zigen.Chars(words, full, nil, uni)} {
		lex, err := lexicon.Build(entries)
		must(err)
		lexicons[name] = lex
	}
	// 行列「明」pu 有同碼字與簡碼，「你」kjc 也有兩碼的寫法；大易「明」dj，單按 ' 是標點鍵。
	array, err := zigen.Array([]byte("!k\t人 入 八 做 他 進 你 坐 作 個\n!pu\t明 胃\nk\t人\nkjc\t你\npu\t明 胃\nt\t的\nw1\t， 、\n"))
	must(err)
	dayi, err := zigen.Dayi([]byte("4\t四 西\nant\t你\nd\t日 曰\ndj\t明\n"), []byte("'\t， 號\n[\t。 路\n=,\t， 、\n"))
	must(err)
	must(zigen.Write(filepath.Join(dir, zigen.Dir), lexicons, array, dayi))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
