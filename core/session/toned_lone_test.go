package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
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

// #380：「加油」的詞頭領先單字「家」，但「家」連同「大家」的字頻明顯較高。
func tonedPrefixSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		word, reading string
		uni, bos      float64
	}{
		{"家", "ㄐㄧㄚ", 5e-4, 1e-4}, {"大家", "ㄉㄚˋ ㄐㄧㄚ", 2e-3, 2e-3},
		{"加", "ㄐㄧㄚ", 1e-4, 1e-4}, {"油", "ㄧㄡˊ", 1e-4, 1e-4},
		{"加油", "ㄐㄧㄚ ㄧㄡˊ", 9e-4, 9e-4},
		{"企", "ㄑㄧˋ", 1e-5, 1e-5}, {"氣", "ㄑㄧˋ", 3e-5, 2e-5},
		{"企業", "ㄑㄧˋ ㄧㄝˋ", 6e-4, 2e-4}, {"天氣", "ㄊㄧㄢ ㄑㄧˋ", 2e-3, 1e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
		sys.SetUni(e.word, e.uni)
		sys.SetBi(lm.BOS, e.word, e.bos)
	}
	return New(personal.NewModel(lex, sys))
}

func TestLoneTonedPrefix(t *testing.T) {
	s := tonedPrefixSession()
	if got := typeBare(s, "ㄐㄧㄚ ").Text(); got != "家" {
		t.Errorf("單打顯示 %q，應為家", got)
	}
	if got := typeBare(s, "ㄧㄡˊ").Text(); got != "加油" {
		t.Errorf("繼續打第二個音節得到 %q", got)
	}
	key(s, proto.KeyEnter)
	if got := typeBare(s, "ㄐㄧㄚ ").Text(); got != "加" {
		t.Errorf("學過加油後顯示 %q", got)
	}
	if got := typeBare(tonedPrefixSession(), "ㄑㄧˋ").Text(); got != "企" {
		t.Errorf("明顯領先的詞頭應保留，得到 %q", got)
	}
}

func TestLoneTonedPrefixPendingLatin(t *testing.T) {
	for _, suffix := range []string{"2", "chill"} {
		s := tonedPrefixSession()
		s.MixedInput = true
		if got := mixedType(s, "ru8 ").Text(); got != "家" {
			t.Errorf("單打顯示 %q，應為家", got)
		}
		if got := mixedType(s, suffix).Text(); got != "加"+suffix {
			t.Errorf("暫存英數時顯示 %q，應為 %q", got, "加"+suffix)
		}
		var snap proto.Snapshot
		for range suffix {
			snap = key(s, proto.KeyBackspace)
		}
		if got := snap.Text(); got != "家" {
			t.Errorf("刪除英數後顯示 %q，應為家", got)
		}
		mixedType(s, suffix)
		if got := key(s, proto.KeyEnter).Commit; got != "加"+suffix {
			t.Errorf("送出 %q，應為 %q", got, "加"+suffix)
		}
	}
}
