package session

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// #408：中英混打、Emoji 選單關著時，沒在組字的 = 以前併進待定按鍵、留在組字區。Chromium 在滑鼠按下前一刻才把組字
// 定案，Google 試算表處理這次點擊時還沒進公式模式，點別的儲存格帶不出 A1。沒在組字的 = 跟混打關著時一樣交還應用程式
// （微軟注音半形的 = 也是同一鍵內送出）。組字中的 =、打到一半的英文後面的 = 照舊留在組字區。
func TestMixedIdleEqualsGoesBackToTheApp(t *testing.T) {
	s := mixedSession()
	s.EmojiShortcut = "off"
	if snap := key(s, "="); snap.Handled || snap.Text() != "" || s.Composing() {
		t.Fatalf("混打、Emoji 關、沒在組字的 = 應交還應用程式：handled=%v 組字=%q", snap.Handled, snap.Text())
	}
	// 連按也一樣，每一下都交還。
	if snap := key(s, "="); snap.Handled || s.Composing() {
		t.Fatalf("第二下 = 也交還應用程式：handled=%v 組字=%q", snap.Handled, snap.Text())
	}
	// = 交還之後接著打的注音照常組字，不被當成 = 開頭的英文。
	if snap := mixedType(s, "su3"); !snap.Handled || strings.Contains(snap.Text(), "=") {
		t.Fatalf("= 之後的注音照常組字：%q", snap.Text())
	}
	if strings.ContainsRune(IdleKeys(layout.Standard, true, "off"), '=') {
		t.Error("混打、Emoji 關：IdleKeys 不該列 =")
	}
	if !strings.ContainsRune(IdleKeys(layout.Standard, true, "equals"), '=') {
		t.Error("混打、Emoji 開：= 開 Emoji 選單，IdleKeys 要列")
	}
	// 全形（Shift＋空白）時 = 打成全形字元，照舊由引擎處理。
	if !strings.ContainsRune(FullWidthIdleKeys(layout.Standard, true, "off"), '=') {
		t.Error("全形時 = 仍由引擎處理")
	}
}

func TestMixedEqualsStaysInAnOngoingComposition(t *testing.T) {
	// 已有組字：= 插進組字區，↓ 列同組符號（#406）。
	s := mixedSession()
	s.EmojiShortcut = "off"
	mixedType(s, "su3 ")
	before := s.snapshot().Text()
	if before == "" {
		t.Fatal("前置條件：su3 應組出字")
	}
	if snap := key(s, "="); !snap.Handled || snap.Text() != before+"=" {
		t.Fatalf("組字中的 = 留在組字區：handled=%v %q", snap.Handled, snap.Text())
	}
	if snap := key(s, proto.KeyDown); snap.Candidates == nil || len(snap.Candidates.Items) < 2 || snap.Candidates.Items[1].Text != "＝" {
		t.Fatalf("組字中的 = 按 ↓ 列同組符號：%+v", snap.Candidates)
	}

	// 打到一半的英文後面的 =（a=b、x=1）照舊併進同一串。
	s = mixedSession()
	s.EmojiShortcut = "off"
	if snap := mixedType(s, "a="); !snap.Handled || snap.Text() != "a=" {
		t.Fatalf("待定英文後面的 = 留在組字區：%q", snap.Text())
	}
}
