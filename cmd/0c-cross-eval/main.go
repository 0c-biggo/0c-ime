// 0c-cross-eval 固定標音、提交切點及詞庫，單獨比較跨提交前文的混合權重。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

type result struct {
	Weight                 float64  `json:"weight"`
	Cases                  int      `json:"cases"`
	Tokens                 int      `json:"token_available"`
	LeftCorrect            int      `json:"left_correct"`
	Correct                int      `json:"suffix_correct"`
	Edits                  int      `json:"suffix_edits"`
	Characters             int      `json:"suffix_characters"`
	Fixed                  int      `json:"fixed_vs_zero"`
	Regressed              int      `json:"regressed_vs_zero"`
	CorrectWithCorrectLeft int      `json:"suffix_correct_given_correct_left"`
	Changes                []change `json:"changes"`
}
type change struct{ Left, LeftShown, Want, Before, After string }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (err error) {
	server := flag.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	data := flag.String("data", "build/release/word-boundaries-20260921/data", "受測資料包")
	reference := flag.String("reference-data", "build/data", "固定標音資料包")
	corpus := flag.String("sentences", "data/raw/cv/*.txt", "語料 glob")
	split := flag.String("split", "dev", "dev／test 沿用 eval.Split；all 用於外部已切分的保留語料")
	limit := flag.Int("limit", 1000, "最多可標音且有固定切點的案例")
	grid := flag.String("weights", "0,0.025,0.05,0.1,0.25,0.5,1", "混合權重；必須從零開始")
	flag.Parse()
	if *limit < 1 || (*split != "dev" && *split != "test" && *split != "all") {
		return fmt.Errorf("invalid split or limit")
	}
	var rows []*result
	for _, part := range strings.Split(*grid, ",") {
		w, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return err
		}
		if !(w >= 0 && w <= 1) {
			return fmt.Errorf("invalid weight")
		}
		rows = append(rows, &result{Weight: w})
	}
	if rows[0].Weight != 0 {
		return fmt.Errorf("first weight must be zero")
	}
	refLex, refLM, err := datapack.OpenCompact(*reference)
	if err != nil {
		return err
	}
	rd := eval.NewReader(refLex, refLM)
	files, err := filepath.Glob(*corpus)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no corpus files")
	}
	var chunks []string
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			chunks = append(chunks, eval.Chunks(sc.Text(), 2)...)
		}
		if err := errors.Join(sc.Err(), f.Close()); err != nil {
			return err
		}
	}
	sort.Strings(chunks)
	chunks = slices.Compact(chunks)
	chunks = eval.Split(chunks, *split)
	rand.New(rand.NewSource(1)).Shuffle(len(chunks), func(i, j int) { chunks[i], chunks[j] = chunks[j], chunks[i] })
	input, err := nativeinput.OpenEvaluator(*server, *data)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	for _, text := range chunks {
		if rows[0].Cases >= *limit {
			break
		}
		ys, words, ok := rd.Segment(text)
		if !ok {
			continue
		}
		at := eval.SplitPoint(words, len(ys))
		if at <= 0 || at >= len(ys) {
			continue
		}
		runes := []rune(text)
		left, want := string(runes[:at]), string(runes[at:])
		before := ""
		for i, row := range rows {
			pair, err := input.CrossCommit(row.Weight, ys[:at], ys[at:])
			if err != nil {
				return fmt.Errorf("第 %d 例，權重 %g：%w", row.Cases+1, row.Weight, err)
			}
			leftShown, shown := pair.Left.Text(), pair.Suffix.Text()
			if i == 0 {
				before = shown
			}
			row.Cases++
			row.Characters += len(runes) - at
			row.Edits += eval.EditDistance(want, shown)
			if pair.Commit.ContextID != 0 {
				row.Tokens++
			}
			if leftShown == left {
				row.LeftCorrect++
			}
			if shown == want {
				row.Correct++
				if leftShown == left {
					row.CorrectWithCorrectLeft++
				}
			}
			if shown == want && before != want {
				row.Fixed++
			}
			if shown != want && before == want {
				row.Regressed++
			}
			if shown != before {
				row.Changes = append(row.Changes, change{left, leftShown, want, before, shown})
			}
		}
	}
	if rows[0].Cases == 0 {
		return fmt.Errorf("no eligible cases")
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{"split": *split, "limit": *limit, "data": eval.NativeProvenance(*data, input.ServerPath()), "reference": eval.Provenance(*reference), "results": rows, "method": "Sorted unique Han chunks; eval.Split; seed 1 shuffle; nearest-midpoint reference word boundary; fresh model for each case/weight; same actual left commit; suffix only; simulated document confirmation. This does not measure application acknowledgment coverage, arbitrary document edits or cross-commit learning."})
}
