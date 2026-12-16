//go:build nativecheck && (linux || darwin)

package nativecheck

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
)

// 用隔離的程式副本與 distribution.json 模擬系統套件。換檔一律 rename，
// 不改寫正在執行的檔案，也不接觸桌面使用的套件與家目錄。
func watchHost(t *testing.T, mode, layout string, extra ...string) *ipcHost {
	t.Helper()
	if os.Getenv("ZC_NATIVE_EXEC") != "" {
		t.Skip("由 OS 直接執行新版，限原生平台")
	}
	root := hostDir(t)
	data, _ := dataFixture(t)
	if layout != "dev" {
		dataWrite(t, filepath.Dir(data), "distribution.json", []byte("{}"))
	}
	bin := filepath.Join(root, "libexec", "0c")
	if layout == "personal" {
		bin = filepath.Join(apiDir(root), "versions", "v1")
	}
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(bin, "0c-server")
	raw, err := os.ReadFile(nativeHost(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"-install-watch=" + mode, "-install-watch-interval", "100ms", "-install-watch-idle", "250ms"}
	return runHost(t, path, root, data, append(args, extra...)...)
}

func watchReplace(h *ipcHost, probe string) {
	h.Helper()
	// 由新版記錄核對和正式啟動，兩者最後都執行真正的 C 服務。
	path := h.cmd.Path
	if err := os.Link(path, filepath.Join(h.root, "original")); err != nil {
		h.Fatal(err)
	}
	body := `#!/bin/sh
if [ "$1" = -check-data ]; then
    test "$ZC_ENGINE_REDIRECTED" = 1 || exit 1
    echo "$$" >>"$HOME/checks"
` + probe + `
else
    echo "$$" >>"$HOME/restarts"
fi
exec "$HOME/original" "$@"
`
	if err := os.WriteFile(path+".tmp", []byte(body), 0700); err != nil {
		h.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		h.Fatal(err)
	}
}

func watchChecks(h *ipcHost, count int) []string {
	h.Helper()
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(h.root, "checks"))
		if err == nil && len(strings.Fields(string(b))) >= count {
			return strings.Fields(string(b))
		}
	}
	h.Fatalf("未執行第 %d 次核對", count)
	return nil
}

func watchUnchanged(h *ipcHost, count int) {
	h.Helper()
	time.Sleep(750 * time.Millisecond)
	b, err := os.ReadFile(filepath.Join(h.root, "checks"))
	if err != nil && !os.IsNotExist(err) {
		h.Fatal(err)
	}
	if len(strings.Fields(string(b))) != count || h.op("health").Info["draining"] != "false" {
		h.Fatalf("不應交接或重複核對 %q", b)
	}
}

func watchReconnect(h *ipcHost) {
	h.Helper()
	h.c.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := h.c.Read(make([]byte, 1)); err != io.EOF {
		h.Fatalf("舊連線沒結束 %v", err)
	}
	h.c.Close()
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		if c, err := net.DialTimeout("unix", h.current, time.Second); err == nil {
			h.c = c
			if pid := h.op("health").Info["pid"]; pid != fmt.Sprint(h.cmd.Process.Pid) {
				h.Fatalf("交接後 PID %s", pid)
			}
			if h.keys(h.op("open").Session, "j", "i", "3", "Enter").Commit != "我" {
				h.Fatal("交接後無法輸入")
			}
			return
		}
	}
	h.Fatal("交接後無法重連")
}

func TestIPCInstallModes(t *testing.T) {
	for _, tc := range []struct {
		mode, layout string
		active       bool
	}{
		{"auto", "system", runtime.GOOS == "linux"}, {"auto", "dev", false}, {"auto", "personal", false}, {"off", "system", false},
	} {
		t.Run(tc.mode+"-"+tc.layout, func(t *testing.T) {
			h := watchHost(t, tc.mode, tc.layout)
			watchReplace(h, "")
			if tc.active {
				watchReconnect(h)
				if string(dataRead(t, h.root, "restarts")) != fmt.Sprintln(h.cmd.Process.Pid) {
					t.Fatal("新版沒有接手")
				}
			} else {
				watchUnchanged(h, 0)
			}
			h.op("drain")
			h.wait()
		})
	}
}

func TestIPCInstallTyping(t *testing.T) {
	h := watchHost(t, "on", "dev")
	id := h.op("open").Session
	h.keys(id, "j")
	watchReplace(h, `while [ ! -e "$HOME/continue" ]; do sleep 0.02; done`)
	watchUnchanged(h, 0)
	if h.keys(id, "i", "3", "Enter").Commit != "我" {
		t.Fatal("換檔中斷組字")
	}
	start := time.Now()
	watchChecks(h, 1)
	if time.Since(start) < 200*time.Millisecond {
		t.Fatal("最後一鍵後立即交接")
	}
	h.keys(id, "j") // 核對正在等候，不可阻塞事件迴圈
	dataWrite(t, h.root, "continue", nil)
	watchUnchanged(h, 1)
	if h.keys(id, "i", "3", "Enter").Commit != "我" {
		t.Fatal("核對期間中斷組字")
	}
	watchReconnect(h)
	if b := dataRead(t, h.root, "checks"); bytes.Count(b, []byte("\n")) != 1 {
		t.Fatal("重複核對")
	}
	h.op("drain")
	h.wait()
}

