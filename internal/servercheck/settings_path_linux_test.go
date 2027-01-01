//go:build nativecheck && linux

package servercheck

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/internal/product"
)

// 真引擎先載入舊設定，再經真更新器修改；重啟後必須載入新路徑。
// 兩次都使用舊目錄的個人詞庫，驗證設定路徑可獨立遷移。
func TestLinuxSettingsPathMigrationAcrossEngineRestart(t *testing.T) {
	binary := serverBinary(t)
	home := t.TempDir()
	updater := filepath.Join(filepath.Dir(binary), product.ID+"-update")
	base := filepath.Join(home, product.LinuxData)
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(base, "settings.json")
	body := `{"schema":1,"selection":"statistical","document_context":false,"punctuation":true}`
	if err := os.WriteFile(old, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	data := toyData
	for _, migrated := range []bool{false, true} {
		if migrated {
			cmd := exec.Command(updater, "set", "document-context", "on", "-json")
			cmd.Env = append(os.Environ(), "HOME="+home)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("save settings: %v\n%s", err, out)
			}
		}
		func() {
			sock := filepath.Join(home, "s.sock")
			server := serverCommand(binary, "-data", data, "-user", filepath.Join(base, "user.json"), "-socket", sock)
			if err := server.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { server.Process.Signal(os.Interrupt); server.Wait() }()
			waitDial(t, sock)
			conn, err := net.Dial("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := ipc.WriteFrame(conn, ipc.Envelope{Op: ipc.OpHealth}); err != nil {
				t.Fatal(err)
			}
			var r ipc.Reply
			if err := ipc.ReadFrame(conn, &r); err != nil || !r.OK {
				t.Fatalf("health: %+v %v", r, err)
			}
			want := "false"
			if migrated {
				want = "true"
			}
			if r.Info["document_context"] != want || r.Info["selection_setting"] != "statistical" {
				t.Fatalf("migrated=%v: runtime settings %+v", migrated, r.Info)
			}
		}()
		// 靈犀字根的設定一直和個人詞庫同目錄，更新器直接改同一個檔案，不另建目錄。
		if product.Zigen {
			if b, err := os.ReadFile(old); err != nil || (string(b) != body) != migrated {
				t.Fatalf("migrated=%v: %s %v", migrated, b, err)
			}
			for _, name := range []string{"0c", "zuin"} {
				if _, err := os.Stat(filepath.Join(home, ".local", "share", name)); !os.IsNotExist(err) {
					t.Fatalf("must not touch %s: %v", name, err)
				}
			}
			continue
		}
		if b, err := os.ReadFile(old); err != nil || string(b) != body {
			t.Fatalf("old settings changed: %s %v", b, err)
		}
		path := filepath.Join(home, ".local", "share", "0c", "settings.json")
		if _, err := os.Stat(path); migrated && err != nil || !migrated && !os.IsNotExist(err) {
			t.Fatalf("new settings must appear only after edit, migrated=%v: %v", migrated, err)
		}
	}
}
