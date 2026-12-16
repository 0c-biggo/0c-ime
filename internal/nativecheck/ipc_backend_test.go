//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

// 以原先的玩具詞庫驗證 Go IPC 傳輸測試使用的回覆，並檢查忘記後的個人檔。
func TestIPCBackend(t *testing.T) {
	data := t.TempDir()
	if err := datapack.CompileTSV("../../testdata/toy", data); err != nil {
		t.Fatal(err)
	}
	var cases map[string][]struct {
		Input  ipc.Envelope
		Output json.RawMessage
	}
	if err := json.Unmarshal(dataRead(t, "../../bridge/ipc/testdata", "backend.json"), &cases); err != nil {
		t.Fatal(err)
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if name == "TestLearnedOpsSaveLearningData" {
				dataWrite(t, dir, "user.json", []byte(`{"Format":8,"Readings":{"麻婆豆腐\tㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ":true}}`))
			}
			p := startUserIPC(t, data, 0, filepath.Join(dir, "user.json"))
			c := p.dial(p.current)
			var opened uint64
			for i, step := range steps {
				if step.Input.Session > opened {
					opened = p.call(c, ipc.OpOpen).Session
					if opened != step.Input.Session {
						t.Fatalf("輸入框 %d，預期 %d", opened, step.Input.Session)
					}
				}
				got := frame(t, c, step.Input)
				if !reflect.DeepEqual(comparableFrame(t, got), comparableFrame(t, step.Output)) {
					t.Fatalf("第 %d 筆 %s，預期 %s", i+1, got, step.Output)
				}
			}
			for id := uint64(1); id <= opened; id++ {
				if !exchange(t, c, ipc.Envelope{Op: ipc.OpClose, Session: id}).OK {
					t.Fatal("關閉輸入框失敗")
				}
			}
			if !p.call(c, ipc.OpDrain).OK {
				t.Fatal("交接失敗")
			}
			p.wait()
			if name == "TestForgetSchedulesPersistenceWithoutCommit" || name == "TestLearnedOpsSaveLearningData" {
				var st struct{ Tombstones, Readings map[string]bool }
				if err := json.Unmarshal(dataRead(t, dir, "user.json"), &st); err != nil {
					t.Fatal(err)
				}
				if name == "TestForgetSchedulesPersistenceWithoutCommit" && !st.Tombstones["麻婆豆腐"] {
					t.Fatal("沒有保存忘記紀錄")
				}
				if name == "TestLearnedOpsSaveLearningData" && !st.Readings["麻婆豆腐\tㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ"] {
					t.Fatal("沒有復原讀音")
				}
			}
		})
	}
}
