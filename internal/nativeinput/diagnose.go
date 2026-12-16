package nativeinput

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Diagnostic 保留 0c-context-eval 的輸出欄位，路徑解釋由 C 逐段產生。
type Diagnostic struct {
	LeftOnlyRank      int      `json:"left_only_rank"`
	ContextRank       int      `json:"context_rank"`
	ContextTop5       []string `json:"context_top5"`
	HomophoneBest     string   `json:"homophone_best"`
	HomophoneConf     float64  `json:"homophone_conf"`
	HasHomophone      bool     `json:"has_homophone"`
	TargetScoreDelta  *float64 `json:"target_score_delta"`
	TimesUS           []int64  `json:"times_us"`
	Forced, Unbounded []string
	BestPath          json.RawMessage `json:"best_path"`
	TargetPath        json.RawMessage `json:"target_path"`
	WithoutPrefix     json.RawMessage `json:"without_prefix"`
}

func (e *Evaluator) Diagnose(reading []zhuyin.Syllable, start, length int, target string, explain bool) (Diagnostic, error) {
	var r Diagnostic
	if e.err == nil {
		e.err = e.input.exchange(map[string]any{"op": "diagnose", "reading": reading, "start": start, "length": length, "target": target, "explain": explain}, &r)
	}
	if e.err == nil && (len(r.TimesUS) != 31 || r.Forced == nil || r.Unbounded == nil ||
		(explain && (len(r.BestPath) == 0 || len(r.TargetPath) == 0 || len(r.WithoutPrefix) == 0))) {
		e.err = errors.New("不完整的 C 前文診斷結果")
	}
	if e.err == nil {
		// 保留第一次耗時，後 30 次排序取百分位數。
		slices.Sort(r.TimesUS[1:])
		if len(r.ContextTop5) == 0 {
			r.ContextTop5 = nil
		}
	}
	return r, e.err
}
