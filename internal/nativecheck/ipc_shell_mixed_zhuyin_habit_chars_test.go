//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #296：句首選過一次 ㄓ（在「之」的清單裡選原樣注音）之後，句首的 5␣ 照紀錄出 ㄓ，
// 「之前」打成「ㄓ前」；在 ㄓ 上按 ↓ 只有 ㄓ、原按鍵與各聲調，回不到「之」。原樣音節自己有字時，
// ↓ 在各聲調後面接著列這個讀音的字；選了換回一般的字，也算反悔，選過的注音文紀錄消失。
// 句首後來改成不記也不套用（TestZhuyinHabitStartKeepsChars），中文後面（我ㄓ前）照舊是這條路。
func zhuyinCharsEngine(t *testing.T) *engineIPC {
	t.Helper()
	return openBox(t, sessiontest.ZhuyinChars, ipcMixedInput).engine
}

func habitBox(e *engineIPC) *sessionBox {
	e.Helper()
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

func habitRecords(e *engineIPC) map[string]json.RawMessage {
	e.Helper()
	e.advance(e.conn)
	var st struct{ ZhuyinKeys map[string]json.RawMessage }
	if err := json.Unmarshal(dataRead(e.T, filepath.Dir(e.user), "user.json"), &st); err != nil {
		e.Fatal(err)
	}
	return st.ZhuyinKeys
}

func downPick(t *testing.T, s *sessionBox, at int, want string) proto.Snapshot {
	t.Helper()
	s.send(proto.Request{Type: proto.Cursor, To: at})
	snap := s.key(proto.KeyDown)
	return cursorChoose(t, s, snap, want)
}

func learnBackPick(t *testing.T, e *engineIPC, keys string, at int, symbol string) {
	t.Helper()
	s := habitBox(e)
	s.typeKeys(keys)
	downPick(t, s, at, symbol)
	s.key(proto.KeyEnter)
	e.close(s.id)
}

func TestZhuyinHabitSyllableBackToChar(t *testing.T) {
	e := zhuyinCharsEngine(t)
	if got := habitBox(e).typeKeys("ji35 fu06").Text(); got != "我之前" {
		t.Fatalf("沒有紀錄時 我5␣fu06：%q", got)
	}
	// 在「之」的清單選最後的原樣注音 ㄓ：記下「我」後面的 ㄓ。
	learnBackPick(t, e, "ji35 ", 1, "ㄓ")
	if records := habitRecords(e); records["我\tㄓ"] == nil {
		t.Fatalf("應記下 我ㄓ：%v", records)
	}

	s := habitBox(e)
	if snap := s.typeKeys("ji35 fu06"); snap.Text() != "我ㄓ前" {
		t.Fatalf("紀錄套用（客戶看到的畫面）：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	items := itemTexts(s.key(proto.KeyDown))
	if want := []string{"ㄓ", "5 ", "ㄓˊ", "ㄓˇ", "ㄓˋ", "ㄓ˙", "之", "支", "知"}; !slices.Equal(items, want) {
		t.Fatalf("ㄓ 的 ↓ 應接著列出字：%q，要 %q", items, want)
	}
	snap := s.send(proto.Request{Type: proto.Select, Index: slices.Index(items, "之")})
	if snap.Text() != "我之前" {
		t.Fatalf("選回之：%q", snap.Text())
	}
	// 換回來的字跟平常 5␣ 出的字一樣：↓ 的清單（之前、原按鍵、之、5␣…）與沒有紀錄時相同。
	plain := habitBox(zhuyinCharsEngine(t))
	plain.typeKeys("ji35 fu06")
	plain.send(proto.Request{Type: proto.Cursor, To: 1})
	want := itemTexts(plain.key(proto.KeyDown))
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	if items := itemTexts(s.key(proto.KeyDown)); !slices.Equal(items, want) || !slices.Contains(items, "5 ") {
		t.Fatalf("之 的 ↓：%q，沒有紀錄時 %q", items, want)
	}
	s.key(proto.KeyEscape)
	s.key(proto.KeyEnter)
	if records := habitRecords(e); records["我\tㄓ"] != nil {
		t.Fatalf("選回字是反悔，紀錄應消失：%v", records)
	}
	if got := habitBox(e).typeKeys("ji35 fu06").Text(); got != "我之前" {
		t.Fatalf("反悔後重打：%q", got)
	}

	// 選別的字照樣鎖定那個字。
	learnBackPick(t, e, "ji35 ", 1, "ㄓ")
	s = habitBox(e)
	s.typeKeys("ji35 ")
	if snap := downPick(t, s, 1, "支"); snap.Text() != "我支" {
		t.Fatalf("選支：%q", snap.Text())
	}

	// 中文後面的 t␣（吃）同一條路。
	e = zhuyinCharsEngine(t)
	learnBackPick(t, e, "ji3t ", 1, "ㄔ")
	s = habitBox(e)
	if snap := s.typeKeys("ji3t "); snap.Text() != "我ㄔ" {
		t.Fatalf("紀錄套用：%q", snap.Text())
	}
	if snap := downPick(t, s, 1, "吃"); snap.Text() != "我吃" {
		t.Fatalf("選回吃：%q", snap.Text())
	}
	s.key(proto.KeyEnter)
	if got := habitBox(e).typeKeys("ji3t ").Text(); got != "我吃" {
		t.Fatalf("反悔後重打：%q", got)
	}
}

// 從原樣音節的清單換了有字的聲調（ㄓ → ㄓˋ）也一樣列字；自己沒有字的原樣注音（c␣ 的 ㄏ）清單不變。
func TestSyllableLiteralCharsOnlyWhenReadable(t *testing.T) {
	e := zhuyinCharsEngine(t)
	learnBackPick(t, e, "ji35 ", 1, "ㄓ")
	s := habitBox(e)
	s.typeKeys("ji35 ")
	if snap := downPick(t, s, 1, "ㄓˋ"); snap.Text() != "我ㄓˋ" {
		t.Fatalf("換聲調：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	items := itemTexts(s.key(proto.KeyDown))
	if !slices.Contains(items, "是") || !slices.Contains(items, "至") || slices.Contains(items, "之") {
		t.Fatalf("ㄓˋ 的 ↓：%q", items)
	}
	if snap := s.send(proto.Request{Type: proto.Select, Index: slices.Index(items, "是")}); snap.Text() != "我是" {
		t.Fatalf("選是：%q", snap.Text())
	}

	s = habitBox(e)
	s.typeKeys("ji3c ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	if items := itemTexts(s.key(proto.KeyDown)); !slices.Equal(items, []string{"ㄏ", "c ", "ㄏˊ", "ㄏˇ", "ㄏˋ", "ㄏ˙"}) {
		t.Fatalf("ㄏ 的 ↓ 不變：%q", items)
	}
}
