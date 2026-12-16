package session

import (
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 三星式注音九宮格的分組（1–10 號鍵）。
var nineGroups = map[int]string{
	1: "ㄅㄉㄚ", 2: "ㄍㄐㄞㄧ", 3: "ㄓㄗㄢㄦ", 4: "ㄆㄊㄛ", 5: "ㄎㄑㄟㄨ",
	6: "ㄔㄘㄣ", 7: "ㄇㄋㄜㄝ", 8: "ㄏㄒㄠㄩ", 9: "ㄕㄙㄤㄥ", 10: "ㄈㄌㄡㄖ",
}

const nineTone = "ˊˇˋ˙"

func nineSession() *Session {
	lex, sys := sessiontest.Nine()
	return New(personal.NewModel(lex, sys))
}

// press 按九宮格的鍵；0 是聲調鍵（聲調未指定）。
func press(s *Session, keys ...int) proto.Snapshot {
	var snap proto.Snapshot
	for _, k := range keys {
		g := nineTone
		if k > 0 {
			g = nineGroups[k]
		}
		snap = s.Handle(proto.Request{Type: proto.Symbol, Group: g})
	}
	return snap
}
