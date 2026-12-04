package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// #387：靈犀的標點習慣 ` 開符號選單，選單開著時再按一次 ` 打出半形 `（比照 = 選單再按 = 打等號）。
// 寫 Markdown 的人不必切英文。

func TestDoubleBacktickTypesBacktick(t *testing.T) {
	s := newSession()
	key(s, "`")
	snap := key(s, "`")
	if !snap.Handled || snap.Commit != "`" || snap.Text() != "" || snap.Candidates != nil || s.Composing() {
		t.Fatalf("沒在組字時連按兩次 ` 直接送出 `：%+v", snap)
	}
	if len(s.model.Store.SymbolRecent) != 0 || snap.PersonalChanged {
		t.Fatal("打出 ` 不記成最近使用的符號")
	}
	// 換過分頁一樣。
	keys(s, "`", proto.KeyTab, proto.KeyTab)
	if snap = key(s, "`"); snap.Commit != "`" || snap.Candidates != nil {
		t.Fatalf("換分頁後再按 `：%+v", snap)
	}
	// 私人欄位（不列最近）也一樣。
	snap = s.Handle(proto.Request{Type: proto.Key, Key: "`", Private: true})
	if snap.Candidates == nil {
		t.Fatal("私人欄位照樣開符號選單")
	}
	if snap = s.Handle(proto.Request{Type: proto.Key, Key: "`", Private: true}); snap.Commit != "`" {
		t.Fatalf("私人欄位連按兩次 `：%+v", snap)
	}
}

// 組字中：` 插在游標處、留在組字區，同 = 選單再按 = 的做法。
func TestDoubleBacktickInComposition(t *testing.T) {
	s := newSession()
	typeSyl(s, "ㄨㄛˇ")
	key(s, "`")
	snap := key(s, "`")
	if snap.Commit != "" || snap.Text() != "我`" || snap.Cursor.Rune != 2 || snap.Candidates != nil {
		t.Fatalf("句尾：%+v", snap)
	}
	if snap = key(s, proto.KeyEnter); snap.Commit != "我`" {
		t.Fatalf("送出：%q", snap.Commit)
	}

	s = newSession()
	typeSyl(s, "ㄨㄛˇ")
	typeSyl(s, "ㄨㄛˇ")
	key(s, proto.KeyLeft)
	keys(s, "`", "`")
	if snap = s.snapshot(); snap.Text() != "我`我" || snap.Cursor.Rune != 2 {
		t.Fatalf("游標在中間：%q %+v", snap.Text(), snap.Cursor)
	}

	// 未打完的注音：跟 = 選單一樣保留成符號，` 接在後面。
	eq, bt := paletteSession(), newSession()
	key(eq, "r")
	key(bt, "r")
	keys(eq, "=", "=")
	keys(bt, "`", "`")
	if got, want := bt.snapshot().Text(), eq.snapshot().Text(); got != "ㄐ`" || want != "ㄐ=" {
		t.Fatalf("未打完的注音：` 得 %q，= 得 %q", got, want)
	}
}

// 中英混打：英文後面接著按兩次 `，` 接在英文後面；沒在組字時直接送出。
func TestDoubleBacktickMixedInput(t *testing.T) {
	s := mixedSession()
	if snap := keys(s, "`", "`"); snap.Commit != "`" || s.Composing() {
		t.Fatalf("混打沒在組字：%+v", snap)
	}
	mixedType(s, "DNS")
	snap := keys(s, "`", "`")
	if snap.Text() != "DNS`" || snap.Commit != "" || snap.Candidates != nil {
		t.Fatalf("混打英文後：%+v", snap)
	}
	if snap = key(s, proto.KeyEnter); snap.Commit != "DNS`" {
		t.Fatalf("送出：%q", snap.Commit)
	}
}

// 其他標點習慣不改：新酷音、小麥參考的 ` 照舊開選單，再按 ` 沒有作用；微軟參考的 ` 照舊是全形標點前導。
func TestDoubleBacktickOtherStylesUnchanged(t *testing.T) {
	for _, id := range []string{"chewing", "mcbopomofo"} {
		s := newSession()
		p, _ := inputstyle.Get(id)
		s.InputStyle = p.Rules
		key(s, "`")
		snap := key(s, "`")
		if snap.Commit != "" || snap.Candidates == nil || symbolTab(s) == "" {
			t.Fatalf("%s：再按 ` 不打出 `：%+v", id, snap)
		}
	}
	s := newSession()
	p, _ := inputstyle.Get("microsoft")
	s.InputStyle = p.Rules
	if snap := keys(s, "`", "`"); snap.Text() != "｀" || snap.Commit != "" {
		t.Fatalf("微軟參考：` 是全形標點前導，`` 打 ｀：%+v", snap)
	}
}

// 組字中在符號上按 ↑ 開的選單是替換那個符號用的，` 不換掉它、選單照開。
func TestBacktickInReplacingSymbolMenu(t *testing.T) {
	s := newSession()
	typeSyl(s, "ㄨㄛˇ")
	keys(s, "<", proto.KeyUp)
	if symbolTab(s) == "" {
		t.Fatal("↑ 應開符號選單")
	}
	snap := key(s, "`")
	if snap.Text() != "我，" || snap.Candidates == nil || snap.Commit != "" {
		t.Fatalf("↑ 開的選單按 `：%+v", snap)
	}
}
