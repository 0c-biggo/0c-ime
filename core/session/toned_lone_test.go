package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 人工傳入不含組字條首選的清單，直接驗證 Go shownFirst 不修改它。
func TestShownFirstLeavesMissingCharactersAlone(t *testing.T) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	lex.Add(lexicon.Entry{Surface: "一", Reading: zhuyin.ParseReading("ㄧˋ"), PRW: 1})
	sys.SetUni("一", 2e-4)
	s := New(personal.NewModel(lex, sys))
	if got := typeBare(s, "ㄧˋ").Text(); got != "一" {
		t.Fatalf("組字條 %q，應為一", got)
	}
	items := []decode.Candidate{{Entry: lexicon.Entry{Surface: "億"}}, {Entry: lexicon.Entry{Surface: "易"}}}
	s.shownFirst(items, 0)
	if items[0].Entry.Surface != "億" || items[1].Entry.Surface != "易" {
		t.Errorf("組字條的字不在清單時不該改順序：%v", items)
	}
}
