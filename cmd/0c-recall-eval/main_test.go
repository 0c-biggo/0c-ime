package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestErrorLayersKeepReachabilitySeparateFromRank(t *testing.T) {
	graph := nativeinput.TargetAudit{SurfaceSegmentable: true, ReadingReachable: true, Best: &nativeinput.Hypothesis{}}
	for _, tc := range []struct {
		correct         bool
		rank, recovered int
		target          nativeinput.TargetAudit
		want            string
	}{
		{true, 1, 0, graph, "production_correct"},
		{false, 16, 0, graph, "ranking_within_32"},
		{false, 0, 12, graph, "beam_or_prefix_context_pruned"},
		{false, 0, 0, graph, "outside_unpruned_top32"},
		{false, 0, 0, nativeinput.TargetAudit{}, "surface_unreachable"},
		{false, 0, 0, nativeinput.TargetAudit{SurfaceSegmentable: true}, "reading_or_lock_unreachable"},
		{false, 0, 0, nativeinput.TargetAudit{ReadingReachable: true}, "prefix_pool_or_zero_score"},
	} {
		if got := layer(tc.correct, tc.rank, tc.target, tc.recovered); got != tc.want {
			t.Fatalf("%+v: %s", tc, got)
		}
	}
}

func TestRecallUsesCandidateSlotsAndLimitedFormFolding(t *testing.T) {
	rows := []nativeinput.Hypothesis{{Text: "臺北"}, {Text: "台北"}, {Text: "再見"}}
	if rank(rows, "台北", false) != 2 || rank(rows, "台北", true) != 1 || rank(rows, "在建", true) != 0 || rank(rows, "再見", true) != 3 {
		t.Fatal("folding changed a word or renumbered slots")
	}
}

// 9 個有詞對的前詞，捌被 Beam=8 剪掉，疤在 Beam 內但排在句尾前綴 TopB=4 之外。
// 另放 65 個長詞，最後一個可按讀音找到，卻進不了 TopM=64。
func TestNativeRecall(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行 C 召回測試")
	}
	dir := t.TempDir()
	lex := "乙\tㄧˇ\t1\n丁字\tㄉㄧㄥ ㄗˋ\t1\n"
	lm := "乙\t0.002\n丁字\t0.003\n甲\t0.01\n"
	for i, w := range []rune("八巴吧叭疤芭笆粑捌") {
		next := "甲"
		if w == '捌' {
			next = "乙"
		} else if w == '疤' {
			next = "丁字"
		}
		lex += fmt.Sprintf("%c\tㄅㄚ\t1\n", w)
		lm += fmt.Sprintf("%c\t%.2f\n%c\t%s\t0.9\n", w, float64(10-i)/100, w, next)
	}
	for i := range 65 {
		lex += fmt.Sprintf("%c字\tㄨ ㄗˋ\t1\n", '一'+i)
		lm += fmt.Sprintf("%c字\t%.6f\n", '一'+i, float64(65-i)/100000)
	}
	src := "id\twant\treading\nbeam\t捌乙\tㄅㄚ ㄧˇ\ntopb\t疤丁\tㄅㄚ ㄉㄧㄥ\nmissing\t甲\tㄅㄚ\nwrong\t乙\tㄅㄚ\nempty\t乙\tㄇㄚ\n"
	src += fmt.Sprintf("pool\t%c\tㄨ\noutside\t%c\tㄨ\n", '一'+64, '一'+40)
	for name, s := range map[string]string{"lexicon.tsv": lex, "lm.tsv": lm, "cases.tsv": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(dir, "data")
	if err := datapack.CompileTSV(dir, data); err != nil {
		t.Fatal(err)
	}
	report, detail := filepath.Join(dir, "report"), filepath.Join(dir, "detail")
	args := []string{"-data", data, "-reference-data", data, "-cases", filepath.Join(dir, "cases.tsv"), "-benchmark", "7", "-report", report, "-details", detail}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if err := run(args); err == nil {
		t.Fatal("覆寫既有結果")
	}
	f, err := os.Open(detail)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	rows := map[string]caseResult{}
	for dec.More() {
		var r caseResult
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		rows[r.ID] = r
	}
	for id, layer := range map[string]string{
		"beam": "beam_or_prefix_context_pruned", "topb": "beam_or_prefix_context_pruned",
		"wrong": "reading_or_lock_unreachable", "empty": "reading_or_lock_unreachable",
		"missing": "surface_unreachable", "pool": "prefix_pool_or_zero_score", "outside": "outside_unpruned_top32",
	} {
		if r := rows[id]; r.Layer != layer || r.Rank != 0 {
			t.Errorf("%s: %s rank=%d", id, r.Layer, r.Rank)
		}
	}
	for _, c := range []struct {
		id, production       string
		extensions, retained int
		partial              bool
	}{
		{"beam", "八乙", 17, 18, false}, {"topb", "八丁", 13, 10, true},
	} {
		r := rows[c.id]
		want := nativeinput.SearchStats{ScoredExtensions: c.extensions, RetainedPrefixes: c.retained, PrunedContexts: 1}
		if r.Production != c.production || r.UnprunedRank != 1 || r.Stats != want || r.Target.Best == nil || len(r.Target.Best.Segments) != 2 || r.Target.Best.Segments[1].Partial != c.partial {
			t.Fatalf("%s: %+v", c.id, r)
		}
	}
	if r := rows["empty"]; r.ProductionScore != nil || r.Candidates != nil || r.Stats.RetainedPrefixes != 1 {
		t.Fatal(r)
	}
	if !reflect.DeepEqual(rows["wrong"].Candidates, rows["missing"].Candidates) {
		t.Fatal("目標文字影響搜尋")
	}
	if r := rows["pool"]; r.Target.SurfaceSegmentable || !r.Target.ReadingReachable || r.Target.Best != nil {
		t.Fatal(r.Target)
	}
	var summary struct {
		Data    map[string]any
		Latency map[string]struct {
			Samples int
			Bytes   uint64 `json:"total_allocated_bytes"`
		}
	}
	b, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &summary); err != nil {
		t.Fatal(err)
	}
	if hash, _ := summary.Data["server_sha256"].(string); len(hash) != 64 {
		t.Fatal("缺少服務雜湊")
	}
	for _, k := range []int{8, 16, 32} {
		cold, warm := summary.Latency[fmt.Sprintf("k%d_cold", k)], summary.Latency[fmt.Sprintf("k%d_warm", k)]
		if cold.Samples != 7 || warm.Samples != 7 || cold.Bytes <= warm.Bytes || warm.Bytes == 0 {
			t.Errorf("K=%d: %+v %+v", k, cold, warm)
		}
	}
}
