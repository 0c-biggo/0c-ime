package session

import (
	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func autocompleteSession() *Session {
	s := newSession()
	s.EnglishAutocomplete = true
	s.English = english.New([]english.Word{{Text: "hello", Weight: 100}, {Text: "help", Weight: 50}, {Text: "world", Weight: 10}})
	s.Handle(proto.Request{Type: proto.Mode, On: true})
	return s
}
