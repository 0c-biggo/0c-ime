package lm

import (
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// WordStartMass 對應 C 的 zc_lm_completions，累計指定單字開頭的二至四字詞的機率。
func (c *Compact) WordStartMass(head string) float64 {
	r, _ := utf8.DecodeRuneInString(head)
	b := c.bucket[r]
	var mass float64
	for i := b[0]; i < b[1]; i++ {
		if completion(c.word(int(i)), head) {
			mass += float64(c.uni[i])
		}
	}
	return mass
}

func (m *Mem) WordStartMass(head string) float64 {
	var mass float64
	for w, p := range m.uni {
		if completion(w, head) {
			mass += p
		}
	}
	return mass
}

func completion(word, head string) bool {
	tail, ok := strings.CutPrefix(word, head)
	if !ok || tail == "" {
		return false
	}
	n := 1
	for _, r := range tail {
		n++
		if n > 4 || !zhuyin.IsHan(r) {
			return false
		}
	}
	return true
}
