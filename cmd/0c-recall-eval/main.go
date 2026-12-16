// 0c-recall-eval 只在離線量測整段候選召回，不載入個人檔、不訓練模型。
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

type sample struct {
	ID      string            `json:"id"`
	Want    string            `json:"want"`
	Reading []zhuyin.Syllable `json:"reading"`
}

var forms = strings.NewReplacer("臺", "台", "裏", "裡", "峯", "峰", "綫", "線")

func rank(rows []nativeinput.Hypothesis, text string, fold bool) int {
	if fold {
		text = forms.Replace(text)
	}
	for i, h := range rows {
		got := h.Text
		if fold {
			got = forms.Replace(got)
		}
		if got == text {
			return i + 1
		}
	}
	return 0
}

func boundaries(path []nativeinput.Segment) []int {
	var b []int
	for _, seg := range path {
		b = append(b, seg.End)
	}
	return b
}

type caseResult struct {
	sample
	Production          string                   `json:"production"`
	ProductionScore     *float64                 `json:"production_score,omitempty"`
	Rank                int                      `json:"rank"`
	FoldedRank          int                      `json:"folded_rank"`
	Layer               string                   `json:"layer"`
	UnprunedRank        int                      `json:"unpruned_rank_when_32_missed,omitempty"`
	Target              nativeinput.TargetAudit  `json:"target"`
	DifferentBoundaries bool                     `json:"different_boundaries"`
	Top1Disagrees       bool                     `json:"nbest_top1_disagrees"`
	Top1Tie             bool                     `json:"nbest_top1_tie"`
	Candidates          []nativeinput.Hypothesis `json:"candidates"`
	Stats               nativeinput.SearchStats  `json:"stats"`
}

func layer(correct bool, r int, target nativeinput.TargetAudit, recovered int) string {
	if correct {
		return "production_correct"
	}
	if !target.ReadingReachable {
		if !target.SurfaceSegmentable {
			return "surface_unreachable"
		}
		return "reading_or_lock_unreachable"
	}
	if target.Best == nil {
		return "prefix_pool_or_zero_score"
	}
	if r > 0 {
		return "ranking_within_32"
	}
	if recovered > 0 {
		return "beam_or_prefix_context_pruned"
	}
	return "outside_unpruned_top32"
}

