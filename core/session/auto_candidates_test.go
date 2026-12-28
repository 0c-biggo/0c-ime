package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestAutoCandidates(t *testing.T) {
	s := newSession()
	if a := typeSyl(s, "ㄐㄧㄥˇ"); a.Candidates != nil || key(s, "!").Text() != "景！" {
		t.Fatalf("預設關閉時照常輸入標點：%+v", a)
	}
	s = newSession()
	s.AutoCandidates = true
	s.SelectionKeys = "asdfghjkl;"
	c := typeSyl(s, "ㄐㄧㄥˇ").Candidates
	if c == nil || !c.Preview || c.StepKeys || c.Highlight != -1 || len(c.Items) < 2 || c.Items[1].Key != "2" {
		t.Fatalf("預覽應標數字：%+v", c)
	}
	if a := s.Handle(proto.Request{Type: proto.Select, Index: c.Items[1].ID}); a.Text() != "井" || a.Candidates != nil || a.Commit != "" {
		t.Fatalf("Shift＋2 應保留組字：%+v", a)
	}
	typeSyl(s, "ㄨㄛˇ")
	if a := key(s, proto.KeyEscape); a.Text() != "井我" || a.Candidates != nil {
		t.Fatalf("Esc 應只收起預覽：%+v", a)
	}
	if a := key(s, "!"); a.Text() != "井我！" || a.Candidates != nil {
		t.Fatalf("Esc 後能打標點：%+v", a)
	}
	typeSyl(s, "ㄐㄧㄥˇ")
	if c := key(s, proto.KeyDown).Candidates; c == nil || c.Preview || c.Items[0].Key != "a" {
		t.Fatalf("↓ 進入一般選字：%+v", c)
	}
	if a := key(s, "s"); a.Text() != "井我！井" || a.Candidates != nil {
		t.Fatalf("一般選字可用自訂鍵：%+v", a)
	}
}

func TestAutoCandidatesToneless(t *testing.T) {
	s := newTonelessSession(true)
	s.AutoCandidates = true
	if a := typeBare(s, "ㄋㄧ"); a.Text() != "ㄋㄧ" || a.Candidates == nil || !a.Candidates.Preview {
		t.Fatalf("預覽不改動注音：%+v", a)
	}
	if a := key(s, "3"); a.Text() != "你" || a.Candidates == nil {
		t.Fatalf("預覽中按數字仍是聲調：%+v", a)
	}
	typeBare(s, "ㄏㄠ")
	if a := key(s, proto.KeyBackspace); a.Text() != "你ㄏ" || a.Candidates != nil {
		t.Fatalf("應只刪掉 ㄠ：%+v", a)
	}
	c := typeBare(s, "ㄠ").Candidates
	if c == nil || len(c.Items) == 0 {
		t.Fatal("缺少預覽")
	}
	if a := s.Handle(proto.Request{Type: proto.Select, Index: c.Items[0].ID}); a.Text() != "你好" || a.Commit != "" || a.Candidates != nil {
		t.Fatalf("選取後才完成末尾的音節：%+v", a)
	}
	if got := commitText(s); got != "你好" {
		t.Fatalf("送出 %q", got)
	}
}

func TestAutoCandidatesPage(t *testing.T) {
	lex, sys := sessiontest.Many()
	s := New(personal.NewModel(lex, sys))
	s.AutoCandidates = true
	s.InputStyle.CandidatePageSize = 8
	typeSyl(s, "ㄕˋ")
	c := key(s, proto.KeyPageDown).Candidates
	if c == nil || !c.Preview || c.Page != 1 || c.Pages != 2 || c.Items[0].ID != 8 {
		t.Fatalf("PageDown 翻到第二頁：%+v", c)
	}
	if a := s.Handle(proto.Request{Type: proto.Select, Index: c.Items[0].ID}); a.Text() != c.Items[0].Text || a.Candidates != nil {
		t.Fatalf("Shift＋1 選第二頁第一項：%+v", a)
	}
}

func TestAutoCandidatesTabCycle(t *testing.T) {
	s := newSession()
	p, _ := inputstyle.Get("mcbopomofo")
	s.InputStyle = p.Rules
	s.AutoCandidates = true
	typeSyl(s, "ㄐㄧㄥˇ")
	if a := key(s, proto.KeyTab); a.Text() != "井" || a.Candidates != nil {
		t.Fatalf("Tab 仍換下一字：%+v", a)
	}
	if a := key(s, proto.KeyBackTab); a.Text() != "景" || a.Candidates != nil {
		t.Fatalf("Shift＋Tab 仍換上一字：%+v", a)
	}
}

func TestAutoCandidatesLiteralSymbols(t *testing.T) {
	for _, k := range []string{"!", "@", "#", "$", "%", "^", "&", "*", "(", ")"} {
		a, b := newSession(), newSession()
		a.AutoCandidates = true
		typeSyl(a, "ㄐㄧㄥˇ")
		typeSyl(b, "ㄐㄧㄥˇ")
		got, want := key(a, k), key(b, k)
		if got.Text() != want.Text() || got.Commit != want.Commit || got.Handled != want.Handled {
			t.Errorf("符號 %s 不能選候選，預覽開啟 %q，關閉 %q", k, got.Text(), want.Text())
		}
	}
}
