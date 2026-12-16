//go:build (nativecheck || nativegolden) && (linux || darwin)

package nativecheck

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/userlock"
)

func prepareHost(*exec.Cmd) {}

func ipcRoot(t *testing.T) string {
	root, err := os.MkdirTemp("/tmp", "zi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return root
}
func ipcName(root, name string) string            { return filepath.Join(root, name+".sock") }
func ipcListen(path string) (net.Listener, error) { return net.Listen("unix", path) }
func ipcDial(path string) (net.Conn, error)       { return net.DialTimeout("unix", path, 3*time.Second) }
func (p *ipcProbe) setupClock()                   {}
func (p *ipcProbe) tick() error                   { return p.cmd.Process.Signal(syscall.SIGUSR1) }
func (p *ipcProbe) endpoint(path string, active bool) {
	st, err := os.Stat(path)
	if active && (err != nil || st.Mode().Perm() != 0600) {
		p.Fatalf("端點 %v %v", st, err)
	}
	if !active && !os.IsNotExist(err) {
		p.Fatalf("殘留端點 %s", path)
	}
}

func TestIPCEndpointOwnership(t *testing.T) {
	data, _ := dataFixture(t)
	user := filepath.Join(t.TempDir(), "user.json")
	p := startUserIPC(t, data, 0, user)
	c := p.dial(p.current)
	if p.typeAt(c, p.call(c, "open").Session, "ji3\n").Commit != "我" {
		t.Fatal("提交失敗")
	}
	// 以 rename 直接替換，讓程序看不到刪除與建立之間的空檔。
	dataWrite(t, p.root, "new", []byte("replacement"))
	if err := os.Rename(filepath.Join(p.root, "new"), p.current); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := p.cmd.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 4 {
		t.Fatalf("端點遺失 %v", err)
	}
	if !ipcLearned(t, user) || userlock.Held(filepath.Dir(user)) {
		t.Fatal("端點遺失後未存檔或未放鎖")
	}
	if _, err := os.Stat(p.legacy); !os.IsNotExist(err) {
		t.Fatal("舊名稱未清理")
	}
	// 新程序先回收一個無服務的舊 socket，再遇到第二個名稱已有一般檔案。
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p.legacy, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := driver(t, "ipc", data, p.legacy, p.current, "0", user).CombinedOutput()
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("應拒絕占用其他檔案 %v %q", err, out)
	}
	if _, err := os.Stat(p.legacy); !os.IsNotExist(err) {
		t.Fatal("啟動失敗未清理第一個端點")
	}
	if string(dataRead(t, p.root, "0c.sock")) != "replacement" {
		t.Fatal("替換的檔案被改動")
	}
}
