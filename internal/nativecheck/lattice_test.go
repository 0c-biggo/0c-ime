//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func (r *replay) checkLattice(keys string, hsu, tones bool, mask int, limit float64) {
	ys := zhuyin.ParseReading(keys)
	if tones {
		for i, y := range ys {
			ys[i] = zhuyin.Untone(y)
		}
	}
	lat := input.Exact{}.Expand(ys)
	if hsu {
		for i, y := range ys {
			if alts := layout.Hsu.Readings(y); len(alts) > 1 {
				lat[i] = []input.Hyp{{Syl: alts[0]}, {Syl: alts[1], Cost: layout.AltCost}}
			}
		}
	}
	var cfg fuzzy.Config
	for _, p := range fuzzy.Pairs() {
		if mask&(1<<p) != 0 {
			cfg = cfg.With(p, fuzzy.Select)
		}
	}
	lat = cfg.Widen(lat, ys, 0, len(ys))
	var want strings.Builder
	for _, row := range lat {
		for _, h := range row {
			fmt.Fprintf(&want, "%s:%.1f,", h.Syl, h.Cost)
		}
		want.WriteByte('|')
	}
	d := decode.Decoder{Lex: r.m.Source(), Score: r.m, Beam: 8, MaxCost: limit, Continue: .5, SeparateContinuation: true}
	d.CorrectionPenalty = r.m.CorrectionPenalty(ys, nil)
	d.CorrectionUsage = r.m.CorrectionUsage(ys)
	r.add(fmt.Sprintf("nbest\t%d,%d,%d,%g,8,8\t%s", 2*btoi(hsu), mask, btoi(tones), limit, keys), rankWant(&d, lat, 8))
	for _, prefix := range []bool{false, true} {
		path, score := d.Best(lat, nil, prefix)
		if math.IsInf(score, -1) {
			want.WriteString("none|")
			continue
		}
		fmt.Fprintf(&want, "%.7f", score)
		for _, g := range path {
			fmt.Fprintf(&want, "/%d-%d:%d:%s", g.Start, g.End, btoi(g.Partial), g.Word)
			if !tones {
				for j, y := range zhuyin.ParseReading(g.Matched) {
					if y != lat[g.Start+j][0].Syl {
						fmt.Fprintf(&want, ":%d=%s", g.Start+j, y)
					}
				}
			}
		}
		want.WriteByte('|')
	}
	for _, c := range d.CandidatesInContext(lat, 0, 1, nil, nil) {
		fmt.Fprintf(&want, "%s:%s:%.7f,", c.Entry.Surface, c.Entry.Reading[0], c.Score)
	}
	r.add(fmt.Sprintf("lattice\t%d,%d,%d,%g\t%s", 2*btoi(hsu), mask, btoi(tones), limit, keys), want.String())
}

func TestLatticePack(t *testing.T) {
	r, _ := packReplay(t)
	check := r.checkLattice
	for _, keys := range []string{"ㄘˋ", "ㄘˋ ㄋㄧˇ", "ㄟˋ ㄋㄧˇ ㄏㄠˇ", "ㄧ ㄘˋ", "ㄝˋ", "ㄥˋ", "ㄘˋ ㄧ ㄘˋ", strings.TrimSpace(strings.Repeat("ㄘˋ ", 32))} {
		check(keys, true, false, 0, 0)
	}
	for _, keys := range []string{"ㄋㄧ ㄏㄠ", "ㄎㄨㄥ ㄑㄧ", "ㄇㄚ", "ㄗㄞ ㄐㄧㄢ", "ㄒㄧㄥ ㄎㄨㄥ"} {
		check(keys, false, true, 0, 0)
	}
	// #462：不打聲調的音節超過 64 個字時，候選的右側只看整句解碼留下的那幾個（#305）。上面幾組都不到 64 個。
	for _, keys := range []string{"ㄗㄞ ㄧ", "ㄅㄨ ㄕ ㄧ", "ㄧ ㄐㄧ ㄕ ㄧ", "ㄓ ㄧ ㄐㄧㄝ"} {
		check(keys, false, true, 0, 0)
	}
	for _, keys := range []string{"ㄙˋ", "ㄔˋ", "ㄓㄞˋ ㄐㄧㄢˋ", "ㄒㄧㄣ ㄎㄨㄥ", "ㄓㄣ ㄔㄥˊ", "ㄕㄨㄥˋ", "ㄙㄣ ㄘㄣˊ", "ㄙㄣ ㄙㄣ ㄙㄣ"} {
		for _, limit := range []float64{1.2, 2.400000001} {
			check(keys, false, false, 15, limit)
		}
	}
	check("ㄗㄣ", false, true, 15, 2.400000001)
	check("ㄘˋ ㄟˋ", true, false, 15, 2.400000001)
	for mask := 0; mask < 16; mask++ {
		check("ㄗㄣ ㄘㄣ ㄙㄣ", false, false, mask, 2.400000001)
	}
	r.run()
}
