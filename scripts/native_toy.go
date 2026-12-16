//go:build ignore

// 將桌面測試使用的 testdata/toy 轉成 C 服務讀取的格式 1，保留原本的詞條與機率。
package main

import (
	"os"

	"github.com/0c-biggo/0c-ime/internal/datapack"
)

func main() {
	if len(os.Args) != 2 {
		panic("go run scripts/native_toy.go 輸出目錄")
	}
	if err := datapack.CompileTSV("testdata/toy", os.Args[1]); err != nil {
		panic(err)
	}
}
