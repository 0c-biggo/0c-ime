//go:build linux

package main

import (
	"net"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// kindServer 是只認得 open／close／handle 的假引擎：open 照 reply 回覆，按鍵一律組成「日」。
// 回傳收到的操作（open 帶種類）與停止函式（引擎重啟：關掉監聽與連線）。
func kindServer(t *testing.T, sock string, reply ipc.Reply) (ops func() []string, stop func()) {
	t.Helper()
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	done := make(chan struct{})
	conns := make(chan net.Conn, 1)
	go func() {
		defer close(done)
		conn, err := l.Accept()
		if err != nil {
			return
		}
		conns <- conn
		for {
			var env ipc.Envelope
			if ipc.ReadFrame(conn, &env) != nil {
				return
			}
			out := ipc.Reply{OK: true}
			switch env.Op {
			case ipc.OpOpen:
				got, out = append(got, "open "+env.Kind), reply
			case ipc.OpHandle:
				got = append(got, "key "+env.Req.Key)
				out.Snapshot = &proto.Snapshot{Handled: true, Preedit: []proto.Segment{{Text: "日"}}}
			default:
				got = append(got, env.Op)
			}
			if ipc.WriteFrame(conn, out) != nil {
				return
			}
		}
	}()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		l.Close()
		select {
		case conn := <-conns:
			conn.Close()
		default:
		}
		<-done
	}
	t.Cleanup(stop)
	return func() []string { stop(); return got }, stop
}
