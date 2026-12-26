package zigen

import (
	"fmt"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/tables"
)

// 行列與大易整份照碼表，不經過字典。打法的欄位見 docs/zigen-tables.md。
const (
	quickMark = "!" // 行列簡碼在 array30.tsv 與引擎詞庫裡的前綴
	emptySlot = "□" // 簡碼的空格
)

var arrayNames = names("abcdefghijklmnopqrstuvwxyz.,/;",
	"1- 5v 3v 3- 3^ 4- 5- 6- 8^ 7- 8- 9- 7v 6v 9^ 0^ 1^ 4^ 2- 5^ 7^ 4v 2^ 2v 6^ 1v 9v 8v 0v 0-")

// 大易的字根名稱照鍵盤上印的字。
var dayiNames = names("1234567890qwertyuiopasdfghjkl;zxcvbnm,./",
	"言 牛 目 四 王 車 田 八 足 金 石 山 一 工 糸 火 艸 木 口 耳 人 革 日 土 手 鳥 月 立 女 虫 心 水 鹿 禾 馬 魚 雨 力 舟 竹")

func names(keys, list string) map[string]string {
	out := map[string]string{}
	for i, name := range strings.Fields(list) {
		out[keys[i:i+1]] = name
	}
	return out
}

// rows 讀 .tsv：每行是碼、Tab、以空格分開的字。
func rows(raw []byte) ([][2]string, error) {
	var out [][2]string
	for n, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		code, words, ok := strings.Cut(line, "\t")
		if !ok || code == "" || strings.TrimSpace(words) == "" {
			return nil, fmt.Errorf("碼表第 %d 行格式不符：%q", n+1, line)
		}
		for _, w := range strings.Fields(words) {
			out = append(out, [2]string{code, w})
		}
	}
	return out, nil
}

// Array 是行列 30。一、二碼先列簡碼；接數字是符號表的碼（w1）時，那一格簡碼按不到，不列。
func Array(raw []byte) (*tables.Builtin, error) {
	list, err := rows(raw)
	if err != nil {
		return nil, err
	}
	symbols := map[string]bool{}
	for _, r := range list {
		if r[0][0] != quickMark[0] && strings.ContainsAny(r[0], "0123456789") {
			symbols[r[0]] = true
		}
	}
	slot := map[string]int{}
	for i, r := range list {
		code, ok := strings.CutPrefix(r[0], quickMark)
		if !ok {
			continue
		}
		if slot[code]++; slot[code] > 10 {
			return nil, fmt.Errorf("簡碼 %s 超過十格", code)
		}
		if symbols[code+fmt.Sprint(slot[code]%10)] {
			list[i][1] = emptySlot
		}
	}
	return &tables.Builtin{Kind: "array", Title: "行列", SelectionKeys: "1234567890", Names: arrayNames, Rows: list,
		Behavior: tables.Behavior{Space: "page", Quick: quickMark, Symbols: "0123456789"}}, nil
}

// Dayi 是大易四碼。symbols 是 = 開頭的符號碼、兩碼的標點和直接送出的標點／地址鍵。
func Dayi(raw, symbols []byte) (*tables.Builtin, error) {
	list, err := rows(raw)
	if err != nil {
		return nil, err
	}
	marks, err := rows(symbols)
	if err != nil {
		return nil, err
	}
	return &tables.Builtin{Kind: "dayi", Title: "大易", SelectionKeys: ` '[]-\^&*(`, Names: dayiNames, Rows: append(list, marks...),
		Behavior: tables.Behavior{Space: "list", Symbols: "=", Direct: "'[]-\\`"}}, nil
}
