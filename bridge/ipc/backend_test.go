package ipc

import (
	_ "embed"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 以玩具詞庫擷取的 Go 回覆，另由 internal/nativecheck 的 TestIPCBackend 核對 C 服務。
// 測試只需追蹤各輸入框是否組字中，讓交接與連線清理走原本的 IPC 流程。
//
//go:embed testdata/backend.json
var backendCases []byte

type backendStep struct {
	Input  Envelope
	Output Reply
}

type replayBackend struct {
	t         *testing.T
	mu        sync.Mutex
	next      uint64
	composing map[uint64]bool
	steps     []backendStep
}

func toyEngine(t *testing.T) *replayBackend {
	t.Helper()
	var cases map[string][]backendStep
	if err := json.Unmarshal(backendCases, &cases); err != nil {
		t.Fatal(err)
	}
	b := &replayBackend{t: t, composing: make(map[uint64]bool), steps: cases[t.Name()]}
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if len(b.steps) > 0 {
			t.Errorf("剩餘 %d 筆 IPC 指令未執行", len(b.steps))
		}
	})
	return b
}

func (b *replayBackend) OpenSession() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	b.composing[b.next] = false
	return b.next
}

func (b *replayBackend) CloseSession(id uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.composing, id)
}

func (b *replayBackend) Sessions() (total, composing int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, active := range b.composing {
		if active {
			composing++
		}
	}
	return len(b.composing), composing
}

func (b *replayBackend) take(input Envelope) Reply {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.steps) == 0 {
		b.t.Errorf("多出 IPC 指令 %+v", input)
		return Reply{}
	}
	step := b.steps[0]
	b.steps = b.steps[1:]
	if !reflect.DeepEqual(input, step.Input) {
		b.t.Errorf("IPC 指令 %+v %+v，預期 %+v %+v", input.Req, input.Vocab, step.Input.Req, step.Input.Vocab)
	}
	if snap := step.Output.Snapshot; snap != nil {
		if _, ok := b.composing[input.Session]; !ok {
			b.t.Errorf("找不到輸入框 %d", input.Session)
		}
		b.composing[input.Session] = len(snap.Preedit) > 0
	}
	return step.Output
}

func (b *replayBackend) Do(id uint64, r proto.Request) (proto.Snapshot, error) {
	s := b.take(Envelope{Op: OpHandle, Session: id, Req: &r}).Snapshot
	if s == nil {
		return proto.Snapshot{}, errors.New("缺少組字快照")
	}
	return *s, nil
}

func (b *replayBackend) Vocab(q proto.VocabRequest) proto.VocabResponse {
	v := b.take(Envelope{Op: OpVocab, Vocab: &q}).Vocab
	if v == nil {
		b.t.Error("缺少詞庫回覆")
		return proto.VocabResponse{}
	}
	return *v
}
