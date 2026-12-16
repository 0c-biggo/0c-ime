// 0c-personal-sim 模擬一位使用者的打字歷史，再量學到的個人資料對之後文字與一般文字的影響（#218）。
//
// 歷史文字逐句以注音打完；與參考答案不同時，模擬使用者把游標移到第一個打錯的詞、開候選、選對的詞，
// 直到整句正確（或改不動）才提交，學習照常進行。-miss 是「沒注意到錯字、直接送出」的句子比例，
// 用來模擬沒改就送出的錯字被學進去（#218 的第三點）。每 -per-day 句把時鐘往後推一天，衰減照常。
//
// 打完歷史後，以學到的個人資料（暫停學習）逐句重打 -cases 的文字，依類別統計整句正確率；
// -save-user 另存學到的個人資料（含使用者文字，只留本機）。同一份輸入、同一個 -seed 結果可重現。
//
// 只用統計選字：神經選字由宿主提供，不在這裡。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"sort"
	"strings"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

type kase struct{ Cat, Text string }

func readCases(path string) ([]kase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []kase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		cat, text, ok := strings.Cut(line, "\t")
		if !ok {
			cat, text = "history", line
		}
		if text != "" {
			out = append(out, kase{cat, text})
		}
	}
	return out, sc.Err()
}

// user 是在一個會學習的 session 上打字、改錯的模擬使用者。
type user struct {
	e      *nativeinput.Evaluator
	reader eval.Reader
	// 統計
	sentences, typed, clean, picks, unfixed, missed int
}

func (u *user) do(r proto.Request) proto.Snapshot {
	return u.e.Do(r)
}

func (u *user) typeSyllable(y zhuyin.Syllable) proto.Snapshot {
	var snap proto.Snapshot
	for _, r := range eval.Symbols(y) {
		snap = u.do(proto.Request{Type: proto.Symbol, Symbol: string(r)})
	}
	return snap
}

// pick 在游標 start 開長度 n 的候選，找到 word 就選它。
func (u *user) pick(start, n int, word string) bool {
	u.do(proto.Request{Type: proto.Cursor, To: start})
	snap := u.do(proto.Request{Type: proto.Candidates, Length: n})
	c := snap.Candidates
	if c == nil || c.Start != start || c.Length != n {
		u.do(proto.Request{Type: proto.Close})
		return false
	}
	for page := 0; page < c.Pages; page++ {
		if page > 0 {
			snap = u.do(proto.Request{Type: proto.Page, Index: page})
			c = snap.Candidates
			if c == nil {
				return false
			}
		}
		for _, it := range c.Items {
			if it.Text == word {
				u.do(proto.Request{Type: proto.Select, Index: it.ID})
				return true
			}
		}
	}
	u.do(proto.Request{Type: proto.Close})
	return false
}

// write 打一句、依需要改錯後提交。miss 為真時看到錯字也直接送出。
func (u *user) write(text string, miss bool) {
	syls, words, ok := u.reader.Segment(text)
	if !ok {
		return
	}
	u.sentences++
	var snap proto.Snapshot
	for _, y := range syls {
		snap = u.typeSyllable(y)
	}
	u.typed += len(syls)
	want := []rune(text)
	if snap.Text() == text {
		u.clean++
	} else if miss {
		u.missed++
	} else {
		for round := 0; round < 2*len(words) && snap.Text() != text; round++ {
			got := []rune(snap.Text())
			fixed := false
			for pos, k := 0, 0; k < len(words); k++ {
				n := len([]rune(words[k]))
				if len(got) < pos+n || string(got[pos:pos+n]) != words[k] {
					fixed = u.pick(pos, n, words[k])
					if !fixed && n > 1 { // 整詞找不到：逐字改
						for i := pos; i < pos+n; i++ {
							if i >= len(got) || got[i] != want[i] {
								fixed = u.pick(i, 1, string(want[i])) || fixed
							}
						}
					}
					if fixed {
						u.picks++
					}
					break
				}
				pos += n
			}
			snap = u.do(proto.Request{Type: proto.Cursor, To: len(syls)})
			if !fixed {
				break
			}
		}
		if snap.Text() != text {
			u.unfixed++
		}
	}
	u.do(proto.Request{Type: proto.Commit})
}

