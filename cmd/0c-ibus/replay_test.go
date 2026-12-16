//go:build linux

package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 舊版 Go 引擎對各外殼測試的逐鍵回覆。TestIPCIBus 另用實際 C 服務驗證同一批資料。
// 同一個測試遇到重啟或切換設定時，依啟動順序各用一組。
//
//go:embed testdata/engine.json
var ibusCases []byte

type replaySettings struct {
	SharedMode      bool   `json:"Shared"`
	StartEnglish    bool   `json:"English"`
	CtrlPunct       bool   `json:"Ctrl"`
	CapsLockEnglish bool   `json:"Caps"`
	SelectionKeys   string `json:"Keys"`
	Preview02       bool   `json:"Vocab"`
	Pages           bool
}

type replayRun struct {
	replaySettings
	Steps []struct {
		ID       uint64
		Request  proto.Request
		Snapshot proto.Snapshot
	}
}

var recordings = sync.OnceValues(func() (map[string][]replayRun, error) {
	var tests map[string][]replayRun
	err := json.Unmarshal(ibusCases, &tests)
	return tests, err
})

var nextRun sync.Map // *testing.T -> *atomic.Int64

type replayEngine struct {
	replaySettings
	mu        sync.Mutex
	t         *testing.T
	run       replayRun
	next      uint64
	composing map[uint64]bool
	switches  []bool
}

func toyEngine(t *testing.T) *replayEngine {
	t.Helper()
	tests, err := recordings()
	if err != nil {
		t.Fatal(err)
	}
	runs := tests[t.Name()]
	n, ok := nextRun.LoadOrStore(t, new(atomic.Int64))
	count := n.(*atomic.Int64)
	if !ok {
		t.Cleanup(func() {
			nextRun.Delete(t)
			if got := count.Load(); got != int64(len(runs)) {
				t.Errorf("啟動 %v 次，預期 %d 次", got, len(runs))
			}
		})
	}
	i := int(count.Add(1)) - 1
	if i >= len(runs) {
		t.Fatalf("缺少第 %d 次啟動的資料", i+1)
	}
	e := &replayEngine{t: t, run: runs[i], composing: make(map[uint64]bool)}
	t.Cleanup(func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.replaySettings != e.run.replaySettings {
			t.Errorf("引擎設定 %+v，預期 %+v", e.replaySettings, e.run.replaySettings)
		}
		if len(e.run.Steps) > 0 {
			t.Errorf("第 %d 次啟動剩餘 %d 個按鍵請求", i+1, len(e.run.Steps))
		}
	})
	return e
}

func (e *replayEngine) OpenSession() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.next++
	e.composing[e.next] = false
	return e.next
}

func (e *replayEngine) CloseSession(id uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.composing, id)
}

func (e *replayEngine) Sessions() (total, composing int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, active := range e.composing {
		if active {
			composing++
		}
	}
	return len(e.composing), composing
}

func (e *replayEngine) Do(id uint64, q proto.Request) (proto.Snapshot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.run.Steps) == 0 {
		err := fmt.Errorf("多出輸入框 %d 請求 %+v", id, q)
		e.t.Error(err)
		return proto.Snapshot{}, err
	}
	step := e.run.Steps[0]
	e.run.Steps = e.run.Steps[1:]
	if step.ID != id || !reflect.DeepEqual(q, step.Request) {
		e.t.Errorf("輸入框 %d 請求 %+v，預期 %d %+v", id, q, step.ID, step.Request)
	}
	if q.Type == proto.OutputSimplified {
		e.switches = append(e.switches, q.On)
	}
	e.composing[id] = len(step.Snapshot.Preedit) > 0
	return step.Snapshot, nil
}

func (e *replayEngine) simplifiedRequests() []bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.switches
}

func (e *replayEngine) Vocab(q proto.VocabRequest) proto.VocabResponse {
	e.t.Errorf("多出詞庫請求 %+v", q)
	return proto.VocabResponse{}
}
