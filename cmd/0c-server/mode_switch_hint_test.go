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

// #388：settings.json 的 mode_switch_hint（缺欄位時是開）由 health 與 open 的 info 交給 macOS 外殼，
// 外殼據此決定切換中英時要不要在游標旁畫「中」「英」；0c-update 拿 health 的值比較「已儲存，尚未套用」。
func TestModeSwitchHintInServerInfo(t *testing.T) {
	binary := buildServer(t)
	dir := t.TempDir()
	data, _ := filepath.Abs("../../testdata/toy")
	for _, tc := range []struct {
		file map[string]any
		want string
	}{{map[string]any{"selection": "statistical"}, "true"}, {map[string]any{"selection": "statistical", "mode_switch_hint": false}, "false"}} {
		b, _ := json.Marshal(tc.file)
		if err := os.WriteFile(filepath.Join(dir, settings.FileName), b, 0600); err != nil {
			t.Fatal(err)
		}
		sock := filepath.Join(dir, "mode.sock")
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
			if health := call(ipc.Envelope{Op: ipc.OpHealth}); health.Info["mode_switch_hint"] != tc.want {
				t.Fatalf("health：%+v", health.Info)
			}
			if open := call(ipc.Envelope{Op: ipc.OpOpen, Version: proto.Version}); open.Info["mode_switch_hint"] != tc.want {
				t.Fatalf("open：%+v", open.Info)
			}
		}()
	}
}