type result struct {
	Cat  string `json:"cat"`
	Want string `json:"want"`
	Got  string `json:"got"`
}

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) (retErr error) {
	fs := flag.NewFlagSet("0c-personal-sim", flag.ContinueOnError)
	server := fs.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	data := fs.String("data", "build/data", "資料包目錄")
	start := fs.String("user", "", "起始個人資料（唯讀）；空白為空白個人資料")
	history := fs.String("history", "", "歷史文字：每行一句，或「類別<TAB>文字」")
	casesFile := fs.String("cases", "", "評測案例 TSV：類別<TAB>文字")
	miss := fs.Float64("miss", 0.1, "看到錯字也直接送出的句子比例")
	seed := fs.Int64("seed", 1, "亂數種子")
	perDay := fs.Int("per-day", 200, "每打幾句把時鐘往後推一天")
	saveUser := fs.String("save-user", "", "另存學到的個人資料（不覆蓋既有檔案）")
	details := fs.String("details", "", "每個案例的結果 JSONL（不覆蓋既有檔案）")
	workers := fs.Int("workers", 8, "評測的平行引擎數")
	habitLift := fs.Float64("habit-lift", -1, "讀音習慣的分數上限；負值用預設，0 停用（#218）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lex, lm, err := datapack.OpenCompact(*data)
	if err != nil {
		return err
	}
	var initial []byte
	if *start != "" {
		initial, err = os.ReadFile(*start)
		if err != nil {
			return err
		}
	}
	e, err := nativeinput.OpenEvaluator(*server, *data)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, e.Close()) }()
	now, err := e.Simulate(initial, *habitLift)
	if err != nil {
		return err
	}
	u := &user{e: e, reader: eval.NewReader(lex, lm)}
	if *history != "" {
		hist, err := readCases(*history)
		if err != nil {
			return err
		}
		rng := rand.New(rand.NewSource(*seed))
		for i, h := range hist {
			if *perDay > 0 && i > 0 && i%*perDay == 0 {
				now += 86400
				if err := e.Advance(now); err != nil {
					return err
				}
			}
			u.write(h.Text, rng.Float64() < *miss)
			if err := e.Err(); err != nil {
				return err
			}
		}
		fmt.Printf("歷史：%d 句、%d 音節；打完就對 %d 句（%.2f%%）；手選 %d 次（每百音節 %.2f）；沒注意送出 %d 句；改不好 %d 句\n",
			u.sentences, u.typed, u.clean, 100*float64(u.clean)/float64(max(1, u.sentences)), u.picks,
			100*float64(u.picks)/float64(max(1, u.typed)), u.missed, u.unfixed)
	}
	if *saveUser == "" && *casesFile == "" {
		return nil
	}
	store, err := e.Store()
	if err != nil {
		return err
	}
	if err = e.Close(); err != nil {
		return err
	}
	if *saveUser != "" {
		if err := writeNew(*saveUser, func(w io.Writer) error { _, err := w.Write(store); return err }); err != nil {
			return err
		}
	}
	if *casesFile == "" {
		return nil
	}
	cases, err := readCases(*casesFile)
	if err != nil {
		return err
	}
	setup := func(e *nativeinput.Evaluator) error {
		_, err := e.Simulate(store, *habitLift)
		return err
	}
	results, err := nativeinput.Evaluate(*server, *data, *workers, cases, setup, func(e *nativeinput.Evaluator, c kase) ([]result, error) {
		syls, ok := u.reader.Annotate(c.Text)
		if !ok {
			return nil, nil
		}
		worker := user{e: e}
		for _, y := range syls {
			worker.typeSyllable(y)
		}
		got := worker.do(proto.Request{Type: proto.Commit}).Commit
		return []result{{c.Cat, c.Text, got}}, nil
	})
	if err != nil {
		return err
	}
	if *details != "" {
		err = writeNew(*details, func(w io.Writer) error {
			enc := json.NewEncoder(w)
			for _, r := range results {
				if err := enc.Encode(r); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	type agg struct{ n, exact int }
	by := map[string]*agg{}
	for _, r := range results {
		a := by[r.Cat]
		if a == nil {
			a = &agg{}
			by[r.Cat] = a
		}
		a.n++
		if r.Got == r.Want {
			a.exact++
		}
	}
	cats := make([]string, 0, len(by))
	for c := range by {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		a := by[c]
		fmt.Printf("%-16s %6d 句  整句正確 %6d（%.2f%%）\n", c, a.n, a.exact, 100*float64(a.exact)/float64(a.n))
	}
	return nil
}

func writeNew(path string, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	err = write(w)
	err = errors.Join(err, w.Flush(), f.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}
