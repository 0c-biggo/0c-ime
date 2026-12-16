//go:build (nativecheck || nativegolden) && windows

package nativecheck

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
)

func ipcRoot(t *testing.T) string { return t.TempDir() }
func ipcName(root, name string) string {
	return "\\\\.\\pipe\\" + name + "-test-" + filepath.Base(filepath.Dir(root)) + "-" + filepath.Base(root)
}
func ipcListen(path string) (net.Listener, error) { return winio.ListenPipe(path, nil) }
func ipcDial(path string) (net.Conn, error) {
	timeout := 3 * time.Second
	return winio.DialPipe(path, &timeout)
}
func (p *ipcProbe) setupClock() {
	var err error
	p.clock, err = p.cmd.StdinPipe()
	if err != nil {
		p.Fatal(err)
	}
	p.Cleanup(func() { p.clock.Close() })
}
func (p *ipcProbe) tick() error { _, err := p.clock.Write([]byte{1}); return err }
func (p *ipcProbe) endpoint(path string, active bool) {
	// 驗證兩個名稱均由第一個實例獨佔。服務結束後應可再次建立第一個實例。
	ln, err := ipcListen(path)
	if err == nil {
		ln.Close()
	}
	if (err != nil) != active {
		p.Fatalf("管道 %s 預期已占用 %t，建立結果 %v", path, active, err)
	}
}
