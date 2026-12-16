package session

import (
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// newTonelessSession 是聲調選填（#150）的測試詞庫：同音不同調（會議／回憶、你／泥／逆）、
// 切分歧義（先／西安）與只有一個聲調有字的音節。toneless 決定是否開啟。
func newTonelessSession(toneless bool) *Session {
	lex, sys := sessiontest.Toneless()
	s := New(personal.NewModel(lex, sys))
	s.Toneless = toneless
	return s
}

// typeBare 逐鍵打注音符號（標準排列），不補聲調：「ㄋㄧㄏㄠ」是 s u c l 四個鍵。
// 聲調符號（ˊˇˋ˙）照打；空白打 " "。
func typeBare(s *Session, zhuyinText string) proto.Snapshot {
	var snap proto.Snapshot
	for _, r := range zhuyinText {
		k := " "
		if r != ' ' {
			k = string([]rune(layout.Standard.Keys(zhuyin.Syllable(string(r))))[0])
		}
		snap = s.Handle(proto.Request{Type: proto.Key, Key: k})
	}
	return snap
}
