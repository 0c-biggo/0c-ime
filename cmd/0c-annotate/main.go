// 0c-annotate 替新詞標音，供人工審查。標準輸入每行一個詞或一段漢字，輸出 TSV：
// 詞、讀音、斷詞、讀音沒把握的落單字（附詞庫裡的讀法與次數）、同音詞（附詞頻）。
// 給了 -server 與 -data 時，再加一欄：現在照這個讀音打（統計選字、沒有前文），首選是什麼。
// 輸入行可以在詞後面用 tab 附上讀音，附了就照它打，不自己標。標不出來的詞後面各欄空白。標音方法同 0c-import 的 annotateNames。
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/compile"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/importer"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func main() {
	server := flag.String("server", "", "C 引擎路徑")
	data := flag.String("data", "", "現在的字典（配合 -server）")
	flag.Parse()
	first := func(string) string { return "" }
	if *server != "" {
		input, err := nativeinput.Open(*server, *data, "", nativeinput.Options{Layout: "standard", Replay: true})
		if err != nil {
			panic(err)
		}
		defer input.Close()
		// 前一個詞的提交不得影響下一個詞
		if _, err := input.Do(proto.Request{Type: proto.Pause, On: true}); err != nil {
			panic(err)
		}
		first = func(reading string) string {
			for _, s := range zhuyin.ParseReading(reading) {
				for _, c := range eval.Symbols(s) {
					if _, err := input.Do(proto.Request{Type: proto.Symbol, Symbol: string(c)}); err != nil {
						panic(err)
					}
				}
			}
			r, err := input.Do(proto.Request{Type: proto.Commit})
			if err != nil {
				panic(err)
			}
			return r.Commit
		}
	}
	auto := []string{"moi-places", "twse", "moe-schools", "nhi-hospitals", "moi-villages", "gov-agencies"}
	d, _, err := compile.Load("data")
	if err != nil {
		panic(err)
	}
	all := d.Words
	drop := map[string]bool{}
	for _, a := range auto {
		drop[a] = true
	}
	d.Words = nil
	for _, w := range all {
		for _, o := range w.Origins {
			if !drop[o] {
				d.Words = append(d.Words, w)
				break
			}
		}
	}
	d.Reach = nil
	o := compile.DefaultOptions()
	o.Unigram = "mcbopomofo"
	o.Bigram = ""
	res := compile.Build(d, o)
	if len(res.Errors) > 0 {
		panic(fmt.Sprint(res.Errors[:1]))
	}
	rd := eval.NewReader(res.Lexicon, res.LM)
	in := importer.WordInternalReadings(d.Words, auto...)
	// 同音詞索引：只看 primary/common 的多字詞；詞頻取 0c_collect
	homo := map[string][]string{}
	seen := map[string]bool{}
	res.Lexicon.All(func(e lexicon.Entry) {
		if e.Correction || len(e.Reading) < 2 || e.PRW < 0.05 {
			return
		}
		p := make([]string, len(e.Reading))
		for i, s := range e.Reading {
			p[i] = string(s)
		}
		k := strings.Join(p, " ")
		if !seen[k+e.Surface] {
			seen[k+e.Surface] = true
			homo[k] = append(homo[k], e.Surface)
		}
	})
	cnt := d.Counts["0c_collect"]
	sc := bufio.NewScanner(os.Stdin)
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	for sc.Scan() {
		n, given, _ := strings.Cut(strings.TrimSpace(sc.Text()), "\t")
		if given != "" {
			fmt.Fprintf(w, "%s\t%s\t\t\t\t%s\n", n, given, first(given))
			continue
		}
		r, segs, ok := rd.Segment(n)
		if !ok {
			fmt.Fprintf(w, "%s\t\t\t\t\t\n", n)
			continue
		}
		parts := make([]string, len(r))
		for i, s := range r {
			parts[i] = string(s)
		}
		var single []bool
		for _, x := range segs {
			k := len([]rune(x))
			for range k {
				single = append(single, k == 1)
			}
		}
		parts = in.Fix(n, parts, single)
		// 落單字：採用的讀音在多字詞裡不到九成就算歧義
		var amb []string
		for i, c := range []rune(n) {
			if !single[i] {
				continue
			}
			m := in[string(c)]
			t := 0
			for _, v := range m {
				t += v
			}
			if t == 0 {
				amb = append(amb, string(c)+"?")
			} else if float64(m[parts[i]]) < 0.9*float64(t) {
				type kv struct {
					y string
					v int
				}
				var a []kv
				for y, v := range m {
					a = append(a, kv{y, v})
				}
				sort.Slice(a, func(i, j int) bool { return a[i].v > a[j].v })
				s := string(c)
				for j, x := range a {
					if j < 3 {
						s += fmt.Sprintf(" %s:%d", x.y, x.v)
					}
				}
				amb = append(amb, s)
			}
		}
		k := strings.Join(parts, " ")
		hs := homo[k]
		sort.Slice(hs, func(i, j int) bool { return cnt[hs[i]] > cnt[hs[j]] })
		var h []string
		for i, x := range hs {
			if i < 3 && x != n {
				h = append(h, fmt.Sprintf("%s:%.0f", x, cnt[x]))
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", n, k, strings.Join(segs, "|"), strings.Join(amb, ";"), strings.Join(h, " "), first(k))
	}
}
