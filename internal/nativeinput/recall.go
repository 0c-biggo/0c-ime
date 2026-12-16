package nativeinput

import (
	"errors"
	"time"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

type SearchStats struct {
	ScoredExtensions int `json:"scored_extensions"`
	RetainedPrefixes int `json:"retained_prefixes"`
	PrunedContexts   int `json:"pruned_contexts"`
}

type TargetAudit struct {
	SurfaceSegmentable bool        `json:"surface_segmentable"`
	ReadingReachable   bool        `json:"reading_reachable"`
	Best               *Hypothesis `json:"best_in_capped_graph,omitempty"`
}

type SearchResult struct {
	Production     []Hypothesis
	Candidates     []Hypothesis
	Stats          SearchStats
	BestTime       time.Duration `json:"best_ns"`
	SearchTime     time.Duration `json:"search_ns"`
	AllocatedBytes uint64        `json:"allocated_bytes"`
}

// Search 不接受目標文字。normal 同時查一般最佳路徑，其餘模式使用獨立的解碼器。
func (e *Evaluator) Search(reading []zhuyin.Syllable, k int, mode string) (SearchResult, error) {
	var r SearchResult
	if e.err == nil {
		e.err = e.input.exchange(map[string]any{"op": "search", "mode": mode, "k": k, "reading": reading}, &r)
		if e.err == nil && (r.Candidates == nil || len(r.Candidates) > k || r.Stats.RetainedPrefixes < 1 ||
			(mode == "normal" && (r.Production == nil || len(r.Production) > 1))) {
			e.err = errors.New("無效的 C 召回搜尋結果")
		}
	}
	completeText(r.Production)
	completeText(r.Candidates)
	if len(r.Candidates) == 0 {
		r.Candidates = nil // 保留舊版無解的 JSON null
	}
	return r, e.err
}

// AuditTarget 只用於事後分層，另查無剪枝且詞面符合的最佳路徑。
func (e *Evaluator) AuditTarget(reading []zhuyin.Syllable, target string) (TargetAudit, error) {
	var r struct {
		Surface, Reading *bool
		Candidates       []Hypothesis
	}
	if e.err == nil {
		e.err = e.input.exchange(map[string]any{"op": "audit", "reading": reading, "target": target}, &r)
		if e.err == nil && (r.Surface == nil || r.Reading == nil || r.Candidates == nil || len(r.Candidates) > 1) {
			e.err = errors.New("無效的 C 目標診斷結果")
		}
	}
	if e.err != nil {
		return TargetAudit{}, e.err
	}
	a := TargetAudit{SurfaceSegmentable: *r.Surface, ReadingReachable: *r.Reading}
	if len(r.Candidates) > 0 {
		completeText(r.Candidates)
		a.Best = &r.Candidates[0]
		if a.Best.Text != target || !a.ReadingReachable {
			e.err = errors.New("目標診斷路徑與詞面或讀音不符")
		}
	}
	return a, e.err
}
