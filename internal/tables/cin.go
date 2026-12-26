package tables

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/traditionalchinese"
)

// parseCIN 讀 .cin。各家程式寫出來的差異很多，所以只認區段與「碼、空白、字」，不認得的宣告一律略過；
// 沒有 %chardef 區段，或區段裡多半不是這個樣子，才算讀不懂。
func parseCIN(kind string, data []byte) (*Table, error) {
	text, err := decodeText(kind, data)
	if err != nil {
		return nil, err
	}
	t := &Table{Names: map[string]string{}}
	b := newBuilder(kind)
	titles := map[string]string{}
	var section, selection string
	var rows [][2]string // %chardef 的碼與內容
	noted := 0           // 內容後面有說明的行數
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	for line := range strings.SplitSeq(text, "\n") {
		field, rest := cut(line)
		if field == "" {
			continue
		}
		// 「%」「#」也可能是字根鍵：宣告過的在 %chardef 裡當成碼，不當成宣告或註解。
		directive := ""
		if field[0] == '%' && (section != "chardef" || t.Names["%"] == "" || strings.EqualFold(field, "%chardef")) {
			directive = strings.ToLower(field[1:])
		}
		switch {
		case directive != "" && strings.EqualFold(rest, "begin"):
			section = directive
		case directive != "" && strings.EqualFold(rest, "end"):
			section = ""
		case section == "keyname":
			if key, ok := foldCode(field); ok && len(key) == 1 && t.Names[key] == "" && printable(rest) && len(rest) <= maxName && !comment(field, rest, true) {
				t.Names[key] = rest
			}
		case section == "chardef":
			if directive != "" || comment(field, rest, t.Names["#"] != "") {
				continue
			}
			rows = append(rows, [2]string{field, rest})
			if withoutNote(rest) != rest {
				noted++
			}
		case section != "":
			// %quick、%symboldef、%phrase 等：不是一般的碼。
		case directive == "selkey":
			selection = rest
		case directive != "" && printable(rest):
			titles[directive] = rest
		}
	}
	for _, r := range rows {
		if noted*2 > len(rows) { // 整份都在行尾加說明的碼表才去掉：片語裡也可能有「 # 」
			r[1] = withoutNote(r[1])
		}
		b.add(r[0], r[1])
	}
	if t.entries, err = b.finish(); err != nil {
		return nil, err
	}
	t.SelectionKeys = selectionKeys(selection)
	for _, key := range []string{"cname", "tcname", "prompt", "ename"} {
		if t.Title == "" && utf8.RuneCountInString(titles[key]) <= maxTitle {
			t.Title = titles[key]
		}
	}
	return t, nil
}

const (
	maxName  = 15 // 字根名稱的位元組數，引擎放得下的長度；更長的不收，顯示大寫字母
	maxTitle = 40 // 碼表名稱的字數
)

// cut 把一行分成第一欄與後面的內容。後面的內容可以有空格（片語），但 tab 之後是另一欄（例如字頻），不收。
// 只把 ASCII 空白當分隔：全形空格是可以打出來的字。
func cut(line string) (field, rest string) {
	const blank = " \t\v\f"
	line = strings.Trim(line, blank)
	i := strings.IndexAny(line, blank)
	if i < 0 {
		return line, ""
	}
	rest = strings.TrimLeft(line[i:], blank)
	rest, _, _ = strings.Cut(rest, "\t")
	return line[:i], strings.TrimRight(rest, blank)
}

// withoutNote 去掉行尾的「 # 說明」。
func withoutNote(rest string) string {
	if i := strings.Index(rest, " # "); i > 0 {
		return strings.TrimRight(rest[:i], " ")
	}
	return rest
}

// comment：這一行是不是註解。「# ＃」是資料，「# 說明」是註解；「#8 …」要看「#」有沒有宣告成字根鍵。
func comment(field, rest string, declared bool) bool {
	if field == "#" {
		return utf8.RuneCountInString(rest) != 1
	}
	return field[0] == '#' && !declared
}

// decodeText 轉成 UTF-8：看 BOM，再看內容是不是正確的 UTF-8，都不是就當 Big5（含 CP950）。%encoding 常常跟實際
// 不符，不看。夾了幾個壞字的 UTF-8 檔案也要認得，所以兩種都有錯時取錯得少的。
func decodeText(kind string, data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\xef\xbb\xbf")):
		return string(data[3:]), nil
	case bytes.HasPrefix(data, []byte("\xff\xfe")):
		return decodeUTF16(data[2:], binary.LittleEndian), nil
	case bytes.HasPrefix(data, []byte("\xfe\xff")):
		return decodeUTF16(data[2:], binary.BigEndian), nil
	case utf8.Valid(data):
		return string(data), nil
	}
	big5, err := traditionalchinese.Big5.NewDecoder().Bytes(data) // 轉不出來的字是 U+FFFD，不回錯誤
	if err != nil {
		return "", unreadable(kind)
	}
	failed := bytes.Count(big5, []byte("\uFFFD"))
	if failed >= strings.Count(strings.ToValidUTF8(string(data), "\uFFFD"), "\uFFFD") {
		return string(data), nil
	}
	if !plausibleBig5(data, failed) && bytes.Contains(data, []byte("%chardef")) {
		return "", errorf("這個碼表的文字不是 UTF-8 或 Big5 編碼，請先另存成 UTF-8 再匯入。")
	}
	return string(big5), nil
}

// plausibleBig5 擋下 GB2312、GBK 的碼表：它們當 Big5 大多也轉得出字，但整份是錯字。Big5 的碼表有四成左右的字
// 第二個位元組小於 0x7F（量過 31 份公開碼表），GB2312 一個也沒有；GBK 則有兩成以上轉不出來。
func plausibleBig5(data []byte, failed int) bool {
	chars, low := 0, 0
	for i := 0; i+1 < len(data); i++ {
		if data[i] > 0x80 && data[i+1] >= 0x40 {
			if chars++; data[i+1] < 0x7f {
				low++
			}
			i++
		}
	}
	return chars < 50 || low*10 > chars && failed*20 <= chars
}

func decodeUTF16(b []byte, order binary.ByteOrder) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = order.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units))
}
