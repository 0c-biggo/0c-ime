package nativeinput

import (
	"errors"
	"time"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// FreshKeyboard 在相同資料包上重開離線輸入框。套用指定的鍵盤設定，清除前文與個人資料。
func (e *Evaluator) FreshKeyboard(opts Options) error {
	if e.err != nil {
		return e.err
	}
	if opts.FuzzyEval != nil {
		return errors.New("鍵盤評測不載入模型")
	}
	var reply struct{ Ready, Keyboard bool }
	weight, _ := e.DocumentWeight()
	e.err = e.input.exchange(map[string]any{"op": "fresh", "weight": weight, "keyboard": opts}, &reply)
	if e.err == nil && (!reply.Ready || !reply.Keyboard) {
		e.err = errors.New("0c-server 未確認鍵盤評測設定")
	}
	return e.err
}

// RestoreKeyboard 從個人資料快照重開鍵盤評測，保留學習紀錄和模擬時間，清空組字及前文。
func (e *Evaluator) RestoreKeyboard(opts Options, store []byte) error {
	_, err := e.load(store, -1, -1, true, &opts)
	return err
}

// Timed 只回報 zc_handle 的牆鐘時間，不含程序往返。
func (e *Evaluator) Timed(r proto.Request) (proto.Snapshot, time.Duration, error) {
	var reply struct {
		Snapshot *proto.Snapshot
		Duration *time.Duration `json:"engine_ns"`
	}
	if e.err == nil {
		e.err = e.input.exchange(r, &reply)
	}
	if e.err == nil && (reply.Snapshot == nil || reply.Duration == nil || *reply.Duration < 0) {
		e.err = errors.New("輸入框缺少快照或處理時間")
	}
	if e.err != nil {
		return proto.Snapshot{}, 0, e.err
	}
	return *reply.Snapshot, *reply.Duration, nil
}
