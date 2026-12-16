//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #169：從輸入法選單切換「輸出簡體字」是全域設定，不是對這個輸入框的操作。快照照目前的畫面，
// 只跟著按鍵的暫存（Shift 誤觸還原、Tab 修正的撤銷、加詞標示……）都要留著。
var enableSimplified = proto.Request{Type: proto.OutputSimplified, On: true}

func TestOutputSimplifiedRestoresPendingZhuyin(t *testing.T) {
	s := newSession(t)
	pendingAfterWo(s)
	s.send(toEnglish)
	if snap := s.send(enableSimplified); !snap.Handled || snap.Text() != "我" || snap.Mode != proto.ModeEnglish {
		t.Fatalf("切換的快照照目前的畫面：%+v", snap)
	}
	if snap := s.send(restore); snap.Text() != "我ㄒㄧㄤ" || snap.Mode != proto.ModeZhuyin {
		t.Fatalf("切換之後再按 Shift 應放回清掉的注音：%+v", snap)
	}
}

func TestOutputSimplifiedKeepsPhoneticUndo(t *testing.T) {
	s := splitTypoSession(t)
	fzType(s, typoReading)
	fzSelect(t, s, 3, 1, "盡")
	requirePhoneticPreview(t, s.send(proto.Request{Type: proto.Cursor, To: 4}), "一年難盡", "一言難盡", 0)
	s.key(proto.KeyTab)
	s.send(enableSimplified)
	if got := s.key(proto.KeyBackspace).Text(); got != "一年難盡" {
		t.Fatalf("切換之後 Backspace 應撤銷 Tab 的修正：%q", got)
	}
}
