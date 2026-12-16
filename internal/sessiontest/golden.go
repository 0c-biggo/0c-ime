package sessiontest

import (
	"math"
	"math/rand"
	"slices"
	"strings"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// GoldenSession 是亂數詞庫（同 core/decode 的 plain_golden_test：常用音節的單字與 2–4 字詞）。
func GoldenSession() (*lexicon.Mem, *lm.Mem, []lexicon.Entry) {
	rng := rand.New(rand.NewSource(51))
	bases := zhuyin.Inventory()
	slices.Sort(bases)
	var syls []zhuyin.Syllable
	for _, b := range bases {
		if len(syls) == 120 {
			break
		}
		if rng.Intn(4) == 0 {
			syls = append(syls, b.WithTone(1+rng.Intn(5)))
		}
	}
	lex, sys := lexicon.NewMem(), lm.NewMem()
	var words, singles []lexicon.Entry
	char := 0x4E00
	add := func(surface string, reading []zhuyin.Syllable) lexicon.Entry {
		e := lexicon.Entry{Surface: surface, Reading: reading, PRW: []float64{1, 1, 0.5}[rng.Intn(3)]}
		lex.Add(e)
		sys.SetUni(surface, math.Exp(-4-8*rng.Float64()))
		words = append(words, e)
		return e
	}
	for _, y := range syls {
		for range 1 + rng.Intn(3) {
			singles = append(singles, add(string(rune(char)), []zhuyin.Syllable{y}))
			char++
		}
	}
	for range 1500 {
		n := 2 + rng.Intn(3)
		var surface strings.Builder
		var reading []zhuyin.Syllable
		for range n {
			s := singles[rng.Intn(len(singles))]
			surface.WriteString(s.Surface)
			reading = append(reading, s.Reading...)
		}
		add(surface.String(), reading)
	}
	for range 3000 {
		a, b := words[rng.Intn(len(words))], words[rng.Intn(len(words))]
		sys.SetBi(a.Surface, b.Surface, math.Exp(-1-5*rng.Float64()))
	}
	return lex, sys, words
}
