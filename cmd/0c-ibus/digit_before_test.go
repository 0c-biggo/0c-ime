//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// 外殼宣告前文確認（同出貨的預設）。TestIPCIBus 另驗證 C 引擎傳給評分器的 DigitBefore。
func digitEngine(t *testing.T) *engine {
	t.Helper()
	dir, err := os.MkdirTemp("", "0c-ibus-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	c := &client{socket: sock, server: filepath.Join(dir, "missing-server"), startWait: 100 * time.Millisecond}
	svc := &service{signal: (&recorder{}).emit, client: c, engines: map[dbus.ObjectPath]*engine{}, documentContext: true}
	e := &engine{svc: svc, path: enginePrefix + "1", session: newSession(c, true, "")}
	svc.focused = e
	eng := toyEngine(t)
	t.Cleanup(startServer(t, sock, eng))
	return e
}

// 英數模式打 3（交還應用程式）、切回注音打「豆腐」：選字模型收到旗標。中間有快捷鍵或失焦（點到別處的重設）時，
// 游標不一定還在 3 後面，外殼讓核心清掉。
func TestDigitBeforeSurvivesToggleButNotShortcutsOrFocus(t *testing.T) {
	for _, c := range []struct {
		name    string
		between func(*engine)
		want    bool
	}{
		{"切回注音直接打", nil, true},
		{"Ctrl+V", func(e *engine) { e.processKey('v', 0, maskControl) }, false},
		{"失焦", func(e *engine) { e.finish("focus_out") }, false},
		{"點到別處的重設", func(e *engine) { e.finish("reset") }, false},
		{"刪掉數字", func(e *engine) { e.processKey(keyBackSpace, 0, 0) }, false},
	} {
		e := digitEngine(t)
		e.toggleMode()
		if e.processKey('3', 0, 0) {
			t.Fatal("英數模式的 3 應交還應用程式")
		}
		if !e.session.digitPassed {
			t.Fatal("外殼應記得上一個交還的是數字")
		}
		if c.between != nil {
			c.between(e)
		}
		e.toggleMode()
		if e.session.digitPassed != c.want {
			t.Fatalf("%s：外殼數字前文 %v", c.name, e.session.digitPassed)
		}
		typeKeys(e, "2.4zj3") // ㄉㄡˋ ㄈㄨˇ
		if e.preedit != "豆腐" {
			t.Fatalf("%s：組字 %q", c.name, e.preedit)
		}
	}
}

// 沒有交還過數字時，失焦不為此送請求、也不啟動引擎。
func TestForgetDigitOnlyAfterADigit(t *testing.T) {
	e, _, _ := newTestEngine(t)
	e.finish("focus_out")
	if e.session.client.conn != nil {
		t.Fatal("失焦不該為此連線")
	}
	e.session.digitPassed = true
	e.finish("focus_out")
	if e.session.digitPassed || e.session.client.conn != nil {
		t.Fatal("沒有 session 時只清掉外殼的記號，不連線")
	}
}
