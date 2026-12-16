// Package vocabtest 讓 REST 和 MCP 測試核對送給詞庫的每筆請求。
// 回覆取自同一組操作下的 Go 引擎，由 TestIPCAPICommands 另外與 C 服務核對。
package vocabtest

import (
	_ "embed"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

//go:embed testdata/api.json
var api []byte

type Step struct {
	Request proto.VocabRequest
	Reply   proto.VocabResponse
}

func Cases(t *testing.T) map[string][]Step {
	t.Helper()
	var cases map[string][]Step
	if err := json.Unmarshal(api, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

type Replay struct {
	t     *testing.T
	mu    sync.Mutex
	steps []Step
}

func New(t *testing.T) *Replay {
	t.Helper()
	steps, ok := Cases(t)[t.Name()]
	if !ok {
		t.Fatal("缺少詞庫指令測資")
	}
	r := &Replay{t: t, steps: steps}
	t.Cleanup(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if len(r.steps) > 0 {
			t.Errorf("還有 %d 筆未執行的詞庫指令", len(r.steps))
		}
	})
	return r
}

func (r *Replay) Vocab(q proto.VocabRequest) proto.VocabResponse {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.steps) == 0 {
		r.t.Errorf("多出詞庫指令 %+v", q)
		return proto.VocabResponse{}
	}
	s := r.steps[0]
	r.steps = r.steps[1:]
	if !reflect.DeepEqual(q, s.Request) {
		r.t.Errorf("詞庫指令 %+v，預期 %+v", q, s.Request)
	}
	return s.Reply
}
