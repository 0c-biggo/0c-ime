package corpus

import (
	"fmt"
	"io"
	"sort"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// NumberCounts 保留阿拉伯數字兩側的漢字，不保留數值或完整句子。
// 右字按數字長度（4 代表至少四位）及左字分別統計，左字本身另記在 "-"。
// A..D 是相同位數中，右字後沒有再接漢字或數字的子集。
type NumberCounts map[rune]map[rune]uint64

func (c NumberCounts) add(key, word rune, n uint64) {
	if c[key] == nil {
		c[key] = make(map[rune]uint64)
	}
	c[key][word] += n
}

func (c NumberCounts) Merge(other NumberCounts) {
	for k, row := range other {
		for r, n := range row {
			c.add(k, r, n)
		}
	}
}

func (c NumberCounts) Add(s string) {
	for i := 0; i < len(s); {
		if s[i] < '0' || s[i] > '9' {
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		a, b := start, i
		if a > 0 && s[a-1] == ' ' {
			a--
		}
		if b < len(s) && s[b] == ' ' {
			b++
		}
		l, _ := utf8.DecodeLastRuneInString(s[:a])
		r, _ := utf8.DecodeRuneInString(s[b:])
		// 型號（A4）、小數、千分位不算獨立整數。
		if a == start && (l >= 'A' && l <= 'Z' || l >= 'a' && l <= 'z' || (l == '.' || l == ',') && a >= 2 && s[a-2] >= '0' && s[a-2] <= '9') {
			continue
		}
		if !zhuyin.IsHan(r) {
			continue
		}
		width := rune(min(i-start, 4))
		c.add('0'+width, r, 1)
		// 「3 比 2」和「3 筆資料」都不能當作停在單字的例子。
		end := b + utf8.RuneLen(r)
		if end < len(s) && s[end] == ' ' {
			end++
		}
		next, _ := utf8.DecodeRuneInString(s[end:])
		if !zhuyin.IsHan(next) && !(next >= '0' && next <= '9') {
			c.add('A'+width-1, r, 1)
		}
		if zhuyin.IsHan(l) {
			c.add(l, r, 1)
			c.add('-', l, 1)
		}
	}
}

// Write 只留有足夠觀察的組合，分母仍包括低頻右字。
func (c NumberCounts) Write(w io.Writer, minCount uint64) error {
	if _, err := fmt.Fprintln(w, "# 0c_collect train，0c-corpus -number-context。條件（1..4 位數、A..D 同位數單字結尾、左字、- 為統計左字）\t漢字\t次數\t該條件總次數"); err != nil {
		return err
	}
	var rows []string
	for k, row := range c {
		var total uint64
		for _, n := range row {
			total += n
		}
		for r, n := range row {
			if n >= minCount {
				rows = append(rows, fmt.Sprintf("%c\t%c\t%d\t%d\n", k, r, n, total))
			}
		}
	}
	sort.Strings(rows)
	for _, line := range rows {
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
	}
	return nil
}
