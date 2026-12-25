// 0c-zigen 用資料包的詞庫與詞頻編出倉頡、速成的詞庫（資料包的 zigen 子目錄）。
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
	flag.Parse()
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
	fmt.Printf("字根資料包：%s，速成 %d bytes，倉頡 %d bytes\n", out, m.Files["quick.bin"].Size, m.Files["cangjie.bin"].Size)
	return nil
}
