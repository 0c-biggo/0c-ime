//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func spaceBox(t *testing.T, mixed, off bool) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.SpaceSelects = !off
	return openStyledBox(t, sessiontest.Basic, btoi(mixed)*ipcMixedInput, p)
}

// #107、#110：關閉「空白鍵選字」時，一般注音模式的注音打完後空白插入半形空白，↓ 選字。
func TestSpaceInsertsSpaceWhenSelectionOff(t *testing.T) {
	s := spaceBox(t, false, true)
	s.reading("ㄨㄛˇ")
	if snap := s.key(" "); !snap.Handled || snap.Candidates != nil || snap.Text() != "我 " || snap.Commit != "" {
		t.Fatalf("注音打完後空白插入半形空白、不開候選：%+v", snap)
	}
	s.reading("ㄒㄧㄤˇ")
	if snap := s.key(" "); snap.Text() != "我 想 " || snap.Candidates != nil {
		t.Fatalf("繼續打字後再按空白：%q", snap.Text())
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "我 想 " {
		t.Fatalf("Enter 提交含空白：%q", snap.Commit)
	}
}

func TestSpaceStillCompletesFirstToneWhenSelectionOff(t *testing.T) {
	s := spaceBox(t, false, true)
	s.key("t") // ㄔ 還沒打完
	if snap := s.key(" "); !snap.Handled || snap.Text() != "吃" || snap.Candidates != nil {
		t.Fatalf("未打完的注音：空白仍是一聲：%+v", snap)
	}
	if snap := s.key(" "); snap.Text() != "吃 " {
		t.Fatalf("一聲完成後的空白插入空白：%q", snap.Text())
	}
}

func TestDownSelectsAndSpacePagesWhenSelectionOff(t *testing.T) {
	s := spaceBox(t, false, true)
	s.reading("ㄨㄛˇ")
	s.reading("ㄒㄧㄤˇ")
	s.key(proto.KeyLeft)
	if snap := s.key(" "); snap.Text() != "我 想" || snap.Candidates != nil {
		t.Fatalf("游標在中間插入空白：%q", snap.Text())
	}
	open := s.key(proto.KeyDown)
	if open.Candidates == nil {
		t.Fatal("↓ 仍可開候選")
	}
	// 候選開著時空白照舊換頁（只有一頁時繞回第一頁），不插入空白也不關候選。
	if snap := s.key(" "); snap.Candidates == nil || snap.Text() != open.Text() {
		t.Fatalf("候選開著時空白換頁：%+v", snap)
	}
}

func TestSpaceIdleGoesToAppWhenSelectionOff(t *testing.T) {
	s := spaceBox(t, false, true)
	if snap := s.key(" "); snap.Handled {
		t.Fatal("沒在組字時空白交還應用程式")
	}
}

// 預設（零值）維持空白選字；中英混打不論開關都插入空白。
func TestSpaceSelectionDefaultAndMixedInput(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	if snap := s.key(" "); snap.Candidates == nil || snap.Text() != "我" {
		t.Fatalf("預設空白開候選：%+v", snap)
	}
	for _, off := range []bool{false, true} {
		s := spaceBox(t, true, off)
		s.reading("ㄨㄛˇ")
		if snap := s.key(" "); snap.Candidates != nil || snap.Text() != "我 " {
			t.Fatalf("off=%v：中英混打照舊插入空白：%+v", off, snap)
		}
	}
}
