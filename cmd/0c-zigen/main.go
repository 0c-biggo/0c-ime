// 0c-zigen 用資料包的詞庫與詞頻編出倉頡、速成的詞庫，並附上行列碼表（資料包的 zigen 子目錄）。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

func main() {
	src := flag.String("source", "data/zigen", "碼表來源目錄")
	data := flag.String("data", "build/data", "0c-compile 產生的資料包")
	out := flag.String("out", "", "輸出目錄（預設 <data>/zigen）")
	fifth := flag.String("import-cangjie5", "", "把倉頡五代補完計劃的 Cangjie5.txt 轉成碼表來源目錄的 cangjie5.tsv，不編資料包")
	array := flag.String("import-array", "", "把行列的 .cin 轉成碼表來源目錄的 array30.tsv，不編資料包")
	dayi := flag.String("import-dayi", "", "把大易四碼的 .cin 轉成碼表來源目錄的 dayi4.tsv，不編資料包")
	flag.Parse()
	if *fifth != "" {
		if err := importCangjie5(*src, *fifth); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *array != "" || *dayi != "" {
		if err := importTables(*src, *data, *array, *dayi); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *out == "" {
		*out = filepath.Join(*data, zigen.Dir)
	}
	if err := run(*src, *data, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(src, data, out string) error {
	lex, lm, err := datapack.OpenCompact(data)
	if err != nil {
		return err
	}
	m, err := zigen.Compile(src, out, lex.Encode(), lm.Uni)
	if err != nil {
		return err
	}
	fmt.Printf("字根資料包：%s", out)
	for _, name := range zigen.Files {
		if file, ok := m.Files[name]; ok {
			fmt.Printf("，%s %d bytes", name, file.Size)
		}
	}
	fmt.Println()
	return nil
}
