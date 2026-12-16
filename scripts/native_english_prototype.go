//go:build ignore

// go run scripts/native_english_prototype.go > internal/nativedata/prototype.h
package main

import (
	"fmt"

	"github.com/0c-biggo/0c-ime/core/english"
)

func main() {
	data := english.Prototype().Encode()
	fmt.Println("// 由 scripts/native_english_prototype.go 產生。")
	fmt.Println("static const unsigned char prototype[] = {")
	for len(data) > 0 {
		n := min(16, len(data))
		fmt.Print("    ")
		for _, v := range data[:n] {
			fmt.Printf("%d,", v)
		}
		fmt.Println()
		data = data[n:]
	}
	fmt.Println("};")
}
