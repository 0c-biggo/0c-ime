package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func pinyinSession(t *testing.T) *Session {
	t.Helper()
	lex, sys := sessiontest.Pinyin()
	s := New(personal.NewModel(lex, sys))
	s.SetLayout(layout.Pinyin)
	return s
}

func TestPinyinReadingDisplay(t *testing.T) {
	s := pinyinSession(t)
	if got := s.readingDisplay("ㄙˋ ㄏㄨㄟˋ"); got != "si4 hui4" {
		t.Errorf("近音讀音：%q", got)
	}
	if got := s.syllableDisplay(zhuyin.Untone("ㄕ")); got != "shi" {
		t.Errorf("沒打聲調：%q", got)
	}
	z := pinyinSession(t)
	z.SetLayout(layout.Standard)
	if got := z.readingDisplay("ㄙˋ"); got != "ㄙˋ" {
		t.Errorf("注音排列照舊：%q", got)
	}
}
