//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"encoding/json"
	"sync"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
)

// 一個測試行程依序核對訊框、清除或送字後的個人資料，以及每次改詞後的完整詞庫。
type ipcExpected struct {
	reply func(ipc.Envelope) json.RawMessage
	user  func() string
	vocab func() string
}

type ipcRecord struct {
	Flags                int
	Frames, Users, Vocab []json.RawMessage
}

var ipcRecords = sync.OnceValues(func() (map[string]ipcRecord, error) {
	var records map[string]ipcRecord
	err := loadRecorded("IPC", &records)
	return records, err
})

func (p *ipcProbe) recorded(flags int) ipcExpected {
	p.Helper()
	records, err := ipcRecords()
	if err != nil {
		p.Fatal(err)
	}
	return p.replayIPC(flags, records)
}

func (p *ipcProbe) replayIPC(flags int, records map[string]ipcRecord) ipcExpected {
	p.Helper()
	r, ok := records[p.Name()]
	if !ok || r.Flags != flags {
		p.Fatalf("找不到設定 %d 的固定回覆", flags)
	}
	p.Cleanup(func() {
		if len(r.Frames)+len(r.Users)+len(r.Vocab) != 0 {
			p.Errorf("還有 %d 個訊框、%d 份個人資料、%d 份詞庫未驗證", len(r.Frames), len(r.Users), len(r.Vocab))
		}
	})
	take := func(list *[]json.RawMessage, kind string) json.RawMessage {
		p.Helper()
		if len(*list) == 0 {
			p.Fatalf("多出未預期的%s", kind)
		}
		v := (*list)[0]
		*list = (*list)[1:]
		return v
	}
	return ipcExpected{
		reply: func(ipc.Envelope) json.RawMessage { return take(&r.Frames, "回覆") },
		user:  func() string { return string(take(&r.Users, "個人資料")) },
		vocab: func() string {
			// 還原 vocab.Set.Save 的縮排，沿用逐位元組的存檔檢查。
			var b bytes.Buffer
			if err := json.Indent(&b, take(&r.Vocab, "詞庫"), "", " "); err != nil {
				p.Fatal(err)
			}
			b.WriteByte('\n')
			return b.String()
		},
	}
}
