//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestCompleteRequestTakesTheWordAndCommits(t *testing.T) {
	s := openBox(t, sessiontest.Completion, ipcToneOptional)
	symbolType(s, "ㄋㄧˇㄧㄌㄨㄕㄨㄣ")
	if snap := s.send(proto.Request{Type: proto.Complete, Word: "一路順風"}); !snap.Handled {
		t.Fatalf("沒有接受補全：%+v", snap)
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "你一路順風" {
		t.Fatalf("送出 %q", got)
	}
}

// 畫面上的補全已經過時（例如又打了字），引擎算出的不是同一個詞就不接受。
func TestCompleteRequestRefusesAnotherWord(t *testing.T) {
	s := openBox(t, sessiontest.Completion, ipcToneOptional)
	symbolType(s, "ㄋㄧˇㄧㄌㄨㄕㄨㄣ")
	if snap := s.send(proto.Request{Type: proto.Complete, Word: "一路平安"}); snap.Handled {
		t.Fatal("接受了不是目前補全的詞")
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "你一路順" {
		t.Fatalf("送出 %q", got)
	}
}

// 游標在組字最後時 → 跟 Tab 一樣接受補全；沒有補全時 → 照舊不動。
func TestRightArrowAcceptsCompletionAtEnd(t *testing.T) {
	s := openBox(t, sessiontest.Completion, 0)
	snap := symbolType(s, "ㄋㄧˇㄧˊㄌㄨˋㄕㄨㄣˋ")
	if snap.Suggestion == "" {
		t.Fatalf("應有補全建議：%+v", snap)
	}
	snap = s.key(proto.KeyRight)
	if !snap.Handled || snap.Text() != "你一路順風" || snap.Suggestion != "" {
		t.Fatalf("→ 沒有接受補全：%+v", snap)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "你一路順風" {
		t.Fatalf("送出 %q", got)
	}
}

// 游標不在最後時 → 是移游標，不接受補全。
func TestRightArrowMovesCursorBeforeEnd(t *testing.T) {
	s := openBox(t, sessiontest.Completion, 0)
	symbolType(s, "ㄋㄧˇㄧˊㄌㄨˋㄕㄨㄣˋ")
	s.key(proto.KeyLeft)
	snap := s.key(proto.KeyRight)
	if snap.Text() != "你一路順" || snap.Cursor.Rune != 4 {
		t.Fatalf("→ 應只移游標：%+v", snap)
	}
}

// 沒有補全時，句尾的 → 照舊吃掉不動作：文字與游標都不變（#338）。
func TestRightArrowAtEndWithoutCompletionKeepsComposition(t *testing.T) {
	s := openBox(t, sessiontest.Completion, 0)
	snap := symbolType(s, "ㄋㄧˇ")
	if snap.Suggestion != "" {
		t.Fatalf("不該有補全：%+v", snap)
	}
	after := s.key(proto.KeyRight)
	if !after.Handled || after.Text() != snap.Text() || after.Cursor != snap.Cursor {
		t.Fatalf("→ 改了組字：%+v → %+v", snap, after)
	}
}

// 聲調選填時最後一個音節還沒完成，畫面沒有補全；→ 只把音節收完（顯示補全），不接受還沒看到的補全。
// 補全出現之後再按一次 → 才接受（#338）。
func TestRightArrowDoesNotAcceptACompletionTheUntonedKeyRevealed(t *testing.T) {
	s := openBox(t, sessiontest.Completion, ipcToneOptional)
	snap := symbolType(s, "ㄋㄧˇㄧㄌㄨㄕㄨㄣ")
	if snap.Suggestion != "" {
		t.Fatalf("未完成的注音不該有補全：%+v", snap)
	}
	snap = s.key(proto.KeyRight)
	if snap.Text() == "你一路順風" {
		t.Fatalf("→ 接受了畫面上沒有的補全：%+v", snap)
	}
	if snap.Suggestion == "" {
		t.Fatalf("收完音節後應出現補全：%+v", snap)
	}
	if snap = s.key(proto.KeyRight); snap.Text() != "你一路順風" {
		t.Fatalf("補全出現後 → 沒有接受：%+v", snap)
	}
}

// 新酷音（Tab 換斷詞）、小麥注音（Tab 換候選）的 Tab 不接受補全，句尾的 → 也不接受（#338）。
func TestRightArrowFollowsTheInputStyleTab(t *testing.T) {
	for _, id := range []string{"chewing", "mcbopomofo"} {
		p, ok := inputstyle.Get(id)
		if !ok {
			t.Fatal(id)
		}
		s := openStyledBox(t, sessiontest.Completion, 0, p)
		snap := symbolType(s, "ㄋㄧˇㄧˊㄌㄨˋㄕㄨㄣˋ")
		if snap.Suggestion == "" {
			t.Fatalf("%s：應有補全建議：%+v", id, snap)
		}
		if snap = s.key(proto.KeyRight); snap.Text() == "你一路順風" {
			t.Fatalf("%s：→ 接受了補全：%+v", id, snap)
		}
	}
}
