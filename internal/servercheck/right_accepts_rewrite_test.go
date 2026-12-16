//go:build nativecheck && !windows

package servercheck

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// 以舊設定檔和新設定檔各啟動一次，檢查服務回報與新開工作階段的按鍵行為一致。
func TestRightAcceptsRewriteSettingInServer(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			dir := t.TempDir()
			sock := filepath.Join(dir, "r.sock")
			config := `{"selection":"statistical","mixed_input":true}`
			if enabled {
				config = `{"selection":"statistical","mixed_input":true,"right_accepts_rewrite":true}`
			}
			if err := os.WriteFile(filepath.Join(dir, settings.FileName), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			startServer(t, serverBinary(t), "-data", toyData, "-user", filepath.Join(dir, "user.json"), "-socket", sock, "-legacy-socket", "")
			waitDial(t, sock)
			c := dialClient(t, sock)
			if got := c.health()["right_accepts_rewrite"]; got != strconv.FormatBool(enabled) {
				t.Fatalf("health: %q", got)
			}
			id := c.call(ipc.Envelope{Op: ipc.OpOpen, Version: proto.Version}).Session
			key := func(k string) *proto.Snapshot {
				return c.call(ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &proto.Request{Type: proto.Key, Key: k}}).Snapshot
			}
			for _, k := range "recieve" {
				key(string(k))
			}
			key(proto.KeyRight)
			want := "recieve"
			if enabled {
				want = "receive"
			}
			if got := key(proto.KeyEnter); got == nil || got.Commit != want {
				t.Fatalf("預期 %q，得到 %+v", want, got)
			}
		})
	}
}
