//go:build linux && zigen

package main

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/godbus/dbus/v5"
)

// 引擎開不了倉頡（舊引擎忽略 kind、開成注音；或資料包沒有詞庫、open 失敗）時按鍵一律放行、頂列寫「無法使用」，
// 不會用注音代打，也不必每個按鍵都再問；引擎換成支援的之後自己恢復。
func TestZigenKindUnavailable(t *testing.T) {
	for name, refuse := range map[string]struct {
		reply ipc.Reply
		want  []string
	}{
		"舊引擎":  {ipc.Reply{OK: true, Session: 7, Info: map[string]string{}}, []string{"open cangjie", "close"}},
		"缺少詞庫": {ipc.Reply{Error: "缺少倉頡詞庫"}, []string{"open cangjie"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, rec, sock := newTestEngine(t)
			svc := &service{signal: rec.emit, client: &client{socket: sock, server: "/bin/false"}, engines: map[dbus.ObjectPath]*engine{}}
			path, err := svc.createEngine("0c-cangjie")
			if err != nil {
				t.Fatal(err)
			}
			e := svc.engines[path]
			svc.focused = e
			ops, _ := kindServer(t, sock, refuse.reply)
			if e.processKey('a', 0, 0) || e.processKey('b', 0, 0) || e.processKey(keySpace, 0, maskShift) {
				t.Fatal("引擎開不了倉頡時按鍵應交還應用程式")
			}
			sig := rec.take()
			if p, ok := propertyUpdate(sig, propInputMode); !ok || variantText(t, p.Label) != "倉頡無法使用" || len(sig) != 1 {
				t.Fatalf("應該只更新一次頂列為「無法使用」：%+v", sig)
			}
			if got := ops(); !reflect.DeepEqual(got, refuse.want) {
				t.Fatalf("引擎收到 %q，應為 %q", got, refuse.want)
			}
			ops, _ = kindServer(t, sock, ipc.Reply{OK: true, Session: 8, Info: map[string]string{"input_kind": "cangjie"}})
			if !e.processKey('a', 0, 0) || e.preedit != "日" {
				t.Fatalf("引擎換成支援倉頡的之後應恢復：組字 %q", e.preedit)
			}
			if p, ok := propertyUpdate(rec.take(), propInputMode); !ok || variantText(t, p.Label) != "倉頡（右 Shift 切換英文）" {
				t.Fatalf("頂列應恢復：%+v %v", p, ok)
			}
			if got := ops(); !reflect.DeepEqual(got, []string{"open cangjie", "key a"}) {
				t.Fatalf("新引擎收到 %q", got)
			}
		})
	}
}

// 0c-update input-methods 的查詢與加入：只加指定的 engine，已有就不動；沒有桌面清單時看 IBus 自己的清單並印出說明。
func TestZigenSourceCommand(t *testing.T) {
	_, log := x11Desktop(t, "ubuntu:GNOME")
	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		if err := sourceCommand(args, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := run("sources"); got != "" {
		t.Errorf("還沒加入：%q", got)
	}
	for range 2 {
		if got := run("add-source", "0c-cangjie"); got != "" {
			t.Errorf("GNOME 不需要另外說明：%q", got)
		}
	}
	if got := sources(t, log, gnomeSources); got != "[('xkb', 'us'), ('ibus', '0c-cangjie')]" {
		t.Errorf("輸入來源 = %s", got)
	}
	if got := run("sources"); got != "0c-cangjie\n" {
		t.Errorf("sources = %q", got)
	}
	if err := sourceCommand([]string{"add-source", "chewing"}, os.Stdout); err == nil {
		t.Error("只加靈犀的 engine")
	}

	t.Setenv("XDG_CURRENT_DESKTOP", "MATE")
	os.WriteFile(log+"."+preloadSchema, []byte("['xkb:us::eng', '0c-quick']\n"), 0o644)
	if got := run("sources"); got != "0c-quick\n" {
		t.Errorf("IBus 偏好設定的清單 = %q", got)
	}
	if got := run("add-source", "0c-quick"); got != "" {
		t.Errorf("已在清單：%q", got)
	}
	if got := run("add-source", "0c-cangjie"); !strings.Contains(got, "靈犀倉頡") {
		t.Errorf("說明 = %q", got)
	}
}

// 靈犀注音的引擎也在早期版本的位置聽；接過去的話，倉頡、速成會顯示「無法使用」。
func TestZigenConnectsOnlyToItsEngine(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if c := newClient(); c.legacy != "" || !strings.HasSuffix(c.socket, "/0c-zigen/0c-zigen.sock") {
		t.Errorf("引擎連線是 %q、%q", c.socket, c.legacy)
	}
}
