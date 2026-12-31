//go:build linux && !zigen

package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// #477：只模擬切換及 Caps 快照，保留真正的 IPC、IBus 按鍵與選單路徑。
type capsBackend struct {
	*replayEngine
	english, locked bool
}

func (b *capsBackend) Do(_ uint64, q proto.Request) (proto.Snapshot, error) {
	switch q.Type {
	case proto.Mode:
		b.english, b.locked = q.On, false
	case proto.Toggle:
		b.english = !b.english
	case proto.CapsLock:
		b.locked = q.On
		if q.On {
			b.english = true
		}
	}
	mode := proto.ModeZhuyin
	if b.english {
		mode = proto.ModeEnglish
	}
	return proto.Snapshot{Handled: true, Mode: mode, CapsLock: b.locked}, nil
}

func TestCapsOffOnZhuyin(t *testing.T) {
	for _, tc := range []struct {
		name, setting string
		want          bool
	}{
		{"cold", "true", true}, {"shift", "true", true}, {"menu", "true", true}, {"temporary", "true", true},
		{"old", "", false}, {"off", "false", false}, {"wayland", "true", false},
		{"xwayland", "true", false}, {"remote", "true", false}, {"unlocked", "true", false},
		{"focus", "true", false}, {"reconnect", "true", false}, {"shortcut", "true", false}, {"failure", "true", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, sock := newTestEngine(t)
			t.Setenv("XDG_SESSION_TYPE", "x11")
			t.Setenv("DISPLAY", ":99")
			t.Setenv("WAYLAND_DISPLAY", "")
			t.Setenv("WAYLAND_SOCKET", "")
			if tc.name == "wayland" {
				t.Setenv("XDG_SESSION_TYPE", "wayland")
			}
			if tc.name == "xwayland" {
				t.Setenv("WAYLAND_DISPLAY", "wayland-0")
			}
			if tc.name == "remote" {
				t.Setenv("DISPLAY", "localhost:10.0")
			}
			log := filepath.Join(t.TempDir(), "calls")
			t.Setenv("LOG", log)
			script := "#!/bin/sh\necho \"$@\" >> \"$LOG\"\n"
			if tc.name == "failure" {
				script += "exit 1\n"
			}
			if err := os.WriteFile(e.svc.client.server, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			l, err := net.Listen("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			defer e.svc.client.close()
			info := map[string]string{}
			if tc.setting != "" {
				info["caps_lock_off_on_zhuyin"] = tc.setting
			}
			if tc.name == "temporary" || tc.name == "failure" {
				info["caps_lock_english"] = "true"
			}
			eng := &capsBackend{replayEngine: &replayEngine{t: t, composing: make(map[uint64]bool)}}
			if tc.name == "cold" {
				eng.english = true
				info["start_mode"], info["caps_lock_english"] = "english", "true"
			}
			go (&ipc.Server{Engine: eng, Info: info}).Serve(l)
			focus(e, true)
			state := uint32(maskLock)
			if tc.name == "unlocked" {
				state = 0
			}
			tap := func() {
				if e.processKey(keyShiftR, 0, state) || e.processKey(keyShiftR, 0, state|maskShift|maskRelease) {
					t.Fatal("不能吞掉 Shift")
				}
			}
			switch {
			case tc.name == "cold":
				if e.session.english || e.svc.client.conn != nil {
					t.Fatal("第一鍵前尚未連線，外殼還不知道開始時是英文")
				}
			case info["caps_lock_english"] == "true":
				e.processKey('A', 0, state)
			default:
				tap()
			}
			if tc.name != "cold" && !e.english {
				t.Fatal("應先在英文模式")
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatal("切到英文不應關 Caps Lock")
			}
			switch tc.name {
			case "focus":
				focus(e, false)
				focus(e, true)
				e.enable()
			case "reconnect":
				e.svc.client.close()
				e.svc.engineMethod(e, "PropertyActivate", []interface{}{propInputMode})
			case "shortcut":
				e.processKey(keyShiftR, 0, state)
				e.processKey('a', 0, state|maskShift)
				e.processKey(keyShiftR, 0, state|maskShift|maskRelease)
			case "menu":
				e.svc.engineMethod(e, "PropertyActivate", []interface{}{propInputMode})
			default:
				tap()
			}
			got, _ := os.ReadFile(log)
			if tc.want && string(got) != "--x11-caps-off\n" || !tc.want && len(got) != 0 {
				t.Fatalf("解除呼叫 %q，應解除=%v", got, tc.want)
			}
			if e.session.capsLock != (tc.name == "failure") {
				t.Fatal("僅在系統確認解除後才同步引擎")
			}
			if tc.name == "temporary" || tc.name == "cold" {
				e.processKey('J', 0, maskLock) // 解除之前已排隊的按鍵
				if e.english {
					t.Fatal("不應因舊狀態又跳回英文")
				}
				e.processKey('i', 0, 0)
				pressCaps(e, false)
				if !e.english {
					t.Fatal("使用者下一次開大寫仍有效")
				}
			}
		})
	}
}
