// 0c-context-recall-eval 凍結實際提交前文與後段候選，供離線神經重排消融。
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

type sample struct {
	ID          string `json:"id"`
	Left        string `json:"left"`
	Want        string `json:"want"`
	LeftReading string `json:"left_reading"`
	Reading     string `json:"reading"`
}
type result struct {
	ID            string                   `json:"id"`
	LeftReference string                   `json:"left_reference"`
	LeftShown     string                   `json:"left_shown"`
	LeftCorrect   bool                     `json:"left_correct"`
	Confirmed     bool                     `json:"confirmed"`
	Tail          string                   `json:"tail"`
	Want          string                   `json:"want"`
	Reading       []zhuyin.Syllable        `json:"reading"`
	Production    string                   `json:"production"`
	Candidates    []nativeinput.Hypothesis `json:"candidates"`
}

func readingString(ys []zhuyin.Syllable) string {
	parts := make([]string, len(ys))
	for i, y := range ys {
		parts[i] = string(y)
	}
	return strings.Join(parts, " ")
}
func evaluate(input *nativeinput.Evaluator, weight float64, c sample) (result, error) {
	ys, lys := zhuyin.ParseReading(c.Reading), zhuyin.ParseReading(c.LeftReading)
	if len(ys) == 0 || len(lys) == 0 || len(ys) != utf8.RuneCountInString(c.Want) || len(lys) != utf8.RuneCountInString(c.Left) {
		return result{}, fmt.Errorf("invalid input %s", c.ID)
	}
	pair, err := input.CrossCommit(weight, lys, ys)
	if err != nil {
		return result{}, fmt.Errorf("%s: %w", c.ID, err)
	}
	left, commit, suffix := pair.Left, pair.Commit, pair.Suffix
	if commit.Commit != left.Text() {
		return result{}, fmt.Errorf("commit differs from display %s", c.ID)
	}
	tail := ""
	if commit.ContextID != 0 {
		if len(left.Preedit) == 0 {
			return result{}, fmt.Errorf("context without left path")
		}
		tail = left.Preedit[len(left.Preedit)-1].Text
	}
	candidates, err := input.NBest(ys, 8)
	if err != nil {
		return result{}, fmt.Errorf("%s NBest: %w", c.ID, err)
	}
	if len(candidates) == 0 || candidates[0].Text != suffix.Text() {
		return result{}, fmt.Errorf("NBest/session identity mismatch %s: %q", c.ID, suffix.Text())
	}
	return result{c.ID, c.Left, left.Text(), left.Text() == c.Left, commit.ContextID != 0, tail, c.Want, ys, suffix.Text(), candidates}, nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (err error) {
	server := flag.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	data := flag.String("data", "", "配對資料包")
	reference := flag.String("reference-data", "build/data", "固定參考標音資料包")
	corpus := flag.String("sentences", "data/raw/cv/*.txt", "語料glob")
	split := flag.String("split", "dev", "dev/test/all；all用於外部已凍結資料")
	limit := flag.Int("limit", 1000, "可切段案例數")
	offset := flag.Int("offset", 0, "略過排序後前幾個可切段案例；保留原ID")
	cases := flag.String("cases", "", "固定跨提交JSON；設定後不讀語料")
	output := flag.String("output", "", "候選JSONL，不覆蓋")
	flag.Parse()
	if *data == "" || *output == "" || *limit < 1 || *offset < 0 || *offset > int(^uint(0)>>1)-*limit || !slices.Contains([]string{"dev", "test", "all"}, *split) {
		return fmt.Errorf("invalid flags")
	}
	for _, name := range []string{*output, *output + ".meta.json"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			return fmt.Errorf("output exists/inaccessible")
		}
	}
	input, err := nativeinput.OpenEvaluator(*server, *data)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	refLex, refLM, err := datapack.OpenCompact(*reference)
	if err != nil {
		return err
	}
	weight, paired := input.DocumentWeight()
	if !paired {
		return fmt.Errorf("paired runtime weight required")
	}
	rd := eval.NewReader(refLex, refLM)
	sources := map[string]string{}
	var samples []sample
	skipped := 0
	if *cases != "" {
		b, err := os.ReadFile(*cases)
		if err != nil {
			return err
		}
		sources[*cases] = fmt.Sprintf("%x", sha256.Sum256(b))
		if err := json.Unmarshal(b, &samples); err != nil {
			return err
		}
	} else {
		names, err := filepath.Glob(*corpus)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return fmt.Errorf("no corpus")
		}
		var texts []string
		for _, name := range names {
			b, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			sources[name] = fmt.Sprintf("%x", sha256.Sum256(b))
			sc := bufio.NewScanner(strings.NewReader(string(b)))
			for sc.Scan() {
				texts = append(texts, eval.Chunks(sc.Text(), 2)...)
			}
			if err := sc.Err(); err != nil {
				return err
			}
		}
		sort.Strings(texts)
		texts = eval.Split(slices.Compact(texts), *split)
		rand.New(rand.NewSource(1)).Shuffle(len(texts), func(i, j int) { texts[i], texts[j] = texts[j], texts[i] })
		for _, text := range texts {
			if len(samples) >= *offset+*limit {
				break
			}
			ys, words, ok := rd.Segment(text)
			if !ok {
				skipped++
				continue
			}
			at := eval.SplitPoint(words, len(ys))
			if at <= 0 || at >= len(ys) {
				skipped++
				continue
			}
			rs := []rune(text)
			samples = append(samples, sample{fmt.Sprintf("%s-%06d", *split, len(samples)), string(rs[:at]), string(rs[at:]), readingString(ys[:at]), readingString(ys[at:])})
		}
	}
	samples = samples[min(*offset, len(samples)):min(*offset+*limit, len(samples))]
	if len(samples) == 0 {
		return fmt.Errorf("no cases")
	}
	f, err := os.OpenFile(*output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	start := time.Now()
	confirmed, leftCorrect := 0, 0
	for _, c := range samples {
		row, err := evaluate(input, weight, c)
		if err == nil {
			err = enc.Encode(row)
		}
		if err != nil {
			return errors.Join(err, f.Close())
		}
		if row.Confirmed {
			confirmed++
		}
		if row.LeftCorrect {
			leftCorrect++
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	b, err := os.ReadFile(*output)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	eb, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	meta := map[string]any{"cases": len(samples), "split": *split, "limit": *limit, "offset": *offset, "skipped_before_limit": skipped, "confirmed": confirmed, "left_correct": leftCorrect, "session_identity_passed": len(samples), "document_weight": weight, "data": eval.NativeProvenance(*data, input.ServerPath()), "reference": eval.Provenance(*reference), "sources": sources, "output_sha256": fmt.Sprintf("%x", sha256.Sum256(b)), "executable_sha256": fmt.Sprintf("%x", sha256.Sum256(eb)), "seconds": time.Since(start).Seconds(), "method": "Actual session commit and confirmation, same passive learning; frozen NBest8 with paired runtime document mixture. Full commit retained offline only; no private store loaded."}
	mb, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*output+".meta.json", append(mb, '\n'), 0600); err != nil {
		return err
	}
	fmt.Printf("cases=%d confirmed=%d left_correct=%d identity=%d\n", len(samples), confirmed, leftCorrect, len(samples))
	return nil
}
