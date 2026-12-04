package session

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
)

// 學到的計數帶讀音（#375，decode.ReadingAware）：包著 personal.Model 的評分器各自依它改寫句首機率的方式實作，
// 跟它的 Prob、PriorMass 一致。沒有實作的話會沿用 Model 的方法，Model 看到 self 不是自己就回報不支援，
// 解碼器改用不看讀音的算法（次要讀音封頂）。

func (m *loneScorer) ArcProb(_ any, left string, e lexicon.Entry) (float64, bool) {
	if left != lm.BOS {
		return m.Model.ReadingProb(left, e), true
	}
	// 句首的單字照含詞內的字頻（#374），跟 Prob 一致。
	if u, ok := m.chars.Of(e.Surface); ok {
		return m.Model.UnigramReadingProbOf(left, e, u), true
	}
	return m.Model.UnigramReadingProb(left, e), true
}

func (m *loneScorer) ReadingTerms(_ any, left string, e lexicon.Entry) (prior, prob float64, ok bool) {
	prob, _ = m.ArcProb(nil, left, e)
	return m.PriorMass(left, e.Surface), prob, true
}

func (m *documentScorer) ArcProb(_ any, left string, e lexicon.Entry) (float64, bool) {
	return m.mix(left, e.Surface, func(l, _ string) float64 { return m.Model.ReadingProb(l, e) }), true
}

func (m *documentScorer) ReadingTerms(_ any, left string, e lexicon.Entry) (prior, prob float64, ok bool) {
	prob, _ = m.ArcProb(nil, left, e)
	return m.PriorMass(left, e.Surface), prob, true
}

func (m *numberScorer) ArcProb(_ any, left string, e lexicon.Entry) (float64, bool) {
	return m.mix(left, e.Surface, func(l, _ string) float64 { return m.Model.ReadingProb(l, e) }), true
}

func (m *numberScorer) ReadingTerms(_ any, left string, e lexicon.Entry) (prior, prob float64, ok bool) {
	prob, _ = m.ArcProb(nil, left, e)
	return m.PriorMass(left, e.Surface), prob, true
}
