//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 依外殼收到的候選與 ID 選符號。直接輸入的符號可能位於分頁中間。
func pickSymbol(t *testing.T, s *sessionBox, text string) proto.Snapshot {
	t.Helper()
	c := s.last.Candidates
	if c == nil {
		t.Fatalf("找不到 %q，候選未開啟", text)
	}
	for page := c.Page; page > 0; page-- {
		c = s.key(proto.KeyPageUp).Candidates
		if c == nil || c.Page != page-1 {
			t.Fatalf("尋找 %q 時無法回到第 %d 頁", text, page)
		}
	}
	for i := 0; i < c.Pages; i++ {
		for _, item := range c.Items {
			if item.Text == text {
				return s.send(proto.Request{Type: proto.Select, Index: item.ID})
			}
		}
		if i+1 < c.Pages {
			c = s.key(proto.KeyPageDown).Candidates
			if c == nil {
				t.Fatalf("尋找 %q 時翻頁關閉候選", text)
			}
		}
	}
	t.Fatalf("候選沒有 %q", text)
	return proto.Snapshot{}
}

// 變體可能超過一頁。確認完整順序後回到第一頁，才能用原本的數字鍵選字。
func symbolChoices(s *sessionBox) []string {
	s.engine.Helper()
	c := s.last.Candidates
	if c == nil {
		return nil
	}
	if c.Page != 0 {
		s.engine.Fatalf("變體應從第一頁開始，收到 %+v", c)
	}
	got := itemTexts(s.last)
	for page := 1; page < c.Pages; page++ {
		next := s.key(proto.KeyPageDown)
		if next.Candidates == nil || next.Candidates.Page != page {
			s.engine.Fatalf("翻到第 %d 頁失敗 %+v", page+1, next)
		}
		got = append(got, itemTexts(next)...)
	}
	for page := c.Pages - 2; page >= 0; page-- {
		if cur := s.key(proto.KeyPageUp).Candidates; cur == nil || cur.Page != page {
			s.engine.Fatalf("回到第 %d 頁失敗 %+v", page+1, cur)
		}
	}
	return got
}

func symbolTab(s *sessionBox) string {
	if c := s.last.Candidates; c != nil {
		if tab, _, ok := strings.Cut(c.Title, " · Tab → "); ok {
			return tab
		}
	}
	return ""
}

func paletteSession(t *testing.T, flags int) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.CandidateLayout = "grid"
	return openStyledBox(t, sessiontest.Basic, flags|ipcHideEquals, p)
}

// 純符號、取消和私密欄位不一定產生個人檔。若有存檔，檢查實際寫入的欄位。
func symbolStore(s *sessionBox) (st struct {
	Total                     float64
	Uni, Bi                   map[string]float64
	English                   map[string]json.RawMessage
	EmojiRecent, SymbolRecent []string
	PaletteTab                string
}) {
	e := s.engine
	e.Helper()
	e.advance(e.conn)
	b, err := os.ReadFile(e.user)
	if os.IsNotExist(err) {
		return st
	}
	if err != nil {
		e.Fatal(err)
	}
	if err = json.Unmarshal(b, &st); err != nil {
		e.Fatal(err)
	}
	return st
}
