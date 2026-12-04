//go:build darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/autoupdate"
)

// #393：卡住的輸入法程式留在真的引擎裡的組字。結束那個輸入法程式（這裡關掉它的連線）之後，引擎收掉組字，
// 安裝前的檢查照常通過；沒有結束（輸入法程式有回應、無法判斷）時照舊擋下，組字不動。
func TestMacInstallGuardProceedsOnceStuckShellIsGone(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "zc393")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	exe, sock := filepath.Join(dir, "0c-server"), filepath.Join(dir, "e.sock")
	if out, err := exec.Command("go", "build", "-o", exe, "../0c-server").CombinedOutput(); err != nil {
		t.Fatalf("build engine: %v %s", err, out)
	}
	process := exec.Command(exe, "-data", "../../testdata/toy", "-user", filepath.Join(dir, "user.json"), "-socket", sock, "-idle-exit", "0")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- process.Wait() }()
	t.Cleanup(func() { process.Process.Kill(); <-done })
	dial := func(timeout time.Duration) (net.Conn, error) { return net.DialTimeout("unix", sock, timeout) }
	var shell net.Conn
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && shell == nil; time.Sleep(20 * time.Millisecond) {
		shell, _ = dial(time.Second)
	}
	if shell == nil {
		t.Fatal("engine did not start")
	}
	call := func(request ipc.Envelope) ipc.Reply {
		t.Helper()
		shell.SetDeadline(time.Now().Add(5 * time.Second))
		if err := ipc.WriteFrame(shell, request); err != nil {
			t.Fatal(err)
		}
		var reply ipc.Reply
		if err := ipc.ReadFrame(shell, &reply); err != nil || !reply.OK {
			t.Fatalf("reply: %+v %v", reply, err)
		}
		return reply
	}
	opened := call(ipc.Envelope{Op: ipc.OpOpen, Version: proto.Version})
	for _, k := range "a86qi6" {
		call(ipc.Envelope{Op: ipc.OpHandle, Session: opened.Session, Req: &proto.Request{Type: proto.Key, Key: string(k)}})
	}

	asked := 0
	if err := prepareMacInstall(context.Background(), []autoupdate.Dialer{dial}, func(autoupdate.Dialer) bool { asked++; return false }); !errors.Is(err, autoupdate.ErrShellBusy) || asked != 1 {
		t.Fatalf("a shell that was not retired keeps its composition: err=%v asked=%d", err, asked)
	}
	if e, _, err := macEngineStatus(dial); err != nil || e.Composing != 1 {
		t.Fatalf("composition must be untouched: %+v %v", e, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = prepareMacInstall(ctx, []autoupdate.Dialer{dial}, func(autoupdate.Dialer) bool {
		shell.Close() // 輸入法程式被結束：它和引擎的連線斷開
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if e, _, err := macEngineStatus(dial); err == nil && e.Composing == 0 {
				return true
			}
		}
		return false
	})
	if err != nil {
		t.Fatalf("after the stuck shell is gone the install proceeds: %v", err)
	}
}

// 只有引擎有組字、而且很久沒收到按鍵時才去問輸入法程式；結束它之後要等引擎真的收掉組字才算數。
func TestReleaseStrandedCompositionOnlyAfterKeysStop(t *testing.T) {
	saved := retireStrandedShell
	t.Cleanup(func() { retireStrandedShell = saved })
	var composing atomic.Int32
	engine := func(idle string) autoupdate.Dialer {
		return func(time.Duration) (net.Conn, error) {
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				var request ipc.Envelope
				if ipc.ReadFrame(server, &request) == nil {
					ipc.WriteFrame(server, ipc.Reply{OK: true, Info: map[string]string{"composing": string(rune('0' + composing.Load())), "idle_seconds": idle, "pid": "123"}})
				}
			}()
			return client, nil
		}
	}
	for _, tc := range []struct {
		name      string
		idle      string
		composing int32
		retired   bool
		clears    bool
		asked     bool
		want      bool
	}{
		{"typing just now", "2", 1, true, true, false, false},
		{"old engine without idle", "", 1, true, true, false, false},
		{"no composition", "600", 0, true, true, false, false},
		{"shell answered", "600", 1, false, true, true, false},
		{"retired and engine cleared", "600", 1, true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			composing.Store(tc.composing)
			asked := false
			retireStrandedShell = func(app string) bool {
				asked = true
				if app != "/bundle/0c.app" {
					t.Fatalf("probe must use the bundle being installed: %s", app)
				}
				if tc.retired && tc.clears {
					composing.Store(0)
				}
				return tc.retired
			}
			got := releaseStrandedComposition("/bundle/0c.app")(engine(tc.idle))
			if got != tc.want || asked != tc.asked {
				t.Fatalf("got=%v asked=%v", got, asked)
			}
		})
	}
}

// 背景項目服務卡住時（#393）：第一次排程查詢逾時後，同一次執行裡的查詢不再等，搬移後的重試也不再一輪輪等，
// 而且逾時的 0c 不留在背景。
func TestAgentStateStopsWaitingOnceServiceHangs(t *testing.T) {
	app := filepath.Join(t.TempDir(), "0c.app")
	bin := filepath.Join(app, "Contents/MacOS")
	if err := os.MkdirAll(filepath.Join(app, "Contents/Library/LaunchAgents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appAgent(app), []byte("plist"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(t.TempDir(), "calls")
	pids := filepath.Join(t.TempDir(), "pids")
	script := "#!/bin/sh\necho $$ >> " + pids + "\necho \"$*\" >> " + calls + "\nexec /bin/sleep 30\n"
	if err := os.WriteFile(filepath.Join(bin, "0c"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	savedTimeout := agentTimeout
	agentTimeout = 2 * time.Second // 夠讓假的 0c 先寫下呼叫紀錄（建置機忙時也一樣）
	t.Cleanup(func() { agentTimeout = savedTimeout; agentServiceStuck.Store(false) })

	started := time.Now()
	if _, err := agentState(app, "unregister"); !errors.Is(err, errAgentService) {
		t.Fatalf("timeout must be reported as the service hanging: %v", err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("query must stop at the timeout, took %v", took)
	}
	started = time.Now()
	if err := unregisterMovedAgent(app); !errors.Is(err, errAgentService) {
		t.Fatalf("moved-app retries must stop: %v", err)
	}
	if took := time.Since(started); took > time.Second {
		t.Fatalf("no more waiting after the first timeout, took %v", took)
	}
	data, _ := os.ReadFile(calls)
	if n := strings.Count(string(data), "--update-agent"); n != 1 {
		t.Fatalf("only the first query runs the helper, got %d: %s", n, data)
	}
	pid, _ := os.ReadFile(pids)
	var n int
	if _, err := fmt.Sscan(string(pid), &n); err != nil || n <= 0 {
		t.Fatalf("helper pid: %q", pid)
	}
	if err := syscall.Kill(n, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("timed-out helper %d left running: %v", n, err)
	}
	// 解除安裝之後（App 已移走）的排程移除不能再說「已移除」。
	t.Setenv("HOME", t.TempDir())
	if out, _ := captureStdout(t, removeSchedule); strings.Contains(out, "已移除自動更新排程") {
		t.Fatalf("must not claim the schedule was removed: %q", out)
	}
	if !strings.Contains(agentLeftNotice, "0c-update uninstall") {
		t.Fatal("notice tells how to finish the cleanup")
	}
}
