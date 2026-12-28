package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestMicrosoftFullWidthEnglishPunctuation(t *testing.T) {
	s := newSession()
	p, _ := inputstyle.Get("microsoft")
	s.InputStyle = p.Rules
	s.Handle(proto.Request{Type: proto.Mode, On: true})
	key(s, proto.KeyShiftSpace)
	for _, c := range []struct{ k, wide, pick string }{{",", "，", "、"}, {".", "．", "。"}} {
		if a := key(s, c.k); a.Text() != c.wide || a.Commit != "" {
			t.Fatalf("全形英文 %q 應可編輯：%+v", c.k, a)
		}
		key(s, proto.KeyLeft)
		key(s, proto.KeyDown)
		if a := key(s, "2"); a.Text() != c.pick || a.Commit != "" || a.Candidates != nil {
			t.Fatalf("選 %q：%+v", c.pick, a)
		}
		if a := key(s, proto.KeyEnter); a.Commit != c.pick || a.Text() != "" {
			t.Fatalf("送出 %q：%+v", c.pick, a)
		}
	}
}
