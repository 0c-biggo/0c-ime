//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 每個案例透過同一條連線操作一個輸入框。last 保留外殼實際看到的最後一次回覆，
// 讀取畫面不另外發送按鍵，以免改變 Shift 還原和候選狀態。
type sessionBox struct {
	engine *engineIPC
	id     uint64
	last   proto.Snapshot
}

type sessionWords func() (*lexicon.Mem, *lm.Mem)

func basicStyle() inputstyle.Preset {
	p, _ := inputstyle.Get("0c")
	p.Behavior.CtrlPunctuation = false
	return p
}

func openBox(t *testing.T, words sessionWords, flags int) *sessionBox {
	t.Helper()
	return openStyledBox(t, words, flags, basicStyle())
}

func openStyledBox(t *testing.T, words sessionWords, flags int, p inputstyle.Preset) *sessionBox {
	t.Helper()
	// 原本的 Go 單元測試以零值關閉注音錯誤提示。
	return startBox(t, words, flags|ipcNoErrorHint, p)
}

func openHintBox(t *testing.T, words sessionWords) *sessionBox {
	t.Helper()
	return startBox(t, words, 0, basicStyle())
}

func startBox(t *testing.T, words sessionWords, flags int, p inputstyle.Preset) *sessionBox {
	t.Helper()
	data := sessionData(t, words)
	user := filepath.Join(t.TempDir(), "user.json")
	e := connectEngine(t, startStyledIPC(t, data, flags, user, p, styleBits(p.Behavior, flags)))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

func sessionData(t *testing.T, words sessionWords) string {
	t.Helper()
	lex, sys := words()
	var entries []lexicon.Entry
	lex.All(func(x lexicon.Entry) { entries = append(entries, x) })
	data, _ := engineTestPack(t, entries, sys)
	return data
}

func openUserBox(t *testing.T, data, user string) *sessionBox {
	t.Helper()
	p := basicStyle()
	e := connectEngine(t, startStyledIPC(t, data, ipcNoErrorHint, user, p, styleBits(p.Behavior, ipcNoErrorHint)))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

func newSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.Basic, 0)
}

func mixedSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.Basic, ipcMixedInput)
}

func (s *sessionBox) send(r proto.Request) proto.Snapshot {
	s.engine.Helper()
	s.last = *s.engine.do(s.id, r)
	return s.last
}

func (s *sessionBox) key(k string) proto.Snapshot {
	s.engine.Helper()
	return s.send(proto.Request{Type: proto.Key, Key: k})
}

func (s *sessionBox) typeKeys(keys string) proto.Snapshot {
	s.engine.Helper()
	for _, k := range keys {
		s.key(string(k))
	}
	return s.last
}

func (s *sessionBox) reading(r string) proto.Snapshot {
	s.engine.Helper()
	return s.typeKeys(standardKeys(r)[1:])
}

func (s *sessionBox) composing() bool {
	s.engine.Helper()
	switch n := s.engine.info()["composing"]; n {
	case "0":
		return false
	case "1":
		return true
	default:
		s.engine.Fatalf("組字中的輸入框數量異常 %q", n)
		return false
	}
}

func (s *sessionBox) learning() learningFile {
	e := s.engine
	e.Helper()
	e.advance(e.conn)
	return e.savedLearning()
}

func unfinished(snap proto.Snapshot) string {
	_, part := unfinishedFree(snap)
	return part
}

func (s *sessionBox) press(keys ...string) proto.Snapshot {
	s.engine.Helper()
	for _, k := range keys {
		s.key(k)
	}
	return s.last
}
