package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestOutputSimplifiedKeepsGoTransientState(t *testing.T) {
	s := markSession()
	typeReadingLocal(s, "ㄨㄛˇ ㄏㄜˊ ㄕˋ ㄐㄧㄝˊ")
	selectAt(t, s, 2, "世")
	selectAt(t, s, 3, "傑")
	s.Handle(proto.Request{Type: proto.Cursor, To: 4})
	key(s, proto.KeyShiftLeft)
	key(s, proto.KeyShiftLeft)
	// 其他只跟著按鍵的狀態也不能動。
	s.paletteUndo = &literalSpan{0, 1}
	s.pendingToneKey = &toneKeyPending{at: 4, key: "3"}
	s.previewRewrite = true
	stash := &pendingStash{}
	s.toggleStash = stash

	s.Handle(proto.Request{Type: proto.OutputSimplified, On: true})
	if s.mark == nil || s.paletteUndo == nil || s.pendingToneKey == nil || !s.previewRewrite || s.toggleStash != stash {
		t.Fatalf("暫存被清掉：mark %v palette %v tone %v preview %v stash %v", s.mark, s.paletteUndo, s.pendingToneKey, s.previewRewrite, s.toggleStash)
	}
}
