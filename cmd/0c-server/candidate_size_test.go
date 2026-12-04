//go:build !windows

package main

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// #396：settings.json 的 candidate_size（缺欄位時是標準）由 health 與 open 的 info 交給 macOS、Windows 外殼：
// candidate_font_size 是候選字幾點，外殼照它放大候選窗；candidate_size 給 0c-update 比較「已儲存，尚未套用」。
func TestCandidateSizeInServerInfo(t *testing.T) {
	binary := buildServer(t)
	dir := t.TempDir()
	data, _ := filepath.Abs("../../testdata/toy")
	for _, tc := range []struct {
		file       map[string]any
		size, font string
	}{
		{map[string]any{"selection": "statistical"}, "standard", "18"},
		{map[string]any{"selection": "statistical", "candidate_size": "large"}, "large", "24"},
		{map[string]any{"selection": "statistical", "candidate_size": "extra-large"}, "extra-large", "32"},
		{map[string]any{"selection": "statistical", "candidate_size": "huge"}, "standard", "18"},
	} {
		b, _ := json.Marshal(tc.file)
		if err := os.WriteFile(filepath.Join(dir, settings.FileName), b, 0600); err != nil {
			t.Fatal(err)
		}
		sock := filepath.Join(dir, "size.sock")
		server := exec.Command(binary, "-data", data, "-user", filepath.Join(dir, "user.json"), "-socket", sock, "-legacy-socket", "")
		if err := server.Start(); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() { server.Process.Signal(os.Interrupt); server.Wait() }()
			waitDial(t, sock)
			conn, err := net.Dial("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			call := func(env ipc.Envelope) ipc.Reply {
				t.Helper()
				if err := ipc.WriteFrame(conn, env); err != nil {
					t.Fatal(err)
				}
				var r ipc.Reply
				if err := ipc.ReadFrame(conn, &r); err != nil {
					t.Fatal(err)
				}
				return r
			}
			for _, reply := range []ipc.Reply{call(ipc.Envelope{Op: ipc.OpHealth}), call(ipc.Envelope{Op: ipc.OpOpen, Version: proto.Version})} {
				if reply.Info["candidate_size"] != tc.size || reply.Info["candidate_font_size"] != tc.font {
					t.Fatalf("%v：%s %s", tc.file, reply.Info["candidate_size"], reply.Info["candidate_font_size"])
				}
			}
		}()
	}
}
