package transcript

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestReplayReportsLineAndStops(t *testing.T) {
	const key = `{"type":"key","key":"a"}`
	for _, tc := range []struct {
		name, line string
		handlerErr error
		wantCalls  int
	}{
		{"parse", "{", nil, 0},
		{"handler", key, errors.New("沒有快照"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			calls := 0
			err := Replay(strings.NewReader(" # 註解 \n\n"+tc.line+"\n"+key), &out, func(proto.Request) (proto.Snapshot, error) {
				calls++
				return proto.Snapshot{}, tc.handlerErr
			})
			if err == nil || !strings.Contains(err.Error(), "第 3 行") || (tc.handlerErr != nil && !errors.Is(err, tc.handlerErr)) || out.String() != "# 註解\n\n" || calls != tc.wantCalls {
				t.Fatalf("輸出 %q，呼叫 %d 次，錯誤 %v", out.String(), calls, err)
			}
		})
	}
}

func TestReplayWriteFailure(t *testing.T) {
	for _, line := range []string{"# comment", `{"type":"commit"}`} {
		err := Replay(strings.NewReader(line), failedWriter{}, func(proto.Request) (proto.Snapshot, error) {
			return proto.Snapshot{}, nil
		})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("%q：%v", line, err)
		}
	}
}
