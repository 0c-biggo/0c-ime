package session

import "github.com/0c-biggo/0c-ime/core/proto"

func typeSymbols(s *Session, keys string) {
	for _, k := range keys {
		s.Handle(proto.Request{Type: proto.Symbol, Symbol: string(k)})
	}
}
