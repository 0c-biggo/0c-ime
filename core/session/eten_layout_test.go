package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 切回標準排列：= 開 Emoji、混打照舊、' 是頓號。
func TestStandardLayoutUnchangedAfterSetLayout(t *testing.T) {
	s := newSession()
	s.SetLayout(layout.ETen)
	s.SetLayout(layout.Standard)
	s.EmojiShortcut = "equals"
	if snap := key(s, "="); snap.Candidates == nil {
		t.Fatalf("標準排列的 = 開 Emoji 選單：%+v", snap)
	}
	key(s, proto.KeyEscape)
	if snap := key(s, "'"); snap.Text() != "、" {
		t.Fatalf("標準排列的 ' 是頓號：%+v", snap)
	}
	key(s, proto.KeyEscape)
	s.MixedInput = true
	typeSyl(s, "ㄨㄛˇ")
	if snap := key(s, " "); snap.Candidates != nil || snap.Text() != "我 " {
		t.Fatalf("標準排列的混打照舊插入空白：%+v", snap)
	}
	s.SetLayout(nil)
	if s.layout != layout.Standard {
		t.Fatal("nil 排列應為標準排列")
	}
}

func TestETenToneless(t *testing.T) {
	s := newTonelessSession(true)
	s.SetLayout(layout.ETen)
	for _, k := range "nehz" {
		key(s, string(k))
	}
	if got := commitText(s); got != "你好" {
		t.Fatalf("倚天不打聲調：%q", got)
	}
	key(s, "n")
	key(s, "e")
	if got := key(s, "'").Text(); got != "你ㄘ" {
		t.Fatalf("倚天的 ' 是 ㄘ：%q", got)
	}
}
