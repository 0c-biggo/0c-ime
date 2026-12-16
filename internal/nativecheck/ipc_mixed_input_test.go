//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 實際手順：注音打一半 → 誤按數字鍵盤 → 退格 → 補聲調。
// #90 起切到英文會清掉未打完的注音，暫存成字面注音只發生在注音模式插入英數時。
func TestResumeZhuyinAfterDeletingAccidentalDigits(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.reading("ㄔ")
	s.key(proto.KeyLeft)
	s.key("j")
	s.key("i")
	for _, k := range "1234" {
		s.key("KP" + string(k))
	}
	for range 4 {
		s.key(proto.KeyBackspace)
	}
	if snap := s.key("3"); snap.Text() != "我吃" || snap.Cursor.Rune != 1 || snap.Commit != "" {
		t.Fatalf("刪掉數字後應能接續原注音：%+v", snap)
	}
}

func TestEnglishCursorMovesThroughPendingLiterals(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.reading("ㄔ")
	s.key(proto.KeyLeft)
	s.key("j")
	s.key("i")
	s.key("KP1") // ㄨㄛ 暫存成字面注音
	s.send(proto.Request{Type: proto.Toggle})
	s.key(proto.KeyLeft)
	if snap := s.key(proto.KeyLeft); snap.Text() != "ㄨㄛ1吃" || snap.Cursor.Rune != 1 {
		t.Fatalf("英文模式應可移入字面注音：%+v", snap)
	}
	if snap := s.key("1"); snap.Text() != "ㄨ1ㄛ1吃" || snap.Cursor.Rune != 2 {
		t.Fatalf("英文插入位置應跟隨畫面游標：%+v", snap)
	}
	s.key(proto.KeyBackspace)
	s.key(proto.KeyRight)
	s.key(proto.KeyRight)
	s.key(proto.KeyBackspace)
	s.send(proto.Request{Type: proto.Toggle})
	// 已進入注音內部編輯，保留字面內容，不猜測使用者是否要重新組音。
	if snap := s.key("3"); snap.Text() != "ㄨㄛ3吃" {
		t.Fatalf("編輯過的原樣注音不得還原舊狀態：%+v", snap)
	}
}

// #90：誤觸 Shift 立即切回注音，放回的是可接續的組音狀態，空白是一聲而不是開候選。
func TestFirstToneAfterRestoringPendingZhuyin(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.key("t") // ㄔ
	s.send(proto.Request{Type: proto.Toggle})
	s.send(proto.Request{Type: proto.Toggle, Restore: true})
	if snap := s.key(" "); snap.Text() != "吃" || snap.Candidates != nil {
		t.Fatalf("回到未完成注音後空白應是一聲，不是開候選：%+v", snap)
	}
}

func TestPendingLiteralRestorationDoesNotUndoEdits(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.key("j")
	s.key("i")
	s.key("KP1")
	s.key(proto.KeyLeft)
	s.key(proto.KeyLeft)
	s.key(proto.KeyBackspace) // 真正刪掉 ㄨ，不能之後又還原它。
	s.key(proto.KeyRight)
	s.key(proto.KeyRight)
	if snap := s.key(proto.KeyBackspace); snap.Text() != "ㄛ" {
		t.Fatalf("刪數字不能復活已刪注音：%+v", snap)
	}
	if snap := s.key("3"); snap.Text() != "ㄛ3" {
		t.Fatalf("修改後的原樣注音應維持原樣：%+v", snap)
	}
}

func TestPendingLiteralKeepsOriginalBackspaceOrder(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.key("i") // 先 ㄛ，再 ㄨ（畫面 ㄨㄛ），退格照畫面順序刪 ㄛ（#309）。
	s.key("j")
	s.key("A")
	s.key(proto.KeyBackspace)
	if snap := s.key(proto.KeyBackspace); snap.Text() != "ㄨ" {
		t.Fatalf("撤銷英數插入後應恢復組音，退格刪畫面上最後的 ㄛ：%+v", snap)
	}
}

