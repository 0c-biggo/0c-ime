//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #169：從輸入法選單切換「輸出簡體字」是全域設定，不是對這個輸入框的操作。快照照目前的畫面，
// 只跟著按鍵的暫存（Shift 誤觸還原、Tab 修正的撤銷、加詞標示……）都要留著。
func TestOutputSimplifiedKeepsMarkAndDoesNotCountAsAnAction(t *testing.T) {
	s := openBox(t, markWords, 0)
	s.reading("ㄨㄛˇ ㄏㄜˊ ㄕˋ ㄐㄧㄝˊ")
	selectAt(t, s, 2, "世")
	selectAt(t, s, 3, "傑")
	s.send(proto.Request{Type: proto.Cursor, To: 4})
	s.key(proto.KeyShiftLeft)
	before := s.key(proto.KeyShiftLeft)
	snap := s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	if !snap.OutputSimplified || !hasMarked(snap) || !slices.Equal(snap.Notices, append(before.Notices, "已切換為輸出簡體字")) || snap.Revision != before.Revision || snap.Text() != before.Text() {
		t.Fatalf("切換的快照：%+v\n切換前：%+v", snap, before)
	}
	if snap := s.key(proto.KeyEnter); !slices.Contains(snap.Notices, "已加入詞庫：世傑") {
		t.Fatalf("切換之後標示還在、Enter 照樣加詞：%+v", snap)
	}
}
