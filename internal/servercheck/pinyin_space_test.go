//go:build nativecheck && !windows

package servercheck

import (
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// 用設定程式寫出的自訂習慣啟動 C 服務，避免只測到 Go 的風格檢查。
func TestPinyinCandidateSpaceInServer(t *testing.T) {
	for _, layout := range []string{settings.LayoutPinyin, settings.LayoutXiaohe} {
		for _, action := range []string{"page", "select"} {
			t.Run(layout+"/"+action, func(t *testing.T) {
				dir := t.TempDir()
				s := settings.Default()
				if err := s.ProfileAction("copy", "0c", "拼音"); err != nil {
					t.Fatal(err)
				}
				set := func(key, value string) {
					t.Helper()
					if err := s.Set(key, value); err != nil {
						t.Fatalf("%s=%s: %v", key, value, err)
					}
				}
				set("selection", "statistical")
				set("keyboard-layout", layout)
				set("toneless", "on")
				set("shift-symbol-halfwidth", "all")
				if action == "select" {
					set("style-candidate-space", action)
				}
				if err := settings.Save(filepath.Join(dir, settings.FileName), s); err != nil {
					t.Fatal(err)
				}
				sock := filepath.Join(dir, "p.sock")
				startServer(t, serverBinary(t), "-data", toyData, "-user", filepath.Join(dir, "user.json"), "-socket", sock, "-legacy-socket", "")
				waitDial(t, sock)
				c := dialClient(t, sock)
				if h := c.health(); h["toneless"] != "true" || h["all_symbols_halfwidth"] != "true" {
					t.Fatalf("health: %+v", h)
				}
				id := c.call(ipc.Envelope{Op: ipc.OpOpen, Version: proto.Version}).Session
				key := func(k string) *proto.Snapshot {
					t.Helper()
					r := c.call(ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &proto.Request{Type: proto.Key, Key: k}})
					if !r.OK || r.Snapshot == nil {
						t.Fatalf("%q: %+v", k, r)
					}
					return r.Snapshot
				}
				key("m")
				key("a")
				menu := key(proto.KeyDown).Candidates
				if menu == nil || len(menu.Items) < 2 {
					t.Fatalf("ma ↓: %+v", menu)
				}
				menu = key(proto.KeyDown).Candidates
				if menu == nil || len(menu.Items) < 2 || menu.Highlight != 1 {
					t.Fatalf("反白第二項: %+v", menu)
				}
				want := menu.Items[1].Text
				got := key(" ")
				if action == "page" {
					if got.Candidates == nil || got.Candidates.Highlight != 0 || got.Commit != "" {
						t.Fatalf("預設按空白應翻頁，僅一頁時回到第一項: %+v", got)
					}
				} else if got.Candidates != nil || got.Text() != want || got.Commit != "" {
					t.Fatalf("應選取 %q 並保留組字: %+v", want, got)
				}
			})
		}
	}
}
