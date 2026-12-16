//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/emoji"
	"github.com/0c-biggo/0c-ime/core/symbols"
)

const invalidPaletteID = 999999 // 不在目錄內，也避開等號與片語的保留 ID。

// 逐一用選單的固定 ID 選取。每次另開輸入框，以免上一個符號仍在組字中。
func (p *learningProbe) paletteItem(open string, tabs, id int) int {
	p.add("s\t0\t262144") // 等號選單直接列出表情
	p.key(open)
	for range tabs {
		p.key("Tab")
	}
	return p.add(fmt.Sprintf("k\t9,0,0,%d\t", id))
}

func (p *learningProbe) symbolItem(word string, recent bool) int {
	p.t.Helper()
	tab, _, ok := symbols.Locate(word)
	if !ok {
		p.t.Fatalf("找不到符號 %q", word)
	}
	return p.paletteItem("`", tab+btoi(recent), symbols.ID(word))
}

func TestEmojiOrderBoundMigrationAndRoundtrip(t *testing.T) {
	for format := 0; format <= 4; format++ {
		p := newLearningProbe(t)
		p.load(fmt.Sprintf(`{"Format":%d,"Uni":{"保留":2},"EmojiRecent":["🇹🇼","😀","🇹🇼","arbitrary text"]}`, format), 0)
		initial := p.add("w\t\t")
		picks := map[int]string{}
		for _, face := range emoji.Palette("emoji", nil) {
			picks[p.paletteItem("=", 0, emoji.ID(face))] = face
		}
		full := p.add("w\t\t")
		for range 2 {
			p.paletteItem("=", 0, emoji.ID("🇹🇼"))
		}
		p.paletteItem("=", 0, invalidPaletteID)
		end := p.roundtrip()
		p.run()
		if s := p.store(initial); !reflect.DeepEqual(s["EmojiRecent"], []any{"🇹🇼", "😀"}) || tableOf(s, "Uni")["保留"] != 2.0 {
			t.Fatalf("格式 %d 遷移錯誤 %v", format, s)
		}
		for i, word := range picks {
			p.committed(i, word)
		}
		if len(p.store(full)["EmojiRecent"].([]any)) != emoji.MaxRecent {
			t.Fatal("表情最近清單未滿")
		}
		s := p.checkedStore(end)
		recent := s["EmojiRecent"].([]any)
		if len(recent) != emoji.MaxRecent || recent[0] != "🇹🇼" || len(tableOf(s, "English")) != 0 || tableOf(s, "Uni")["保留"] != 2.0 {
			t.Fatalf("格式 %d 的常用表情或學習紀錄異常 %v", format, s)
		}
	}
}

func TestEmojiRecentUpgradeKeepsOrder(t *testing.T) {
	p := newLearningProbe(t)
	p.load(`{"Format":4,"EmojiRecent":["😂","👍","🙏"]}`, 0)
	old := p.add("w\t\t")
	p.add("T\t1000000000\t")
	p.paletteItem("=", 0, emoji.ID("🎉"))
	p.paletteItem("=", 0, emoji.ID("🙏"))
	updated := p.add("w\t\t")
	p.paletteItem("=", 1, emoji.ID("(^_^)"))
	after := p.roundtrip()
	p.run()
	a, b := p.store(old), p.store(updated)
	if !reflect.DeepEqual(a["EmojiRecent"], []any{"😂", "👍", "🙏"}) || len(tableOf(a, "EmojiStats")) != 3 {
		t.Fatalf("格式 4 遷移時未保留順序及分數 %v", a)
	}
	if !reflect.DeepEqual(b["EmojiRecent"], []any{"😂", "👍", "🙏", "🎉"}) {
		t.Fatalf("選一兩次不應改變慣用順序 %v", b)
	}
	if p.checkedStore(after)["PaletteTab"] != "kaomoji" {
		t.Fatal("沒有記住顏文字分頁")
	}
}

func TestSymbolRecentOldFormats(t *testing.T) {
	for _, format := range []int{0, 4, 5, 6} {
		p := newLearningProbe(t)
		p.load(fmt.Sprintf(`{"Format":%d,"Uni":{"保留":2},"EmojiRecent":["😀"]}`, format), 0)
		old := p.add("w\t\t")
		p.add("T\t1000000000\t")
		pick := p.symbolItem("※", false)
		saved := p.roundtrip()
		p.run()
		s := p.store(old)
		if s["SymbolRecent"] != nil || s["SymbolStats"] != nil || tableOf(s, "Uni")["保留"] != 2.0 || !reflect.DeepEqual(s["EmojiRecent"], []any{"😀"}) {
			t.Fatalf("格式 %d 遷移異常 %v", format, s)
		}
		p.preedit(pick, "※")
		if !reflect.DeepEqual(p.checkedStore(saved)["SymbolRecent"], []any{"※"}) {
			t.Fatal("缺少最近使用的符號")
		}
	}
}

func TestSymbolRecentNewerFormatRejected(t *testing.T) {
	p := newLearningProbe(t)
	p.load(`{"Format":9,"SymbolRecent":["※"],"Later":1}`, 2)
	p.run()
}

func TestSymbolRecentCleanAndBounded(t *testing.T) {
	p := newLearningProbe(t)
	p.load(`{"Format":7,"SymbolRecent":["※","任意文字","※","，"],"SymbolStats":{"※":{"s":3},"任意文字":{"s":9},"→":{"s":1}}}`, 0)
	clean := p.add("w\t\t")
	p.add("R\t\t")
	p.add("T\t1000000000\t")
	picks := map[int]string{}
	for _, tab := range symbols.Tabs {
		for _, item := range tab.Items {
			picks[p.symbolItem(item, len(picks) > 0)] = item
		}
	}
	p.paletteItem("`", 0, invalidPaletteID)
	full := p.add("w\t\t")
	p.add("R\t\t")
	p.add("T\t1000000000\t")
	for i := range 3 {
		p.symbolItem("→", i > 0)
	}
	p.symbolItem("※", true)
	last := p.add("w\t\t")
	p.run()
	a, b := p.store(clean), p.store(full)
	stats := tableOf(a, "SymbolStats")
	if !reflect.DeepEqual(a["SymbolRecent"], []any{"※", "，"}) || len(stats) != 1 || tableOf(stats, "※")["s"] != 3.0 {
		t.Fatalf("符號或分數未清理 %v", a)
	}
	for i, word := range picks {
		p.preedit(i, word)
	}
	if len(b["SymbolRecent"].([]any)) != symbols.MaxRecent || len(tableOf(b, "SymbolStats")) != symbols.MaxRecent {
		t.Fatal("最近使用的符號與分數應只留一頁")
	}
	if b["Total"] != 0.0 || len(tableOf(b, "Uni")) != 0 || len(tableOf(b, "English")) != 0 || b["EmojiRecent"] != nil {
		t.Fatalf("符號影響其他學習資料 %v", b)
	}
	if !reflect.DeepEqual(p.store(last)["SymbolRecent"], []any{"→", "※"}) {
		t.Fatal("剛選一次的符號擠掉常用符號")
	}
}
