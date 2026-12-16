//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

// 用出貨的 C IPC 和原先 IBus 測試的 Go 快照逐筆核對。另查最後一次重排
// 收到的數字前文和簡繁切換寫入設定的順序，兩者都不能從畫面判斷。
func TestIPCIBus(t *testing.T) {
	var cases map[string][]struct {
		Shared, English, Caps, Ctrl, Vocab, Pages bool
		Keys                                      string
		DigitBefore                               *bool
		Steps                                     []struct {
			ID       uint64
			Request  proto.Request
			Snapshot json.RawMessage
		}
	}
	if err := json.Unmarshal(dataRead(t, "../../cmd/0c-ibus/testdata", "engine.json"), &cases); err != nil {
		t.Fatal(err)
	}
	toy, pages, src := t.TempDir(), t.TempDir(), t.TempDir()
	if err := datapack.CompileTSV("../../testdata/toy", toy); err != nil {
		t.Fatal(err)
	}
	// 舊記憶體詞庫同分時先選最早加入的「是」。二進位詞庫同分依字序，
	// 且詞頻量化會讓 1e-4 低於常用門檻。測試資料明確指定首選並避開門檻。
	var lex, lm strings.Builder
	for _, w := range "是事世市式室試視示士勢氏仕侍誓適釋飾" {
		fmt.Fprintf(&lex, "%c\tㄕˋ\t1\n", w)
		freq := 0.0002
		if w == '是' {
			freq = 0.0003
		}
		fmt.Fprintf(&lm, "%c\t%g\n", w, freq)
	}
	dataWrite(t, src, "lexicon.tsv", []byte(lex.String()))
	dataWrite(t, src, "lm.tsv", []byte(lm.String()))
	if err := datapack.CompileTSV(src, pages); err != nil {
		t.Fatal(err)
	}
	for name, runs := range cases {
		for i, r := range runs {
			if len(r.Steps) == 0 { // 只查詢外殼功能的連線
				continue
			}
			t.Run(fmt.Sprintf("%s/%d", name, i+1), func(t *testing.T) {
				data := toy
				if r.Pages {
					data = pages
				}
				// testdata/ipc.c 的 IBUS 選項。
				flags := 1<<19 | btoi(r.Shared) | btoi(r.English)<<1 |
					btoi(r.Caps)<<20 | btoi(r.Ctrl)<<21 | btoi(r.Keys == "asdfghjkl;")<<22 |
					btoi(r.Vocab)<<23 | btoi(r.DigitBefore != nil)<<24
				p := startIPC(t, data, flags)
				c := p.dial(p.current)
				var opened uint64
				var saves strings.Builder
				for n, step := range r.Steps {
					if step.ID > opened {
						opened = p.call(c, ipc.OpOpen).Session
						if opened != step.ID {
							t.Fatalf("輸入框 %d，預期 %d", opened, step.ID)
						}
					}
					q := step.Request
					if q.Type == proto.OutputSimplified {
						if q.On {
							saves.WriteByte('S')
						} else {
							saves.WriteByte('T')
						}
					}
					raw := frame(t, c, ipc.Envelope{Op: ipc.OpHandle, Session: step.ID, Req: &q})
					got := comparableFrame(t, raw)
					if got["ok"] != true || !reflect.DeepEqual(got["snapshot"], comparableFrame(t, step.Snapshot)) {
						t.Fatalf("第 %d 步 %s，預期 %s", n+1, raw, step.Snapshot)
					}
				}
				for id := uint64(1); id <= opened; id++ {
					if !exchange(t, c, ipc.Envelope{Op: ipc.OpClose, Session: id}).OK {
						t.Fatal("關閉失敗")
					}
				}
				if !p.call(c, ipc.OpDrain).OK {
					t.Fatal("交接失敗")
				}
				digit := -1
				if r.DigitBefore != nil {
					digit = btoi(*r.DigitBefore)
				}
				if got, want := p.wait(), fmt.Sprintf("%sdigit=%d", saves.String(), digit); got != want {
					t.Fatalf("簡繁存檔及數字前文 %q，預期 %q", got, want)
				}
			})
		}
	}
}
