package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func mixedLayoutSession(l layout.Layout) *Session {
	lex, sys, words := sessiontest.EnglishBoundary()
	s := New(personal.NewModel(lex, sys))
	s.MixedInput = true
	s.English = english.New(words)
	s.SetLayout(l)
	return s
}

// #158：中英混打的判斷以注音字符為準，不對應鍵位表，倚天 41 鍵也能用。
// 聲調在 1 2 3 4（輕聲、二、三、四聲），= 是 ㄦ、' 是 ㄘ、. , 是聲母 ㄔ ㄓ，5 6 不是注音鍵。
func TestETenMixedInput(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ne3hz3", "你好"}, // ㄋㄧˇ ㄏㄠˇ
		{"/4", "是"},      // ㄕˋ，不是 /4
		{"dr1", "的"},     // ㄉㄜ˙，輕聲在 1
		{"ma1", "嗎"},
		{"=4", "二"}, // ㄦˋ
		{"hello ", "hello "},
		{"hello world ", "hello world "},
		{"hellone3", "hello你"},
		{"hello/4", "hello是"},
		{"hello ne3hz3", "hello 你好"},
		{"testne3", "test你"},
		{"okne3", "ok你"},
		{"win10 ", "win10 "},
		{"mp3", "mp3"},
		{"ps4", "ps4"},
		{"2026 ", "2026 "},
		{"3.5 ", "3.5 "},
		{". ", ". "}, // . 是 ㄔ，單獨接空白照標點
		{", ", ", "},
		{"56 ", "56 "},
		{"hello. ", "hello. "},
		{"kevin87", "kevin87"},
	} {
		s := mixedLayoutSession(layout.ETen)
		for _, k := range tc.keys {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("倚天 %q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// 大千混打不回歸：聲調在 3 4 6 7，同一批判斷照舊。
func TestStandardMixedInputUnchanged(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"su3cl3", "你好"},
		{"g4", "是"},
		{"2k7", "的"},
		{"hello ", "hello "},
		{"hellosu3", "hello你"},
		{"win10 ", "win10 "},
		{"mp3", "mp3"},
		{"2026 ", "2026 "},
	} {
		s := mixedLayoutSession(layout.Standard)
		for _, k := range tc.keys {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("標準 %q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

func TestMixedDomainKeepsToneKeys(t *testing.T) {
	for _, tc := range []struct {
		layout     layout.Layout
		keys, want string
	}{
		{layout.Standard, "hello://m3.io", "hello://m3.io"},
		{layout.Standard, "hello@su3.com su3", "hello@su3.com 你"},
		{layout.Standard, "ji3@su3", "我@你"},
		{layout.ETen, "hello://ne3.io ne3", "hello://ne3.io 你"},
		{layout.ETen, "hello@ne3.com", "hello@ne3.com"},
	} {
		s := mixedLayoutSession(tc.layout)
		for _, k := range tc.keys {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 送出 %q，要 %q", tc.keys, got, tc.want)
		}
	}
}
