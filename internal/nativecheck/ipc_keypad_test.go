//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #75：數字鍵盤不是注音鍵。主鍵盤的 1 是 ㄅ，數字鍵盤的 1 一律是半形 1。
func TestKeypadIdleGoesBackToTheApp(t *testing.T) {
	s := newSession(t)
	for _, k := range []string{"KP1", "KP0", "KP8", "KP.", "KP+", "KP-", "KP*", "KP/"} {
		if snap := s.key(k); snap.Handled || snap.Text() != "" || s.composing() {
			t.Fatalf("%s 沒在組字時交還應用程式：%+v", k, snap)
		}
	}
}

func TestKeypadInsertsHalfWidthWhileComposing(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.key("KP1")
	if snap := s.key("KP."); !snap.Handled || snap.Text() != "我1." {
		t.Fatalf("組字中插在游標處：%q", snap.Text())
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "我1." {
		t.Fatalf("提交：%q", snap.Commit)
	}
}

func TestKeypadKeepsPendingZhuyinAsSymbols(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.key("j") // ㄨ 還沒打完
	if snap := s.key("KP2"); !snap.Handled || snap.Text() != "我ㄨ2" {
		t.Fatalf("未打完的注音保留成符號，數字接在後面：%q", snap.Text())
	}
}

func TestKeypadDigitsSelectCandidates(t *testing.T) {
	s := newSession(t)
	s.reading("ㄐㄧㄥˇ")
	c := s.key(proto.KeyDown).Candidates
	if c == nil || len(c.Items) < 2 || c.Items[1].Text != "井" {
		t.Fatalf("第二個候選應為井 %+v", c)
	}
	want := c.Items[1].Text
	if snap := s.key("KP2"); snap.Candidates != nil || snap.Text() != want {
		t.Fatalf("數字鍵盤 2 選第二個候選 %q：%+v", want, snap)
	}
	s.key(proto.KeyDown)
	if snap := s.key("KP+"); !snap.Handled || snap.Candidates == nil || snap.Text() != want {
		t.Fatalf("候選開啟時運算鍵吃掉、不改組字：%+v", snap)
	}
}

func TestKeypadInEnglishModeIsPlainDigit(t *testing.T) {
	s := newSession(t)
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key("KP5"); snap.Handled {
		t.Fatal("英文模式沒在組字時交還應用程式")
	}
	s.send(proto.Request{Type: proto.Toggle})
	s.reading("ㄨㄛˇ")
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key("KP5"); !snap.Handled || snap.Text() != "我5" {
		t.Fatalf("英文模式組字中插入數字：%q", snap.Text())
	}
}

func TestKeypadInMixedInputDoesNotJoinPendingKeys(t *testing.T) {
	s := mixedSession(t)
	s.reading("ㄨㄛˇ")
	if snap := s.key("KP7"); !snap.Handled || snap.Text() != "我7" {
		t.Fatalf("中英混打時數字鍵盤不當輕聲：%q", snap.Text())
	}
}
