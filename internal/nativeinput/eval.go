package nativeinput

import (
	"errors"
	"strings"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Evaluator 在同一個 C 行程裡逐例重播。第一個失敗後停止送出請求，
// 呼叫端在採計每一段結果之前檢查 Err。
type Evaluator struct {
	input *Input
	err   error
}

func OpenEvaluator(server, data string) (*Evaluator, error) {
	c, err := Open(server, data, "", Options{Layout: "standard", Replay: true, Evaluation: true})
	if err != nil {
		return nil, err
	}
	return &Evaluator{input: c}, nil
}

// DocumentWeight 在資料包沒有明示前文權重時回傳 false，包括格式 1。
func (e *Evaluator) DocumentWeight() (float64, bool) {
	if e.input.weight == nil {
		return 0, false
	}
	return *e.input.weight, true
}

func (e *Evaluator) ServerPath() string { return e.input.server }
func (e *Evaluator) Close() error       { return e.input.Close() }
func (e *Evaluator) Err() error         { return e.err }

// Fresh 清除上一例的文件前文、組字、學習及撤銷紀錄，保留系統詞庫。
func (e *Evaluator) Fresh(weight float64) error {
	return e.fresh(weight, false, false)
}

// FreshCapture 使用資料包的前文權重，觀察重排請求，不載入模型或改選。
func (e *Evaluator) FreshCapture(partial bool) error {
	weight, _ := e.DocumentWeight()
	return e.fresh(weight, true, partial)
}

func (e *Evaluator) fresh(weight float64, capture, partial bool) error {
	if e.err != nil {
		return e.err
	}
	var reply struct{ Ready, Capture bool }
	e.err = e.input.exchange(map[string]any{"op": "fresh", "weight": weight, "capture": capture, "partial": partial}, &reply)
	if e.err == nil && !reply.Ready {
		e.err = errors.New("無法重建評測輸入框")
	}
	if e.err == nil && capture && !reply.Capture {
		e.err = errors.New("0c-server 未啟用重排請求紀錄")
	}
	return e.err
}

func (e *Evaluator) Do(r proto.Request) (snap proto.Snapshot) {
	if e.err == nil {
		snap, e.err = e.input.Do(r)
	}
	return snap
}

func (e *Evaluator) Total() (float64, error) {
	var reply struct{ Total *float64 }
	if e.err == nil {
		e.err = e.input.exchange(map[string]string{"op": "total"}, &reply)
		if e.err == nil && reply.Total == nil {
			e.err = errors.New("未收到學習總權重")
		}
	}
	if e.err != nil {
		return 0, e.err
	}
	return *reply.Total, nil
}

// Type 依大千鍵盤逐鍵輸入，包含一聲空白鍵。
func (e *Evaluator) Type(ys []zhuyin.Syllable) (snap proto.Snapshot) {
	for _, y := range ys {
		for _, k := range layout.Standard.Keys(y) {
			snap = e.Do(proto.Request{Type: proto.Key, Key: string(k)})
		}
	}
	return snap
}

// RankingRequest 保留大千逐音節評測的 JSON 格式。未啟用前文、數字、聲調遮罩或文字模式。
type RankingRequest struct {
	AllowPartial bool              `json:"allow_partial,omitempty"`
	Revision     int               `json:"revision"`
	Reading      []zhuyin.Syllable `json:"reading"`
	Candidates   []Hypothesis      `json:"candidates"`
}

// CaptureSyllable 只回傳此音節內最後一次實際送評的請求，沒有時回傳 nil。
func (e *Evaluator) CaptureSyllable(y zhuyin.Syllable) (proto.Snapshot, *RankingRequest, error) {
	var snap proto.Snapshot
	var request *RankingRequest
	for _, k := range layout.Standard.Keys(y) {
		if e.err != nil {
			break
		}
		var reply struct {
			Snapshot *proto.Snapshot
			Ranking  *RankingRequest
		}
		e.err = e.input.exchange(proto.Request{Type: proto.Key, Key: string(k)}, &reply)
		if e.err != nil {
			break
		}
		if reply.Snapshot == nil {
			e.err = errors.New("0c-server 沒有回傳快照")
			break
		}
		snap = *reply.Snapshot
		if reply.Ranking != nil {
			request = reply.Ranking
			request.Revision = snap.Revision
			completeText(request.Candidates)
		}
	}
	return snap, request, e.err
}

type Pair struct {
	Left, Commit, Suffix proto.Snapshot
}

// CrossCommit 僅用引擎實際提交取得的確認碼，不傳送參考文字。
func (e *Evaluator) CrossCommit(weight float64, left, right []zhuyin.Syllable) (Pair, error) {
	if err := e.Fresh(weight); err != nil {
		return Pair{}, err
	}
	e.Do(proto.Request{Type: proto.Context, ContextEnabled: true})
	var p Pair
	p.Left = e.Type(left)
	p.Commit = e.Do(proto.Request{Type: proto.Commit})
	e.Do(proto.Request{Type: proto.Context, On: true, ContextID: p.Commit.ContextID})
	p.Suffix = e.Type(right)
	return p, e.Err()
}

// Hypothesis 和 Segment 保留離線評測 JSONL 的欄位順序。精確讀音不會產生 Matched。
type Hypothesis struct {
	Text     string    `json:"text"`
	LogScore float64   `json:"log_score"`
	Segments []Segment `json:"segments"`
}

type Segment struct {
	Word                string
	Start, End          int
	Partial, Correction bool
	Matched             string
}

// NBest 使用這一例的實際學習與已確認前文。輸入只含讀音，不注入目標詞。
func (e *Evaluator) NBest(reading []zhuyin.Syllable, k int) ([]Hypothesis, error) {
	if e.err != nil {
		return nil, e.err
	}
	var reply struct{ Candidates []Hypothesis }
	e.err = e.input.exchange(map[string]any{"op": "nbest", "reading": reading, "k": k}, &reply)
	if e.err != nil {
		return nil, e.err
	}
	completeText(reply.Candidates)
	return reply.Candidates, nil
}

func completeText(rows []Hypothesis) {
	for i, h := range rows {
		var b strings.Builder
		for _, seg := range h.Segments {
			b.WriteString(seg.Word)
		}
		rows[i].Text = b.String()
	}
}