func distribution(ds []time.Duration) map[string]int64 {
	if len(ds) == 0 {
		return nil
	}
	copyDS := append([]time.Duration(nil), ds...)
	sort.Slice(copyDS, func(i, j int) bool { return copyDS[i] < copyDS[j] })
	out := map[string]int64{}
	for _, p := range []int{50, 95, 99, 100} {
		out[fmt.Sprintf("p%d_us", p)] = copyDS[(len(copyDS)-1)*p/100].Microseconds()
	}
	return out
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) (err error) {
	fs := flag.NewFlagSet("0c-recall-eval", flag.ContinueOnError)
	server := fs.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	data := fs.String("data", "", "受測配對資料包（必填）")
	reference := fs.String("reference-data", "build/data", "固定參考標音資料包")
	corpus := fs.String("sentences", "data/raw/cv/*.txt", "語料 glob")
	split := fs.String("split", "dev", "dev/test/all；E0 使用 dev")
	cases := fs.String("cases", "", "明確注音案例 TSV：id/want/reading/...；設定後不讀語料")
	limit := fs.Int("limit", 100000, "最多可標音段數")
	bench := fs.Int("benchmark", 0, "前幾段另量 K8/16/32 冷／暖快取；不改候選參數")
	report := fs.String("report", "", "統計 JSON（必填，不覆蓋）")
	detail := fs.String("details", "", "每段候選 JSONL（必填，不覆蓋；含公開評測文字）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *data == "" || *report == "" || *detail == "" || *report == *detail || *limit < 1 || *bench < 0 || !slices.Contains([]string{"dev", "test", "all"}, *split) {
		return fmt.Errorf("invalid flags")
	}
	for _, path := range []string{*report, *detail} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return fmt.Errorf("output already exists or inaccessible: %s", path)
		}
	}
	started := time.Now()
	input, err := nativeinput.OpenEvaluator(*server, *data)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	refLex, refLM, err := datapack.OpenCompact(*reference)
	if err != nil {
		return err
	}
	reader := eval.NewReader(refLex, refLM)
	var samples []sample
	unannotated := 0
	sources := map[string]string{}
	if *cases != "" {
		b, err := os.ReadFile(*cases)
		if err != nil {
			return err
		}
		sources[*cases] = fmt.Sprintf("%x", sha256.Sum256(b))
		r := csv.NewReader(strings.NewReader(string(b)))
		r.Comma = '\t'
		rows, err := r.ReadAll()
		if err != nil {
			return err
		}
		if len(rows) == 0 || len(rows[0]) < 3 {
			return fmt.Errorf("missing case header")
		}
		for _, row := range rows[1:] {
			ys := zhuyin.ParseReading(row[2])
			if len(ys) == 0 || len([]rune(row[1])) != len(ys) {
				return fmt.Errorf("case %s: text/reading length mismatch", row[0])
			}
			samples = append(samples, sample{row[0], row[1], ys})
		}
	} else {
		files, err := filepath.Glob(*corpus)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return fmt.Errorf("no corpus files")
		}
		var chunks []string
		for _, name := range files {
			b, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			sources[name] = fmt.Sprintf("%x", sha256.Sum256(b))
			sc := bufio.NewScanner(strings.NewReader(string(b)))
			for sc.Scan() {
				chunks = append(chunks, eval.Chunks(sc.Text(), 2)...)
			}
			if err := sc.Err(); err != nil {
				return err
			}
		}
		sort.Strings(chunks)
		chunks = eval.Split(slices.Compact(chunks), *split)
		rand.New(rand.NewSource(1)).Shuffle(len(chunks), func(i, j int) { chunks[i], chunks[j] = chunks[j], chunks[i] })
		for _, text := range chunks {
			if len(samples) >= *limit {
				break
			}
			ys, ok := reader.Annotate(text)
			if !ok {
				unannotated++
				continue
			}
			samples = append(samples, sample{fmt.Sprintf("%06d", len(samples)), text, ys})
		}
	}
	samples = samples[:min(*limit, len(samples))]
	if len(samples) == 0 {
		return fmt.Errorf("no annotated samples")
	}
	loaded := time.Since(started)
	file, err := os.OpenFile(*detail, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	enc := json.NewEncoder(file)
	counts, layers, timings := map[string]int{}, map[string]int{}, map[string][]time.Duration{}
	allocs := map[string]uint64{}
	inputHash := sha256.New()
	stats := nativeinput.SearchStats{}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i, s := range samples {
		encoded, _ := json.Marshal(s)
		inputHash.Write(encoded)
		inputHash.Write([]byte{'\n'})
		search, err := input.Search(s.Reading, 32, "normal")
		if err != nil {
			return fmt.Errorf("%s: %w", s.ID, err)
		}
		timings["production_best"] = append(timings["production_best"], search.BestTime)
		timings["nbest32"] = append(timings["nbest32"], search.SearchTime)
		hyp, st := search.Candidates, search.Stats
		r := caseResult{sample: s, Rank: rank(hyp, s.Want, false), FoldedRank: rank(hyp, s.Want, true), Candidates: hyp, Stats: st}
		var path []nativeinput.Segment
		if len(search.Production) > 0 {
			best := search.Production[0]
			r.Production, r.ProductionScore, path = best.Text, &best.LogScore, best.Segments
		}
		if len(hyp) > 0 && hyp[0].Text != r.Production {
			r.Top1Disagrees = true
			r.Top1Tie = r.ProductionScore != nil && math.Abs(*r.ProductionScore-hyp[0].LogScore) < 1e-9
			counts["top1_disagreements"]++
			if r.Top1Tie {
				counts["top1_disagreements_tied"]++
			}
		}
		r.Target, err = input.AuditTarget(s.Reading, s.Want)
		if err != nil {
			return fmt.Errorf("%s: %w", s.ID, err)
		}
		if r.Rank == 0 && r.Target.Best != nil {
			extra, err := input.Search(s.Reading, 32, "unpruned")
			if err != nil {
				return fmt.Errorf("%s: %w", s.ID, err)
			}
			full := extra.Candidates
			timings["unpruned32_on_misses"] = append(timings["unpruned32_on_misses"], extra.SearchTime)
			r.UnprunedRank = rank(full, s.Want, false)
			if r.UnprunedRank == 0 && (len(full) < 32 || r.Target.Best.LogScore > full[len(full)-1].LogScore+1e-9) {
				return fmt.Errorf("oracle exceeds N-best cutoff but missing: %s", s.ID)
			}
		}
		r.Layer = layer(s.Want == r.Production, r.Rank, r.Target, r.UnprunedRank)
		layers[r.Layer]++
		counts["cases"]++
		counts["characters"] += len([]rune(s.Want))
		if s.Want == r.Production {
			counts["production_correct"]++
		}
		if forms.Replace(s.Want) == forms.Replace(r.Production) {
			counts["production_folded_correct"]++
		}
		if r.Target.ReadingReachable {
			counts["reading_reachable"]++
		}
		if r.Target.Best != nil {
			counts["capped_graph_reachable"]++
			r.DifferentBoundaries = !reflect.DeepEqual(boundaries(path), boundaries(r.Target.Best.Segments))
			if r.Production != s.Want && r.DifferentBoundaries {
				counts["production_errors_with_different_target_boundaries"]++
			}
		}
		for _, k := range []int{1, 8, 16, 32} {
			if r.Rank > 0 && r.Rank <= k {
				counts[fmt.Sprintf("recall_at_%d", k)]++
			}
			if r.FoldedRank > 0 && r.FoldedRank <= k {
				counts[fmt.Sprintf("folded_recall_at_%d", k)]++
			}
		}
		stats.ScoredExtensions += st.ScoredExtensions
		stats.RetainedPrefixes = max(stats.RetainedPrefixes, st.RetainedPrefixes)
		stats.PrunedContexts += st.PrunedContexts
		if err := enc.Encode(r); err != nil {
			return err
		}
		if i < *bench {
			for _, k := range []int{8, 16, 32} {
				for _, mode := range []string{"cold", "warm"} {
					name := fmt.Sprintf("k%d_%s", k, mode)
					measured, err := input.Search(s.Reading, k, mode)
					if err != nil {
						return fmt.Errorf("%s: %w", s.ID, err)
					}
					timings[name] = append(timings[name], measured.SearchTime)
					allocs[name] += measured.AllocatedBytes
					rows := measured.Candidates
					if !reflect.DeepEqual(rows, hyp[:min(k, len(hyp))]) {
						return fmt.Errorf("K=%d not nested on %s", k, s.ID)
					}
				}
			}
		}
		if (i+1)%100 == 0 {
			fmt.Fprintf(os.Stderr, "%d/%d cases\n", i+1, len(samples))
		}
	}
	runtime.ReadMemStats(&after)
	latency := map[string]any{}
	for name, ds := range timings {
		item := map[string]any{"samples": len(ds), "quantiles": distribution(ds)}
		if bytes, measured := allocs[name]; measured {
			item["total_allocated_bytes"] = bytes
		}
		latency[name] = item
	}
	if err := file.Close(); err != nil {
		return err
	}
	result := map[string]any{"schema": 1, "data": eval.NativeProvenance(*data, input.ServerPath()), "reference": eval.ProvenanceData(*reference, *reference), "sources": sources, "split": *split, "input_sha256": hex.EncodeToString(inputHash.Sum(nil)), "seed": 1, "counts": counts, "error_layers": layers, "latency": latency, "search_stats_sum_except_max_retained_prefixes": stats, "load_and_annotate_ms": loaded.Milliseconds(), "elapsed_ms": time.Since(started).Milliseconds(), "heap_live_bytes_at_end": after.HeapAlloc, "total_allocated_bytes_including_diagnostics": after.TotalAlloc - before.TotalAlloc, "personal_loaded": false, "beam": 8, "continue": 0.5, "prefix_top_m": 64, "prefix_contexts": 4,
		"limits": []string{"Offline composition-only, exact syllables, empty personal store; no neural reranking, no daily accuracy claim.", "Auto-annotation cannot establish general real-world reading coverage; unannotated inputs reported separately.", "Distinct strings ranked by best path, not probability summed over segmentations; folded recall uses four existing form pairs.", "Unpruned32 is computed only on production-beam32 misses; recovery count is conditional, not global unpruned recall.", "Outside unpruned top32 means ranking/candidate-budget limitation, not proven absence or a neural model's achievable gain.", "TopM64 prefix pool remains fixed; unpruned diagnostic removes Beam and TopB only.", "Cold creates a new C decoder, warm reuses its buffers. Timings exclude JSON and pipe I/O. Benchmark bytes count C search workspace requests including reallocations, excluding output. Overall heap and allocation totals cover only the Go reporting process.", "Different boundaries use the best target-constrained segmentation, not human word-boundary labels."}, "unannotated_skipped": unannotated}
	if err := eval.WriteReport(*report, result); err != nil {
		return err
	}
	fmt.Printf("cases=%d recall@8=%d @16=%d @32=%d; layers=%v\n", counts["cases"], counts["recall_at_8"], counts["recall_at_16"], counts["recall_at_32"], layers)
	return nil
}