func TestIPCInstallRejected(t *testing.T) {
	h := watchHost(t, "on", "dev")
	manifest := dataRead(t, h.data, "manifest.json")
	dataWrite(t, h.data, "manifest.json", []byte("{"))
	watchReplace(h, "")
	watchChecks(h, 1)
	watchUnchanged(h, 1)
	if h.keys(h.op("open").Session, "j", "i", "3", "Enter").Commit != "我" {
		t.Fatal("新版字典錯誤影響舊引擎")
	}
	dataWrite(t, h.data, "manifest.json", manifest)
	watchReconnect(h)
	if len(watchChecks(h, 2)) != 2 {
		t.Fatal("修復後核對次數不符")
	}
	h.op("drain")
	h.wait()
}

func TestIPCInstallChangedDuringCheck(t *testing.T) {
	h := watchHost(t, "on", "dev")
	watchReplace(h, `while [ ! -e "$HOME/continue" ]; do sleep 0.02; done`)
	watchChecks(h, 1)
	dataWrite(t, filepath.Dir(h.cmd.Path), "0c-neural", nil)
	dataWrite(t, h.root, "continue", nil)
	watchReconnect(h)
	if len(watchChecks(h, 2)) != 2 {
		t.Fatal("未核對變動的推論程式")
	}
	h.op("drain")
	h.wait()
}

func TestIPCInstallRetries(t *testing.T) {
	h := watchHost(t, "on", "dev")
	watchReplace(h, `if [ ! -e "$HOME/continue" ]; then kill -TERM $$; fi`)
	watchChecks(h, 3)
	watchUnchanged(h, 3)
	dataWrite(t, h.root, "continue", nil)
	// 新 inode 即使內容相同，仍要重新核對。
	dataWrite(t, h.data, "next", dataRead(t, h.data, "manifest.json"))
	if err := os.Rename(filepath.Join(h.data, "next"), filepath.Join(h.data, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	watchReconnect(h)
	if len(watchChecks(h, 4)) != 4 {
		t.Fatal("新版本未重新核對")
	}
	h.op("drain")
	h.wait()
}

// 核對程序卡住時，閒置結束與登出訊號都要能停止交接並回收核對程序。
func TestIPCInstallStop(t *testing.T) {
	for _, mode := range []string{"idle", "SIGHUP", "SIGTERM"} {
		t.Run(mode, func(t *testing.T) {
			h := watchHost(t, "on", "dev", "-idle-exit", "1500ms")
			watchReplace(h, "exec sleep 30")
			pid, err := strconv.Atoi(watchChecks(h, 1)[0])
			if err != nil {
				t.Fatal(err)
			}
			if mode == "idle" {
				h.c.Close()
			} else {
				sig := syscall.SIGHUP
				if mode == "SIGTERM" {
					sig = syscall.SIGTERM
				}
				if err := h.cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
			}
			h.wait()
			if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
				t.Fatalf("仍有核對程序 %d %v", pid, err)
			}
		})
	}
}

func TestIPCInstallCancel(t *testing.T) {
	h := watchHost(t, "on", "dev")
	watchReplace(h, "exec sleep 30")
	pid, err := strconv.Atoi(watchChecks(h, 1)[0])
	if err != nil {
		t.Fatal(err)
	}
	h.op("apply_settings")
	h.wait()
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Fatalf("仍有核對程序 %d %v", pid, err)
	}
}

func TestIPCInstallSaveRetry(t *testing.T) {
	h := watchHost(t, "on", "dev")
	root := filepath.Dir(h.user)
	dataWrite(t, root, "vocab.json", []byte("external"))
	q := proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "PC"}}}
	if r := exchange(t, h.c, ipc.Envelope{Op: "vocab", Vocab: &q}).Vocab; r == nil || !r.Changed {
		t.Fatal(r)
	}
	id := h.op("open").Session
	watchReplace(h, "")
	watchChecks(h, 1)
	watchUnchanged(h, 1)
	if string(dataRead(t, root, "vocab.json")) != "external" {
		t.Fatal("覆寫外部檔案")
	}
	if h.keys(id, "j", "i", "3", "Enter").Commit != "我" {
		t.Fatal("存檔失敗後原欄位無法續打")
	}
	if err := os.Remove(filepath.Join(root, "vocab.json")); err != nil {
		t.Fatal(err)
	}
	watchReconnect(h)
	if r := exchange(t, h.c, ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: "list"}}).Vocab; r == nil || len(r.Words) != 1 || r.Words[0].Text != "PC" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
}
