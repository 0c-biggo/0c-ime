package nativeinput

import (
	"errors"
	"math"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// EvalOptions 沿用 0c-eval 的報告格式。固定欄位描述逐鍵評測使用的輸入方式。
type EvalOptions struct {
	DocumentContextWeight float64
	PrefixAware           bool
	Suggest               struct {
		MinConf        float64
		MinSyllables   int
		AttentionCost  float64
		RewritePrefix  bool
		MinRewriteConf float64
	}
	Beam                 int
	Continue             float64
	SeparateContinuation bool
	FuzzyAuto            fuzzy.AutoPolicy
	PrefixCacheKeys      int
}

func (e *Evaluator) ProcessID() int { return e.input.cmd.Process.Pid }

func (e *Evaluator) DefaultOptions() EvalOptions {
	weight, ok := e.DocumentWeight()
	if !ok {
		weight = 0.1
	}
	o := EvalOptions{DocumentContextWeight: weight, PrefixAware: true, Beam: 8, Continue: 0.5, SeparateContinuation: true, FuzzyAuto: fuzzy.DefaultAutoPolicy()}
	o.Suggest.MinConf = 0.4
	o.Suggest.MinSyllables = 1
	o.Suggest.AttentionCost = 0.5
	o.Suggest.MinRewriteConf = 0.7
	return o
}

// Tune 從空白個人模型開始，vocab 僅供本次重播，add 走分批手動加詞流程。
func (e *Evaluator) Tune(o EvalOptions, mu float64, vocab []byte, add bool) error {
	if e.err != nil {
		return e.err
	}
	req := map[string]any{"op": "fresh", "weight": o.DocumentContextWeight, "tuning": struct {
		EvalOptions
		Mu float64
	}{o, mu}, "add": add}
	if vocab != nil {
		if !utf8.Valid(vocab) {
			return errors.New("自訂詞彙檔不是有效的 UTF-8")
		}
		req["vocab"] = string(vocab)
	}
	var reply struct{ Ready, Tuned bool }
	e.err = e.input.exchange(req, &reply)
	if e.err == nil && (!reply.Ready || !reply.Tuned) {
		e.err = errors.New("0c-server 未確認評測參數，請使用配對版本")
	}
	return e.err
}

// Compare 以相同模型評估無限制的首選與鎖住參考詞的完整路徑。
func (e *Evaluator) Compare(reading []zhuyin.Syllable, words []string) (output, reference float64, err error) {
	if e.err != nil {
		return 0, 0, e.err
	}
	var reply struct{ Output, Reference *float64 }
	e.err = e.input.exchange(map[string]any{"op": "compare", "reading": reading, "words": words}, &reply)
	score := func(p *float64) float64 {
		if p == nil {
			return math.Inf(-1)
		}
		return *p
	}
	return score(reply.Output), score(reply.Reference), e.err
}
