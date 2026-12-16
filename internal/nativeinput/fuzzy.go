package nativeinput

import (
	"time"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
)

// FuzzyModel 僅供離線評測，第一個按鍵送出前等候指定的模型完成暖機。
type FuzzyModel struct {
	Worker, Package string
	Threads         int
	Timeout         time.Duration
}

type FuzzyEval struct {
	Policy fuzzy.AutoPolicy
	Model  *FuzzyModel
}

type NeuralStats struct {
	Calls, Scored, Timeouts, Errors, Unavailable, TotalUS uint64
}

func (s NeuralStats) Missed() uint64 { return s.Timeouts + s.Errors + s.Unavailable }

func OpenFuzzy(server, data string, cfg fuzzy.Config, policy fuzzy.AutoPolicy, model *FuzzyModel) (*Evaluator, error) {
	opt := Options{Layout: "standard", Replay: true, Evaluation: true, FuzzyEval: &FuzzyEval{policy, model}}
	opt.SetFuzzy(cfg)
	c, err := Open(server, data, "", opt)
	if err != nil {
		return nil, err
	}
	return &Evaluator{input: c}, nil
}

// AutoChanges 在取消組字前一次取回近音修正紀錄與該輸入框累計的評分統計。
func (e *Evaluator) AutoChanges() []fuzzy.AutoChange {
	if e.err != nil {
		return nil
	}
	var changes []fuzzy.AutoChange
	changes, e.err = e.input.AutoChanges()
	return changes
}

func (e *Evaluator) NeuralStats() NeuralStats { return e.input.stats }
