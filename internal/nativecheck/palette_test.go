//go:build nativecheck && !nativegolden

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/emoji"
	"github.com/0c-biggo/0c-ime/core/session"
)

const (
	hideEquals   = 1 << 18
	disableEmoji = 1 << 19
	noLearning   = 1 << 20
)

func (r *replay) palette(flags int) *session.Session {
	s := r.markSession(flags)
	if flags&disableEmoji != 0 {
		s.EmojiShortcut = "off"
	}
	s.EmojiEqualsFirst = flags&hideEquals == 0
	s.NoLearning = flags&noLearning != 0
	return s
}

func TestPalettePack(t *testing.T) {
	r, dict := packReplay(t)
	s := session.New(r.m)
	s.MixedInput, s.Preview02, s.ZhuyinErrorHint = true, true, true
	s.English = dict
	s.EmojiShortcut = "equals"
	r.vocabKeys = true
	r.add("s\t0\t131074", "0")
	r.keys(s, "=ji32 wu0 ", "Home", "Right", "Down", "2", "Enter")
	if !r.m.ZhuyinKeyPicked("我", "ㄉ") {
		t.Fatal("沒有學到我ㄉ")
	}
	r.save()
	r.load()
	r.keys(s, "=ji32 wu0 ", "==")
	r.request(s, 9, "", false, false, emoji.ID("👨‍👩‍👧‍👦"))
	r.keys(s, "Left", "Right", "Backspace", "`", "8", "Up", "Tab", "3", "Enter")
	r.keys(s, "=ji32 ", "Down", "2", "Enter")
	if r.m.ZhuyinKeyPicked("我", "ㄉ") {
		t.Fatal("沒有取消我ㄉ")
	}
	r.save()
	r.run()
}