func TestPendingLiteralResetDoesNotRestoreOldComposition(t *testing.T) {
	for _, end := range []string{proto.KeyEscape, proto.KeyEnter} {
		s := openBox(t, sessiontest.Basic, 0)
		s.key("j")
		s.key("i")
		s.key("A")
		s.key(end)
		s.reading("ㄔ")
		if snap := s.key(proto.KeyBackspace); snap.Text() != "" {
			t.Fatalf("%s 後不能還原上次組字：%+v", end, snap)
		}
	}
}

func TestEnglishInsertionPreservesSplitWord(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.reading("ㄇㄚˊ")
	if snap := s.reading("ㄈㄢˊ"); snap.Text() != "麻煩" {
		t.Fatalf("需先組出完整詞：%+v", snap)
	}
	s.key(proto.KeyLeft)
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key("1"); snap.Text() != "麻1煩" || snap.Cursor.Rune != 2 {
		t.Fatalf("中間插英數不能把既有漢字變回注音：%+v", snap)
	}
	for _, part := range s.last.Preedit {
		if part.Style != proto.StyleNormal {
			t.Fatalf("插入英數切開已組好的詞，仍應顯示一般文字：%+v", s.last.Preedit)
		}
	}
	if snap := s.key(proto.KeyBackspace); snap.Text() != "麻煩" || snap.Cursor.Rune != 1 {
		t.Fatalf("刪掉數字應還原原詞：%+v", snap)
	}
	s.key("1")
	s.key(proto.KeyLeft)
	s.key(proto.KeyLeft)
	if snap := s.key("A"); snap.Text() != "A麻1煩" || snap.Cursor.Rune != 1 {
		t.Fatalf("句首再插字時仍應保留漢字及游標位置：%+v", snap)
	}
	s.key(proto.KeyRight)
	if snap := s.key(proto.KeyBackspace); snap.Text() != "A1煩" {
		t.Fatalf("真正刪除漢字後不可留下舊字：%+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "A1煩" || snap.Text() != "" || s.learning().Total != 0 {
		t.Fatalf("提交保底畫面但不學入不完整讀音：%+v", snap)
	}
}

func TestMultiplePendingLiteralsRemainIndependent(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.key("j")
	s.key("i")
	s.key("A")
	s.key("v")
	s.key("B")
	s.key(proto.KeyBackspace) // 還原 ㄒ
	s.key(proto.KeyBackspace) // 刪 ㄒ
	s.key(proto.KeyBackspace) // 刪 A、還原 ㄨㄛ
	if snap := s.key("3"); snap.Text() != "我" {
		t.Fatalf("多段混合輸入逐段退格後仍能接續原注音：%+v", snap)
	}
}

func TestPendingLiteralFollowsEarlierEdits(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.reading("ㄔ")
	s.key("j")
	s.key("i")
	s.key("A")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	s.key("B")
	s.send(proto.Request{Type: proto.Cursor, To: 5})
	s.key(proto.KeyBackspace)
	if snap := s.key("3"); snap.Text() != "B吃我" || snap.Cursor.Rune != 3 {
		t.Fatalf("前方插字不能讓暫存注音的位置失準：%+v", snap)
	}
}

func TestReplacingSymbolDoesNotConsumePendingZhuyin(t *testing.T) {
	s := openBox(t, sessiontest.Basic, 0)
	s.key("j")
	s.key("]")
	s.key(proto.KeyDown)
	if snap := pickText(t, s, "』"); snap.Text() != "ㄨ』" {
		t.Fatalf("換符號不能順便還原或刪除前面的注音：%+v", snap)
	}
	s.key(proto.KeyBackspace)
	s.key("i")
	if snap := s.key("3"); snap.Text() != "我" {
		t.Fatalf("刪掉換過的符號仍能接續注音：%+v", snap)
	}
}
