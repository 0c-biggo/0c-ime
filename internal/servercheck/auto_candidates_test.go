//go:build nativecheck && !windows

package servercheck

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// 以舊設定檔和新設定檔各啟動一次，檢查服務回報與新開工作階段的按鍵行為一致。
func TestAutoCandidatesSettingInServer(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			if enabled && product.Zigen {
				t.Skip("靈犀字根沒有這項功能：打字時預覽候選")
			}
			dir := t.TempDir()
			sock := filepath.Join(dir, "r.sock")
			config := `{"selection":"statistical"}`
			if enabled {
				config = `{"selection":"statistical","auto_candidates":true}`
			}
			if err := os.WriteFile(filepath.Join(dir, settings.FileName), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			startServer(t, serverBinary(t), "-data", toyData, "-user", filepath.Join(dir, "user.json"), "-socket", sock, "-legacy-socket", "")
			waitDial(t, sock)
			c := dialClient(t, sock)
			if got := c.health()["auto_candidates"]; got != strconv.FormatBool(enabled) {
				t.Fatalf("health: %q", got)
			}
			id := c.call(ipc.Envelope{Op: ipc.OpOpen, Version: proto.Version}).Session
			key := func(k string) *proto.Snapshot {
				return c.call(ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &proto.Request{Type: proto.Key, Key: k}}).Snapshot
			}
			for _, k := range "ru/" {
				key(string(k))
			}
			got := key("3")
			if got == nil || got.Text() != "景" || (got.Candidates != nil) != enabled {
				t.Fatalf("打完 ㄐㄧㄥˇ：%+v", got)
			}
			if enabled {
				if menu := got.Candidates; !menu.Preview || menu.Highlight != -1 || menu.StepKeys || menu.Title == "" {
					t.Fatalf("預覽狀態：%+v", menu)
				}
				if len(got.Candidates.Items) < 2 {
					t.Fatal("預覽缺少第二項")
				}
				pick := proto.Request{Type: proto.Select, Index: got.Candidates.Items[1].ID}
				if got := c.call(ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &pick}).Snapshot; got == nil || got.Text() != "警" || got.Candidates != nil || got.Commit != "" {
					t.Fatalf("按 Shift＋2 後應收起候選並繼續組字：%+v", got)
				}
			} else {
				if got := key(proto.KeyDown); got == nil || got.Candidates == nil || got.Candidates.Preview {
					t.Fatalf("舊設定按 ↓ 應進入一般選字：%+v", got)
				}
				key("2")
			}
			if got := key(proto.KeyEnter); got == nil || got.Commit != "警" {
				t.Fatalf("提交：%+v", got)
			}
		})
	}
}
