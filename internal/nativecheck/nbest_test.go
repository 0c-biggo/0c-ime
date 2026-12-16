//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func rankWant(d *decode.Decoder, lat input.Lattice, k int) string {
	var out strings.Builder
	for _, prefix := range []bool{false, true} {
		rows, _ := d.NBest(lat, nil, prefix, k)
		for _, h := range rows {
			fmt.Fprintf(&out, "%s:%.7f:%d%d", h.Text, h.LogScore, btoi(h.NonWordRepeat), btoi(h.WeakPrefix))
			for _, s := range h.Segments {
				fmt.Fprintf(&out, "/%d-%d:%d%d:%s", s.Start, s.End, btoi(s.Partial), btoi(s.Correction), s.Word)
			}
			out.WriteByte(',')
		}
		out.WriteByte('|')
	}
	return out.String()
}

func TestNBestPack(t *testing.T) {
	r, _ := packReplay(t)
	check := func(keys string, beam, k int) {
		d := decode.Decoder{Lex: r.m.Source(), Score: r.m, Beam: beam, Continue: .5, SeparateContinuation: true}
		lat := input.Exact{}.Expand(zhuyin.ParseReading(keys))
		r.add(fmt.Sprintf("nbest\t0,0,0,0,%d,%d\t%s", beam, k, keys), rankWant(&d, lat, k))
	}
	for _, s := range []string{
		"ㄣ ㄣ", "ㄣ ㄣ ㄩㄢˋ", "ㄣ ㄣ ㄣ ㄣ", "ㄕˋ ㄕˋ", "ㄕㄚ ㄕㄚ", "ㄐㄧˋ ㄐㄧˋ ㄐㄧˋ",
		"ㄏㄢˇ ㄏㄢˇ", "ㄊㄞˊ ㄅㄟˇ", "ㄋㄧˇ ㄏㄠˋ", "ㄋㄧˇ ㄏㄠˇ", "ㄎㄨㄥ ㄑㄧˋ", "ㄨㄛˇ ㄏㄣˇ ㄏㄠˇ",
		"ㄊㄚ ㄇㄣ˙", "ㄅㄚˋ ㄅㄚˋ", "ㄋㄧˇ ㄒㄧㄥ", "ㄨㄛˇ ㄒㄧㄤˇ ㄔ ㄉㄡˋ ㄈㄨˇ",
		"ㄓㄜˋ ㄍㄜ˙", "ㄕㄜˊ ㄇㄛ˙", "ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ", "ㄅㄧˋ ㄒㄩ", "ㄙㄣ ㄙㄣ ㄙㄣ",
		strings.TrimSpace(strings.Repeat("ㄊㄨㄥˊ ", 32)),
	} {
		check(s, 8, 8)
	}
	rng := rand.New(rand.NewSource(415))
	pool := strings.Fields("ㄣ ㄊㄚ ㄇㄣ˙ ㄎㄨㄥ ㄑㄧˋ ㄗㄞˋ ㄐㄧㄢˋ ㄊㄨㄥˊ ㄋㄧˇ ㄏㄠˇ ㄒㄧㄥ ㄏㄢˇ ㄕˋ")
	for i := 0; i < 80; i++ {
		ys := make([]string, 1+rng.Intn(7))
		for j := range ys {
			ys[j] = pool[rng.Intn(len(pool))]
		}
		check(strings.Join(ys, " "), []int{0, 1, 8}[i%3], []int{1, 2, 8, 16}[i%4])
	}
	r.run()
}
