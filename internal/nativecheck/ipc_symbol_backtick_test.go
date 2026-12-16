//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #387：靈犀的標點習慣 ` 開符號選單，選單開著時再按一次 ` 打出半形 `（比照 = 選單再按 = 打等號）。
// 寫 Markdown 的人不必切英文。

func TestDoubleBacktickTypesBacktick(t *testing.T) {
	s := newSession(t)
	s.key("`")
	snap := s.key("`")
	if !snap.Handled || snap.Commit != "`" || snap.Text() != "" || snap.Candidates != nil || s.composing() {
		t.Fatalf("沒在組字時連按兩次 ` 直接送出 `：%+v", snap)
	}
	if len(symbolStore(s).SymbolRecent) != 0 || snap.PersonalChanged {
		t.Fatal("打出 ` 不記成最近使用的符號")
	}
	// 換過分頁一樣。
	s.press("`", proto.KeyTab, proto.KeyTab)
	if snap = s.key("`"); snap.Commit != "`" || snap.Candidates != nil {
		t.Fatalf("換分頁後再按 `：%+v", snap)
	}
	// 私人欄位（不列最近）也一樣。
	snap = s.send(proto.Request{Type: proto.Key, Key: "`", Private: true})
	if snap.Candidates == nil {
		t.Fatal("私人欄位照樣開符號選單")
	}
	if snap = s.send(proto.Request{Type: proto.Key, Key: "`", Private: true}); snap.Commit != "`" {
		t.Fatalf("私人欄位連按兩次 `：%+v", snap)
	}
}

// 組字中：` 插在游標處、留在組字區，同 = 選單再按 = 的做法。
func TestDoubleBacktickInComposition(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.key("`")
	snap := s.key("`")
	if snap.Commit != "" || snap.Text() != "我`" || snap.Cursor.Rune != 2 || snap.Candidates != nil {
		t.Fatalf("句尾：%+v", snap)
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "我`" {
		t.Fatalf("送出：%q", snap.Commit)
	}

	s = newSession(t)
	s.reading("ㄨㄛˇ")
	s.reading("ㄨㄛˇ")
	s.key(proto.KeyLeft)
	s.press("`", "`")
	if snap = s.last; snap.Text() != "我`我" || snap.Cursor.Rune != 2 {
		t.Fatalf("游標在中間：%q %+v", snap.Text(), snap.Cursor)
	}

	// 未打完的注音：跟 = 選單一樣保留成符號，` 接在後面。
	eq, bt := paletteSession(t, 0), newSession(t)
	eq.key("r")
	bt.key("r")
	eq.press("=", "=")
	bt.press("`", "`")
	if got, want := bt.last.Text(), eq.last.Text(); got != "ㄐ`" || want != "ㄐ=" {
		t.Fatalf("未打完的注音：` 得 %q，= 得 %q", got, want)
	}
}

// 中英混打：英文後面接著按兩次 `，` 接在英文後面；沒在組字時直接送出。
func TestDoubleBacktickMixedInput(t *testing.T) {
	s := mixedSession(t)
	if snap := s.press("`", "`"); snap.Commit != "`" || s.composing() {
		t.Fatalf("混打沒在組字：%+v", snap)
	}
	s.typeKeys("DNS")
	snap := s.press("`", "`")
	if snap.Text() != "DNS`" || snap.Commit != "" || snap.Candidates != nil {
		t.Fatalf("混打英文後：%+v", snap)
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "DNS`" {
		t.Fatalf("送出：%q", snap.Commit)
	}
}

// 其他標點習慣不改：新酷音、小麥參考的 ` 照舊開選單，再按 ` 沒有作用；微軟參考的 ` 照舊是全形標點前導。
func TestDoubleBacktickOtherStylesUnchanged(t *testing.T) {
	for _, id := range []string{"chewing", "mcbopomofo"} {
		s := styleBox(t, id, 0)
		s.key("`")
		snap := s.key("`")
		if snap.Commit != "" || snap.Candidates == nil || symbolTab(s) == "" {
			t.Fatalf("%s：再按 ` 不打出 `：%+v", id, snap)
		}
	}
	s := styleBox(t, "microsoft", 0)
	if snap := s.press("`", "`"); snap.Text() != "｀" || snap.Commit != "" {
		t.Fatalf("微軟參考：` 是全形標點前導，`` 打 ｀：%+v", snap)
	}
}

// 組字中在符號上按 ↑ 開的選單是替換那個符號用的，` 不換掉它、選單照開。
func TestBacktickInReplacingSymbolMenu(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.press("<", proto.KeyUp)
	if symbolTab(s) == "" {
		t.Fatal("↑ 應開符號選單")
	}
	snap := s.key("`")
	if snap.Text() != "我，" || snap.Candidates == nil || snap.Commit != "" {
		t.Fatalf("↑ 開的選單按 `：%+v", snap)
	}
}
