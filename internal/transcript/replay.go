// Package transcript 讀寫 CLI 的逐鍵 JSONL 紀錄。每次重播由呼叫端提供獨立的輸入框。
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// Replay 逐行送出請求，依協定的欄位順序寫回快照。保留空白行與 # 註解。
func Replay(in io.Reader, out io.Writer, do func(proto.Request) (proto.Snapshot, error)) error {
	sc := bufio.NewScanner(in)
	enc := json.NewEncoder(out)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] == '#' {
			if _, err := fmt.Fprintf(out, "%s\n", line); err != nil {
				return fmt.Errorf("第 %d 行：%w", n, err)
			}
			continue
		}
		var req proto.Request
		if err := json.Unmarshal(line, &req); err != nil {
			return fmt.Errorf("第 %d 行：請求格式錯誤：%w", n, err)
		}
		snap, err := do(req)
		if err != nil {
			return fmt.Errorf("第 %d 行：%w", n, err)
		}
		if err := enc.Encode(snap); err != nil {
			return fmt.Errorf("第 %d 行：%w", n, err)
		}
	}
	return sc.Err()
}
