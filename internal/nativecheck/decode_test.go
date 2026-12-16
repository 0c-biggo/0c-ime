//go:build nativecheck && !nativegolden

package nativecheck

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

func TestDecodePack(t *testing.T) {
	dir := os.Getenv("ZC_NATIVE_DATA")
	if dir == "" {
		t.Skip("未指定完整資料包")
	}
	eng, err := datapack.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	compareDecoder(t, eng.Lex.(*lexicon.Compact), eng.LM.(*lm.Compact))
}

func compareDecoder(t *testing.T, lex *lexicon.Compact, sys *lm.Compact) {
	dir := t.TempDir()
	dict, model := filepath.Join(dir, "lexicon.bin"), filepath.Join(dir, "lm.bin")
	if err := os.WriteFile(dict, lex.Encode(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, sys.Encode(), 0600); err != nil {
		t.Fatal(err)
	}
	var in bytes.Buffer
	type result struct {
		score      float64
		bigram     float64
		path       string
		candidates []decode.Candidate
		window     bool
		usage      []float64
	}
	var want []result
	probe := func(left, right string) {
		fmt.Fprintf(&in, "?\t%s\t%s\n", left, right)
		want = append(want, result{score: sys.Uni(right), bigram: sys.Bi(left, right), path: strconv.Itoa(btoi(sys.HasLeft(left)))})
	}
	probe("沒這個前詞", "沒這個詞")
	// 小模型全查，正式模型取遍及整張詞對表的樣本。
	stride := max(1, sys.Bigrams()/2000)
	index := 0
	sys.EachBigram(func(left, right string, p float64) {
		if index%stride == 0 {
			probe(left, right)
		}
		index++
	})
	probes := len(want)
	m := personal.NewModel(lex, sys)
	d := decode.Decoder{Lex: lex, Score: m, Continue: .5, SeparateContinuation: true}
	var sentences, partials, windows, candidates, completions, extended int
	sentence := func(s []zhuyin.Syllable, left string, beam int) {
		d.CorrectionPenalty = m.CorrectionPenalty(s, nil)
		d.CorrectionUsage = m.CorrectionUsage(s)
		d.Left = left
		d.Beam = beam
		lat := input.Exact{}.Expand(s)
		var keys strings.Builder
		for _, y := range s {
			keys.WriteString(layout.Standard.Keys(y))
		}
		completion := func(mode byte, c decode.Completion, ok bool) {
			fmt.Fprintf(&in, "%c%d\t%s\t%s\n", mode, beam, left, keys.String())
			var expected result
			if ok {
				expected.score = c.Conf
				expected.path = c.Entry.Surface + " " + zhuyin.Key(c.Entry.Reading)
				if mode == 'H' {
					extended++
				}
			}
			completions++
			want = append(want, expected)
		}
		for _, prefix := range []bool{false, true} {
			path, score := d.Best(lat, nil, prefix)
			if prefix {
				in.WriteByte('P')
			}
			fmt.Fprintf(&in, "%d\t%s\t%s\n", beam, left, keys.String())
			var segs strings.Builder
			for _, g := range path {
				if g.Partial {
					partials++
				}
				fmt.Fprintf(&segs, "\t%d-%d:%d:%d:%s", g.Start, g.End, btoi(g.Partial), btoi(g.Correction), g.Word)
			}
			want = append(want, result{score: score, path: strings.TrimPrefix(segs.String(), "\t")})
			if prefix && len(path) > 0 {
				c, ok := d.Complete(lat, path)
				completion('D', c, ok)
			}
		}
		c, ok := d.CompleteHomophones(lat, max(0, len(s)-2), d.InitialLeft())
		completion('H', c, ok)
		sentences++
		window := func(start, end int) {
			cs := d.CandidatesInContext(lat, start, end-start, nil, nil)
			fmt.Fprintf(&in, "C%d,%d,%d\t%s\t%s\n", beam, start, end, left, keys.String())
			want = append(want, result{window: true, candidates: cs})
			windows++
			candidates += len(cs)
		}
		if len(s) > 0 {
			start := sentences % len(s)
			window(start, start+1)
			if len(s) > 1 {
				window(0, 2)
			}
			if sentences <= 50 && len(s) > 1 {
				window(0, 1)
				window(len(s)-1, len(s))
			}
		}
	}
	for _, r := range []string{"", "ㄅㄩˇ", "ㄊㄨㄥˊ", "ㄣ ㄣ", "ㄕˋ ㄕˋ", "ㄎㄢˋ ㄎㄢˋ", "ㄍㄨㄛ ㄍㄨㄛ",
		"ㄋㄧˇ ㄏㄠˇ", "ㄧㄣ ㄍㄞ", "ㄨㄛˇ ㄒㄧㄤˇ ㄎㄢˋ ㄈㄥ ㄐㄧㄥˇ",
		"ㄎㄨㄥ ㄑㄧˋ", "ㄗㄞˋ ㄐㄧㄢˋ", "ㄋㄧˇ", "ㄒㄧㄥ", "ㄏㄢˇ", "ㄅㄩˇ ㄐㄧㄥˇ", "ㄐㄧㄥˇ ㄅㄩˇ", "ㄇㄚˊ ㄆㄛˊ", "ㄒㄧㄠˇ ㄌㄨㄥˊ",
		"ㄨㄛˇ ㄒㄧㄤˇ ㄔ ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ", strings.Repeat("ㄔㄤˊ ", 9), strings.Repeat("ㄐㄧㄥˇ ", 64)} {
		for _, left := range []string{"", "看"} {
			sentence(zhuyin.ParseReading(r), left, 8)
		}
	}
	rng := rand.New(rand.NewSource(415))
	var sample []lexicon.Entry
	seen := 0
	lex.All(func(e lexicon.Entry) {
		seen++
		if len(sample) < 3000 {
			sample = append(sample, e)
		} else if j := rng.Intn(seen); j < len(sample) {
			sample[j] = e
		}
	})
	for i := range 1500 {
		var s []zhuyin.Syllable
		for range 1 + rng.Intn(4) {
			s = append(s, sample[rng.Intn(len(sample))].Reading...)
		}
		left := ""
		if i%2 == 1 {
			left = sample[rng.Intn(len(sample))].Surface
		}
		sentence(s, left, []int{0, 1, 8}[i%3])
	}
	for _, s := range zhuyin.Inventory() {
		for tone := 1; tone <= 5; tone++ {
			y := s.WithTone(tone)
			if len(lex.Exact([]zhuyin.Syllable{y})) > 0 {
				sentence([]zhuyin.Syllable{y, y}, "", 8)
			}
		}
	}
	before := sentences
	d.Lex = m.Source()
	exerciseLearning(t, lex, m, sentence, func(command string, usage ...float64) {
		in.WriteString(command + "\n")
		want = append(want, result{usage: usage})
	})
	t.Logf("其中 %d 組重播個人學習與重設", sentences-before)
	cmd := driver(t, "decode", model, dict)
	queries := strings.Split(in.String(), "\n")
	cmd.Stdin = &in
	var driverErr bytes.Buffer
	cmd.Stderr = &driverErr
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, driverErr.String())
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != len(want)+1 || lines[0] != fmt.Sprint(sys.Words(), " ", sys.Bigrams()) {
		t.Fatalf("unexpected output: %d lines, header %q", len(lines), lines[0])
	}
	compare := func(i int, raw string, expected float64) {
		if !scoreEqual(raw, expected, false) {
			t.Fatalf("%q: C %q Go %g", queries[i], raw, expected)
		}
	}
	for i, r := range want {
		if r.usage != nil {
			fields := strings.Split(lines[i+1], "\t")
			if len(fields) != len(r.usage) {
				t.Fatalf("usage %q: %s", queries[i], lines[i+1])
			}
			for j, x := range r.usage {
				compare(i, fields[j], x)
			}
			continue
		}
		if r.window {
			fields := strings.Split(lines[i+1], "\t")
			if fields[0] != strconv.Itoa(len(r.candidates)) || len(fields) != len(r.candidates)+1 {
				t.Fatalf("%q: C %s 筆，Go %d 筆", queries[i], fields[0], len(r.candidates))
			}
			for j, c := range r.candidates {
				raw, entry, _ := strings.Cut(fields[j+1], ":")
				e := c.Entry
				expected := fmt.Sprintf("%d:%d:%s", btoi(e.Rare), btoi(e.Correction), e.Surface)
				if entry != expected {
					t.Fatalf("%q 第 %d 個候選 C %q Go %q", queries[i], j+1, entry, expected)
				}
				compare(i, raw, c.Score)
			}
			continue
		}
		score, path, _ := strings.Cut(lines[i+1], "\t")
		compare(i, score, r.score)
		if i < probes {
			bi, has, _ := strings.Cut(path, "\t")
			// 256 個量化值以 amd64 的 Go 實作為準。末位差異也會改變同分候選順序。
			if !scoreEqual(bi, r.bigram, runtime.GOARCH == "amd64") {
				t.Fatalf("%q: C %q Go %g", queries[i], bi, r.bigram)
			}
			path = has
		}
		if path != r.path {
			t.Fatalf("%q: C %q Go %q", queries[i], path, r.path)
		}
	}
	if partials == 0 {
		t.Fatal("未測到前綴勝出")
	}
	if extended == 0 {
		t.Fatal("未測到同音補全")
	}
	t.Logf("%d 次補全查詢，%d 次找到同音延伸詞", completions, extended)
	t.Logf("%d 個詞，%d 組詞對，%d 次機率查詢，%d 組整句與前綴對照，%d 次前綴勝出，%d 個視窗共 %d 項候選", sys.Words(), sys.Bigrams(), probes, sentences, partials, windows, candidates)
}
