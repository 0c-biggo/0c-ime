//go:build ignore

// go run scripts/native_print_table.go > core/native/print_table.h
package main

import (
	"fmt"
	"unicode"
)

func main() {
	fmt.Printf("// 由 scripts/native_print_table.go 產生，Unicode %s。每對界線代表一段可列印字元，含開頭、不含結尾。\n", unicode.Version)
	fmt.Println("static const uint32_t print_bounds[] = {")
	var on bool
	n := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if unicode.IsPrint(r) == on {
			continue
		}
		on = !on
		if n%8 == 0 {
			fmt.Print("    ")
		} else {
			fmt.Print(" ")
		}
		fmt.Printf("0x%x,", r)
		n++
		if n%8 == 0 {
			fmt.Println()
		}
	}
	if n%8 != 0 {
		fmt.Println()
	}
	fmt.Println("};")
}
