package compile

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 數字搭配以專用前詞存入原有 bigram 區。條件只參與查表，不加入詞庫或一般詞對剪枝。
func addNumberContext(path string, uni map[string]float64, bi map[[2]string]float64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	totals := map[string]uint64{}
	sums := map[string]uint64{}
	han := func(s string) bool { r, n := utf8.DecodeRuneInString(s); return n == len(s) && zhuyin.IsHan(r) }
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		s := sc.Text()
		if s == "" || s[0] == '#' {
			continue
		}
		cols := strings.Split(s, "\t")
		if len(cols) != 4 || !(han(cols[0]) || len(cols[0]) == 1 && strings.Contains("-1234ABCD", cols[0])) || !han(cols[1]) {
			return fmt.Errorf("%s:%d：需要條件、漢字、次數、總次數", path, line)
		}
		left, right := cols[0], cols[1]
		n, e1 := strconv.ParseUint(cols[2], 10, 64)
		total, e2 := strconv.ParseUint(cols[3], 10, 64)
		if e1 != nil || e2 != nil || n == 0 || n > total || sums[left] > total-n || totals[left] != 0 && totals[left] != total {
			return fmt.Errorf("%s:%d：次數或總次數不符", path, line)
		}
		totals[left] = total
		sums[left] += n
		if uni[right] == 0 {
			continue
		}
		key := [2]string{"<#" + left + ">", right}
		if _, ok := bi[key]; ok {
			return fmt.Errorf("%s:%d：重複搭配 %s→%s", path, line, left, right)
		}
		uni[key[0]] = 1e-12
		bi[key] = float64(n) / float64(total)
	}
	return sc.Err()
}
