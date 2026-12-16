//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/transcript"
)

// 與 core/behavior 共用已核對的 CLI 逐鍵紀錄。答案只讀磁碟上的 golden，
// 不呼叫 Go 參考引擎。將 C 回覆轉回 CLI 的 JSONL 欄位順序後逐位元組核對。
func TestIPCTranscripts(t *testing.T) {
	data := t.TempDir()
	if err := datapack.CompileTSV("../../testdata/toy", data); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob("../../testdata/transcripts/*.req.jsonl")
	if err != nil || len(paths) == 0 {
		t.Fatalf("找不到逐鍵紀錄：%v", err)
	}
	for _, path := range paths {
		base := strings.TrimSuffix(path, ".req.jsonl")
		t.Run(filepath.Base(base), func(t *testing.T) {
			reqs, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reqs.Close()
			want, err := os.ReadFile(base + ".golden.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			p := startIPC(t, data, 0)
			c := p.dial(p.current)
			id := p.call(c, "open").Session
			var out bytes.Buffer
			err = transcript.Replay(reqs, &out, func(req proto.Request) (proto.Snapshot, error) {
				r := exchange(t, c, ipc.Envelope{Op: "handle", Session: id, Req: &req})
				if !r.OK || r.Snapshot == nil {
					return proto.Snapshot{}, errors.New("沒有快照：" + r.Error)
				}
				return *r.Snapshot, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			exchange(t, c, ipc.Envelope{Op: "close", Session: id})
			p.call(c, "drain")
			p.wait()
			if !bytes.Equal(out.Bytes(), want) {
				t.Fatalf("C 快照與 golden 不同：\n%s", out.Bytes())
			}
		})
	}
}
