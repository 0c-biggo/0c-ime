package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// importTables 把下載的 .cin 轉成 data/zigen 的 .tsv：每行是碼、Tab、以空格分開的字，同碼的字照原本的順序。
func importTables(out, data, array, dayi string) error {
	if array != "" {
		section, err := readCIN(array)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		for _, r := range section["quick"] {
			fmt.Fprintf(&b, "!%s\t%s\n", r.code, strings.Join(strings.Split(strings.Join(r.words, ""), ""), " "))
		}
		// 表裡的數字鍵對應數字本身，這裡平常不收數字鍵。
		write(&b, slices.DeleteFunc(section["chardef"], func(r row) bool { return len(r.code) == 1 && strings.Contains("0123456789", r.code) }))
		if err := os.WriteFile(filepath.Join(out, "array30.tsv"), b.Bytes(), 0o644); err != nil {
			return err
		}
	}
	if dayi == "" {
		return nil
	}
	section, err := readCIN(dayi)
	if err != nil {
		return err
	}
	_, lm, err := datapack.OpenCompact(data)
	if err != nil {
		return err
	}
	// 兩碼的簡碼附在同碼的罕用字後面（「鈁鈴」），常用字提前，和一般大易輸入法一致。三、四碼的順序不動。
	for _, r := range section["chardef"] {
		for i := 1; len(r.code) == 2 && i < len(r.words); i++ {
			for j := i; j > 0 && lm.Uni(r.words[j]) > 3*max(lm.Uni(r.words[j-1]), 1e-9); j-- {
				r.words[j], r.words[j-1] = r.words[j-1], r.words[j]
			}
		}
	}
	var b bytes.Buffer
	write(&b, section["chardef"])
	return os.WriteFile(filepath.Join(out, "dayi4.tsv"), b.Bytes(), 0o644)
}

// importCangjie5 只留三代碼表裡有的字、三代沒有的碼。原檔每行是字、Tab、碼，前面有說明。
func importCangjie5(dir, path string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "cangjie3.tsv"))
	if err != nil {
		return err
	}
	third, err := zigen.ReadTable(raw)
	if err != nil {
		return err
	}
	if raw, err = os.ReadFile(path); err != nil {
		return err
	}
	words := map[string][]string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r", ""), "\n") {
		word, code, _ := strings.Cut(line, "\t")
		r, n := utf8.DecodeRuneInString(word)
		if n != len(word) || code == "" || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz") != "" {
			continue
		}
		if codes := third[r]; len(codes) > 0 && !slices.Contains(codes, code) && !slices.Contains(words[code], word) {
			words[code] = append(words[code], word)
		}
	}
	if len(words) == 0 {
		return fmt.Errorf("%s 沒有可以補的碼", path)
	}
	var b bytes.Buffer
	b.WriteString("# 倉頡五代和三代不同的碼：碼、Tab、這個碼的字。由 cmd/0c-zigen -import-cangjie5 產生，不要手改。\n")
	for _, code := range slices.Sorted(maps.Keys(words)) {
		fmt.Fprintf(&b, "%s\t%s\n", code, strings.Join(words[code], ""))
	}
	return os.WriteFile(filepath.Join(dir, "cangjie5.tsv"), b.Bytes(), 0o644)
}

type row struct {
	code  string
	words []string
}

func write(b *bytes.Buffer, rows []row) {
	slices.SortStableFunc(rows, func(a, b row) int { return strings.Compare(a.code, b.code) })
	for _, r := range rows {
		fmt.Fprintf(b, "%s\t%s\n", r.code, strings.Join(r.words, " "))
	}
}

// readCIN 讀各區段，把同一個碼的字收在一起。
func readCIN(path string) (map[string][]row, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string][]row{}
	at := map[string]int{}
	section := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r", ""), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 0 || line[0] == '#':
		case line[0] == '%':
			section = ""
			if len(f) == 2 && f[1] == "begin" {
				section = f[0][1:]
			}
		case section != "" && len(f) == 2:
			key := strings.ToLower(f[0])
			i, ok := at[section+" "+key]
			if !ok {
				i = len(out[section])
				at[section+" "+key] = i
				out[section] = append(out[section], row{code: key})
			}
			if r := &out[section][i]; !slices.Contains(r.words, f[1]) {
				r.words = append(r.words, f[1])
			}
		case section != "":
			return nil, fmt.Errorf("%s：讀不懂 %q", path, line)
		}
	}
	return out, nil
}
