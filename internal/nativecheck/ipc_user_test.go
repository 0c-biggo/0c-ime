//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

func userService(t *testing.T) *ipcProbe {
	t.Helper()
	data := t.TempDir()
	if err := datapack.CompileTSV("../../testdata/toy", data); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dataWrite(t, dir, "user.json", []byte(`{"Format":8,"Phrases":{"陳怡君":"ㄔㄣˊ ㄧˊ ㄐㄩㄣ"},"PhraseOrder":["陳怡君"]}`))
	return startUserIPC(t, data, 0, filepath.Join(dir, "user.json"))
}

func checkUserFile(t *testing.T, path string, count, commits int) {
	t.Helper()
	var st struct {
		Phrases        map[string]string
		Tombstones     map[string]bool
		Uses           map[string]float64
		EvidenceByWord map[string]json.RawMessage
	}
	dir := filepath.Dir(path)
	if err := json.Unmarshal(dataRead(t, dir, "user.json"), &st); err != nil {
		t.Fatal(err)
	}
	if st.Phrases["陳怡君"] != "ㄔㄣˊ ㄧˊ ㄐㄩㄣ" || st.EvidenceByWord["我"] == nil {
		t.Fatalf("既有片語或新提交遺失 %+v", st)
	}
	// 第一次被動提交可能只留下證據，重複輸入後才有使用次數。
	if commits > 1 && st.Uses["我"] != float64(commits) {
		t.Fatalf("提交次數 %v，預期 %d", st.Uses["我"], commits)
	}
	for i := range count {
		if !st.Tombstones[fmt.Sprint("詞", i)] {
			t.Fatalf("遺失忘記紀錄 %d，共 %d 筆", i, len(st.Tombstones))
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "user.json.") {
			t.Errorf("暫存檔還在 %s", f.Name())
		}
	}
}

func TestSaveUserReplacesFileAndLeavesNoTemp(t *testing.T) {
	p := userService(t)
	c := p.dial(p.current)
	id := p.call(c, ipc.OpOpen).Session
	if p.typeAt(c, id, "ji3\n").Commit != "我" {
		t.Fatal("提交失敗")
	}
	p.advance(c)
	checkUserFile(t, p.user, 0, 1)
	if !p.call(c, ipc.OpDrain).OK {
		t.Fatal("交接失敗")
	}
	p.wait()
	checkUserFile(t, p.user, 0, 1)
}

// 兩條連線分別送出文字與觸發立即存檔，交接後必須同時保有新舊資料。
func TestSaveUserWhileCommitting(t *testing.T) {
	p := userService(t)
	a, b := p.dial(p.current), p.dial(p.legacy)
	first, second := p.call(a, ipc.OpOpen).Session, p.call(b, ipc.OpOpen).Session
	const count, commits = 200, 50
	t.Run("clients", func(t *testing.T) {
		t.Run("forget", func(t *testing.T) {
			t.Parallel()
			for i := range count {
				req := proto.Request{Type: proto.Forget, Word: fmt.Sprint("詞", i)}
				if !exchange(t, a, ipc.Envelope{Op: ipc.OpHandle, Session: first, Req: &req}).OK {
					t.Fatalf("忘記失敗 %d", i)
				}
			}
		})
		t.Run("commit", func(t *testing.T) {
			t.Parallel()
			for range commits {
				for _, key := range []string{"j", "i", "3", "Enter"} {
					req := proto.Request{Type: proto.Key, Key: key}
					r := exchange(t, b, ipc.Envelope{Op: ipc.OpHandle, Session: second, Req: &req})
					if !r.OK || r.Snapshot == nil || key == "Enter" && r.Snapshot.Commit != "我" {
						t.Fatalf("按鍵 %s 失敗 %+v", key, r)
					}
				}
			}
		})
	})
	if !p.call(a, ipc.OpDrain).OK {
		t.Fatal("交接失敗")
	}
	p.wait()
	checkUserFile(t, p.user, count, commits)
}
