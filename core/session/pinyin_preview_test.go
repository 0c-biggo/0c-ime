package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestPinyinPreview(t *testing.T) {
	s := newTonelessSession(true)
	s.SetLayout(layout.Pinyin)
	s.AutoCandidates = true
	key(s, "n")
	a := key(s, "i")
	if a.Text() != "ni" || a.Candidates == nil || !a.Candidates.Preview {
		t.Fatalf("無調拼音應保留字母並預覽候選：%+v", a)
	}
	if c := key(s, proto.KeyDown).Candidates; c == nil || c.Preview || !slices.Equal(a.Candidates.Items, c.Items) {
		t.Fatalf("預覽與 ↓ 選字應相同：%+v，%+v", a.Candidates, c)
	}
	key(s, proto.KeyEscape)
	key(s, proto.KeyEscape)
	key(s, "n")
	a = key(s, "i")
	if a.Candidates == nil || len(a.Candidates.Items) < 2 || a.Candidates.Items[1].Text != "泥" {
		t.Fatalf("ni 應列出不同聲調：%+v", a.Candidates)
	}
	if got := s.Handle(proto.Request{Type: proto.Select, Index: a.Candidates.Items[1].ID}); got.Text() != "泥" || got.Commit != "" || got.Candidates != nil {
		t.Fatalf("選取後應收起：%+v", got)
	}
	for _, k := range "hao3" {
		key(s, string(k))
	}
	if got := commitText(s); got != "泥好" {
		t.Fatalf("續打後送出 %q", got)
	}
}

func TestPinyinPreviewEditing(t *testing.T) {
	s := newTonelessSession(true)
	s.SetLayout(layout.Pinyin)
	s.AutoCandidates = true
	key(s, "n")
	key(s, "i")
	if a := key(s, "q"); a.Text() != "niq" || a.Candidates != nil || a.Bell {
		t.Fatalf("無效拼音應保留字母：%+v", a)
	}
	if a := key(s, proto.KeyBackspace); a.Text() != "ni" || a.Candidates == nil || !a.Candidates.Preview {
		t.Fatalf("退格後重開預覽：%+v", a)
	}
	if a := key(s, proto.KeyEscape); a.Text() != "ni" || a.Candidates != nil {
		t.Fatalf("Esc 應只關閉預覽：%+v", a)
	}
	for _, k := range "hao" {
		key(s, string(k))
	}
	if a := key(s, " "); a.Commit != "你好" || a.Candidates != nil {
		t.Fatalf("續打時保留原字母：%+v", a)
	}
}
