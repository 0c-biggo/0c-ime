//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestPaletteDoesNotCaptureMixedURLsOrLearnKaomojiWords(t *testing.T) {
	s := paletteSession(t, ipcMixedInput)
	text := "https://example.test/?a=b"
	for _, r := range text {
		if snap := s.key(string(r)); snap.Candidates != nil {
			t.Fatalf("URL opened palette at %q", r)
		}
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != text {
		t.Fatalf("URL=%q", snap.Commit)
	}
	s.reading("ㄨㄛˇ")
	s.key("=")
	s.key(proto.KeyTab)
	s.key("1")
	if snap := s.key("="); snap.Candidates == nil || snap.Candidates.Kind != "kaomoji" {
		t.Fatal("kaomoji insertion prevented opening another palette（= 開在上次選用的顏文字分頁，#124）")
	}
	s.key(proto.KeyEscape)
	if snap := s.key(proto.KeyEnter); snap.Commit != "我(^_^)" || len(symbolStore(s).English) != 0 {
		t.Fatalf("face/English pollution: %+v", snap)
	}
	for _, word := range []string{"(^_^)", "T_T", "_"} {
		if symbolStore(s).Uni[word] != 0 {
			t.Fatal("face learned as text")
		}
	}
}

func TestPalettePreservesPendingAndGridNavigation(t *testing.T) {
	s := paletteSession(t, 0)
	s.key("r") // unfinished ㄐ
	before := s.last
	s.key("=")
	s.key(proto.KeyDown)
	if got := s.last.Candidates.Highlight; got != 5 {
		t.Fatalf("down highlight=%d", got)
	}
	s.key(proto.KeyRight)
	if got := s.last.Candidates.Highlight; got != 6 {
		t.Fatalf("right highlight=%d", got)
	}
	s.key(proto.KeyEscape)
	if got := s.last; got.Text() != before.Text() || got.Cursor != before.Cursor {
		t.Fatalf("cancel changed pending: %+v", got)
	}
	s.key("u")
	s.key("3") // ㄐㄧˇ not in fixture; preserve visible input nonetheless
	s.key("=")
	snap := s.key("1")
	if snap.Commit != "" || snap.Text() == "😀" {
		t.Fatalf("selection replaced composition: %+v", snap)
	}
}

func TestKaomojiUndoAndPrivateOrder(t *testing.T) {
	s := paletteSession(t, 0)
	s.reading("ㄨㄛˇ")
	s.key("=")
	s.key(proto.KeyTab)
	if snap := s.key("1"); snap.Text() != "我(^_^)" || snap.Candidates != nil {
		t.Fatalf("kaomoji: %+v", snap)
	}
	if snap := s.key(proto.KeyBackspace); snap.Text() != "我" {
		t.Fatalf("undo=%q", snap.Text())
	}
	s.key("=") // 上次選的是顏文字：直接開在顏文字分頁（#124）
	s.key("1")
	s.key(proto.KeyLeft)
	if snap := s.key(proto.KeyBackspace); snap.Text() != "我(^_)" {
		t.Fatalf("edited face=%q", snap.Text())
	}

	for _, private := range []bool{false, true} {
		x := paletteSession(t, 0)
		if !private {
			x.send(proto.Request{Type: proto.Pause, On: true})
		}
		x.send(proto.Request{Type: proto.Key, Key: "=", Private: private})
		snap := x.send(proto.Request{Type: proto.Key, Key: "1", Private: private})
		if len(symbolStore(x).EmojiRecent) != 0 || snap.PersonalChanged {
			t.Fatal("protected selection recorded")
		}
	}
}
