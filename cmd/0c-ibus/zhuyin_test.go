//go:build linux && !zigen

package main

import (
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
)

// 注音照舊不送種類，舊引擎沒有 input_kind 也能用。
func TestZhuyinSendsNoKind(t *testing.T) {
	e, _, sock := newTestEngine(t)
	ops, _ := kindServer(t, sock, ipc.Reply{OK: true, Session: 1, Info: map[string]string{}})
	if !e.processKey('a', 0, 0) {
		t.Fatal("注音應照常收字")
	}
	if got := ops(); !reflect.DeepEqual(got, []string{"open ", "key a"}) {
		t.Fatalf("引擎收到 %q", got)
	}
	if _, err := e.svc.createEngine("0c-cangjie"); err == nil {
		t.Fatal("靈犀注音不提供倉頡")
	}
}
