//go:build ignore

// 從鍵盤音節表產生 C 版全拼、小鶴按鍵及反查表。
// go run scripts/native_pinyin_table.go > core/native/pinyin_table.h
package main

import (
	"fmt"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func main() {
	fmt.Println("// 由 scripts/native_pinyin_table.go 產生。")
	fmt.Println("static const spelling inventory[] = {")
	index := map[string]int{}
	for i, k := range zhuyin.PinyinInventory() {
		y, _ := zhuyin.PinyinSyllable(k)
		if len(k) > 6 {
			panic(k)
		}
		index[k] = i + 1
		fmt.Printf("    {%q,{%q},%q,%q},\n", k, y, zhuyin.PinyinKeys(y), layout.Xiaohe.Keys(zhuyin.Untone(y)))
	}
	fmt.Println("};")
	fmt.Println("// 每組取預設讀音，0 表示不成音節。")
	fmt.Println("static const uint16_t xiaohe[26][26] = {")
	for a := 'a'; a <= 'z'; a++ {
		fmt.Print("    {")
		for b := 'a'; b <= 'z'; b++ {
			n := 0
			if p, ok := layout.Xiaohe.Pair(string([]rune{a, b})); ok {
				n = index[p[0]]
				if n == 0 {
					panic(p)
				}
			}
			fmt.Printf("%3d,", n)
		}
		fmt.Printf("}, // %c\n", a)
	}
	fmt.Println("};")
}
