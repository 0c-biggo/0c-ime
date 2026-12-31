package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestIndividualHalfwidth(t *testing.T) {
	for _, tc := range []struct {
		enable  func(*Session)
		k, want string
	}{
		{func(s *Session) { s.HalfwidthBackslash = true }, `\`, `你\——；，好`},
		{func(s *Session) { s.HalfwidthUnderscore = true }, "_", "你、_；，好"},
		{func(s *Session) { s.HalfwidthDoubleQuote = true }, `"`, `你、——"，好`},
	} {
		s := newTonelessSession(true)
		tc.enable(s)
		if snap := key(s, tc.k); snap.Handled || snap.Commit != "" {
			t.Fatalf("閒置的 %q 應交還應用程式：%+v", tc.k, snap)
		}
		for _, k := range `su'\_"<cl3` {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("只指定 %q，送出 %q，要 %q", tc.k, got, tc.want)
		}
	}
}

func TestIndividualHalfwidthMixed(t *testing.T) {
	for _, l := range []layout.Layout{layout.Standard, layout.ETen} {
		s := mixedLayoutSession(l)
		s.HalfwidthBackslash, s.HalfwidthUnderscore, s.HalfwidthDoubleQuote = true, true, true
		for _, keys := range []string{"user_name", `C:\Users`, `hello"world`} {
			for _, k := range keys {
				key(s, string(k))
			}
			if got := key(s, proto.KeyEnter).Commit; got != keys {
				t.Errorf("%s 的 %q 變成 %q", l.Name(), keys, got)
			}
		}
	}
}
