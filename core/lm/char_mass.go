package lm

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const hanStart, hanEnd = 0x4e00, 0xa000

// CharMass 是單字與含這個字的詞的 unigram 總和，每個位置各計一次（#380）。
// 與 C 引擎一樣，依詞面順序以 float32 累加，只算基本漢字區，排除數字條件。
func CharMass(sys System, word string) float64 {
	ch, n := utf8.DecodeRuneInString(word)
	if n != len(word) || ch < hanStart || ch >= hanEnd {
		return 0
	}
	switch m := sys.(type) {
	case *Compact:
		return float64(m.charMass[ch-hanStart])
	case *Mem: // 測試用的小模型可以再加詞，查詢時才算。
		var mass float32
		for _, w := range slices.Sorted(maps.Keys(m.uni)) {
			if !strings.HasPrefix(w, "<#") {
				for range strings.Count(w, word) {
					mass += float32(m.uni[w])
				}
			}
		}
		return float64(mass)
	}
	return 0
}
