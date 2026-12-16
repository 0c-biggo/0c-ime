package nativeinput

import (
	"errors"
	"unicode/utf8"
)

// Simulate 在空白輸入框載入指定的個人資料，不使用系統時鐘。nil 表示從空白模型開始。
func (e *Evaluator) Simulate(store []byte, habitLift float64) (int64, error) {
	return e.load(store, habitLift, -1, false, nil)
}

// Restore 只載入存檔原有的時間與資料，保留未設定時鐘的舊檔。負的 typePrior 表示採用預設值。
func (e *Evaluator) Restore(store []byte, typePrior float64) (int64, error) {
	return e.load(store, -1, typePrior, true, nil)
}

func (e *Evaluator) load(store []byte, habitLift, typePrior float64, preserve bool, keyboard *Options) (int64, error) {
	weight, _ := e.DocumentWeight()
	req := map[string]any{"op": "simulate", "weight": weight, "habit_lift": habitLift}
	if preserve {
		req["preserve_clock"] = true
		req["type_prior"] = typePrior
	}
	if keyboard != nil {
		if keyboard.FuzzyEval != nil {
			return 0, errors.New("鍵盤評測不載入模型")
		}
		req["keyboard"] = keyboard
	}
	if store != nil {
		if !utf8.Valid(store) {
			return 0, errors.New("個人資料不是有效的 UTF-8")
		}
		req["store"] = string(store)
	}
	var reply struct {
		Time     *int64
		Restored bool
		Keyboard bool
	}
	if e.err == nil {
		e.err = e.input.exchange(req, &reply)
		if e.err == nil {
			switch {
			case reply.Time == nil:
				e.err = errors.New("未收到模擬起始時間")
			case preserve && !reply.Restored:
				e.err = errors.New("0c-server 未確認還原個人資料")
			case keyboard != nil && !reply.Keyboard:
				e.err = errors.New("0c-server 未確認鍵盤評測設定")
			}
		}
	}
	if e.err != nil {
		return 0, e.err
	}
	return *reply.Time, nil
}

func (e *Evaluator) Advance(now int64) error {
	if e.err == nil {
		var reply struct{ Ready bool }
		e.err = e.input.exchange(map[string]any{"op": "advance", "time": now}, &reply)
		if e.err == nil && !reply.Ready {
			e.err = errors.New("未更新模擬時間")
		}
	}
	return e.err
}

// Store 只讀取目前的 user.json 內容，不執行每日清理或寫入檔案。
func (e *Evaluator) Store() ([]byte, error) {
	var reply struct{ Store string }
	if e.err == nil {
		e.err = e.input.exchange(map[string]string{"op": "store"}, &reply)
		if e.err == nil && reply.Store == "" {
			e.err = errors.New("未收到模擬個人資料")
		}
	}
	return []byte(reply.Store), e.err
}

// PrunePolicy 中的負值沿用 C 核心預設，零是明確覆寫。
type PrunePolicy struct {
	Share, Margin, Evidence float64
	MaxPairs, MaxEvidence   int
}

type PruneStats struct {
	Bi, Ctx, Uni, Uses, EvidenceByContext, EvidenceByWord, Confirmed, ZhuyinKeys, PhraseSeen int
}

func (e *Evaluator) Prune(policy PrunePolicy) (PruneStats, error) {
	var reply struct{ Stats *PruneStats }
	if e.err == nil {
		e.err = e.input.exchange(map[string]any{"op": "prune", "policy": policy}, &reply)
		if e.err == nil && reply.Stats == nil {
			e.err = errors.New("未收到清理統計")
		}
	}
	if e.err != nil {
		return PruneStats{}, e.err
	}
	return *reply.Stats, nil
}

// Probability 查詢系統詞對加上個人計數後的機率，合併所有讀音。
func (e *Evaluator) Probability(left, word string) (float64, error) {
	var reply struct{ Probability *float64 }
	if e.err == nil {
		e.err = e.input.exchange(map[string]string{"op": "probability", "left": left, "word": word}, &reply)
		if e.err == nil && reply.Probability == nil {
			e.err = errors.New("未收到詞對機率")
		}
	}
	if e.err != nil {
		return 0, e.err
	}
	return *reply.Probability, nil
}
