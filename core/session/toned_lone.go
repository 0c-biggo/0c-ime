package session

import "github.com/0c-biggo/0c-ime/core/lm"

// #380 只看整段組字恰好一個有聲調的音節。字面英數、標點隔出的單字仍在句中。
func (s *Session) loneToned() bool {
	return len(s.syls) == 1 && s.loneSyllable(0) && len(s.locks) == 0 && len(s.nine) == 0 &&
		!s.syls[0].Untoned() && !s.syls[0].Abbreviated() && !s.digitBefore() && s.neuralLeft == ""
}

// 詞頭僅小幅領先時，完整單字的字頻至少多三分之一才改選。破音字以讀音權重估算，
// 學過或自訂的長詞保留原本的詞頭與補全。
func (s *Session) preferLoneCharacter(single, head, full string) bool {
	if s.model.ObservedPair(lm.BOS, full) || s.model.IsVocab(full) {
		return false
	}
	var weight float64
	var eligible bool
	for _, e := range s.dec.Lex.Exact(s.syls) {
		switch e.Surface {
		case single:
			eligible = e.PRW >= 1 && !e.Rare && !e.Correction
		case head:
			weight = e.PRW
		}
	}
	if !eligible || weight == 0 {
		return false
	}
	mass := lm.CharMass(s.model.LM, head) * weight
	return mass > 0 && 3*lm.CharMass(s.model.LM, single) >= 4*mass
}
