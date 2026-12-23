//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 成對括號裡打字時游標停在右括號前（你（一路順｜））。後面只剩右括號時補全照樣顯示，
// Tab 和 → 都把字補在游標前，再按 → 才移出括號。
func TestChineseCompletionBeforeCloser(t *testing.T) {
	for _, accept := range []string{proto.KeyTab, proto.KeyRight} {
		s := openBox(t, sessiontest.Completion, 0)
		s.typeKeys("su3()")
		s.key(proto.KeyLeft)
		if snap := s.typeKeys("u6xj4gjp4"); snap.Text() != "你（一路順）" || snap.Suggestion != "風" {
			t.Fatalf("括號內應有補全：%+v", snap)
		}
		if snap := s.key(accept); !snap.Handled || snap.Text() != "你（一路順風）" || snap.Cursor.Rune != 6 || snap.Suggestion != "" {
			t.Fatalf("%s 沒有接受補全：%+v", accept, snap)
		}
		if snap := s.key(proto.KeyRight); snap.Text() != "你（一路順風）" || snap.Cursor.Rune != 7 {
			t.Fatalf("收下後 → 應移出括號：%+v", snap)
		}
		if got := s.key(proto.KeyEnter).Commit; got != "你（一路順風）" {
			t.Fatal(got)
		}
	}

	// 右括號後面還有字：不是句尾，不顯示補全，→ 是移游標。
	s := openBox(t, sessiontest.Completion, 0)
	s.typeKeys("su3()su3")
	s.key(proto.KeyLeft)
	s.key(proto.KeyLeft)
	if snap := s.typeKeys("u6xj4gjp4"); snap.Text() != "你（一路順）你" || snap.Suggestion != "" {
		t.Fatalf("非句尾不應有補全：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); snap.Text() != "你（一路順）你" || snap.Cursor.Rune != 6 {
		t.Fatalf("非句尾 → 應移動游標：%+v", snap)
	}
}

// 括號內的同音替換同句尾：Tab 先預覽，第二次 Tab 才接受；→ 要開「→ 也接受改字建議」才接受。
func TestHomophoneRewriteBeforeCloser(t *testing.T) {
	for _, flags := range []int{0, ipcRightRewrite} {
		s := openBox(t, homophoneWords, flags)
		typeXiaolong(s)
		s.typeKeys("()")
		s.key(proto.KeyLeft)
		before := typeXiaolong(s)
		if before.Suggestion != "" {
			t.Fatalf("原組字不應被改寫：%+v", before)
		}
		text := before.Text()
		runes := []rune(text)
		want := string(runes[:len(runes)-3]) + "小籠包" + string(runes[len(runes)-1:])
		if snap := s.key(proto.KeyRight); snap.Text() != text || snap.Cursor.Rune != len(runes) {
			t.Fatalf("未顯示預覽時 → 應移出括號：%+v", snap)
		}
		s.key(proto.KeyLeft)
		if snap := s.key(proto.KeyTab); snap.Text() != text || snap.Suggestion != "小龍 → 小籠包" || snap.SuggestedText() != want {
			t.Fatalf("同音替換預覽：%+v", snap)
		}
		after := text
		if flags != 0 {
			after = want
		}
		if snap := s.key(proto.KeyRight); snap.Text() != after || snap.Commit != "" {
			t.Fatalf("flags=%d，預期 %q：%+v", flags, after, snap)
		}
		if flags == 0 {
			s.key(proto.KeyLeft)
			s.key(proto.KeyTab)
			if snap := s.key(proto.KeyTab); snap.Text() != want {
				t.Fatalf("第二次 Tab 應接受：%+v", snap)
			}
		}
		if got := s.key(proto.KeyEnter).Commit; got != want {
			t.Fatal(got)
		}
	}
}

// 觸控候選列點補全詞；預覽字串也要插在右括號前。
func TestTouchCompleteBeforeCloser(t *testing.T) {
	s := openBox(t, sessiontest.Completion, 0)
	s.typeKeys("su3()")
	s.key(proto.KeyLeft)
	if snap := s.typeKeys("u6xj4gjp4"); snap.SuggestedText() != "你（一路順風）" {
		t.Fatalf("預覽：%q", snap.SuggestedText())
	}
	if snap := s.send(proto.Request{Type: proto.Complete, Word: "一路順風"}); !snap.Handled || snap.Text() != "你（一路順風）" || snap.Cursor.Rune != 6 {
		t.Fatalf("沒有接受補全：%+v", snap)
	}
}
