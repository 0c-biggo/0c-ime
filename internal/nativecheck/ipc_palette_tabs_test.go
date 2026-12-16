//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #124：= 開在上次真的選了東西的分頁；Tab 過去看看、Esc 取消不算。Shift＋Tab 往回，頭尾相接。
func TestPaletteRemembersChosenTabOnly(t *testing.T) {
	s := paletteSession(t, 0)
	if snap := s.key("="); snap.Candidates.Kind != "emoji" || snap.Candidates.Title != "Tab → 顏文字" {
		t.Fatalf("第一次開在 Emoji：%+v", snap.Candidates)
	}
	s.key(proto.KeyTab)
	s.key(proto.KeyEscape)
	if snap := s.key("="); snap.Candidates.Kind != "emoji" {
		t.Fatalf("只是 Tab 過去看看不算：%q", snap.Candidates.Kind)
	}
	if snap := s.key(proto.KeyBackTab); snap.Candidates.Kind != "kaomoji" || snap.Candidates.Title != "Tab → Emoji" {
		t.Fatalf("Shift＋Tab 往回、兩頁循環：%+v", snap.Candidates)
	}
	if snap := s.key("1"); !snap.PersonalChanged || symbolStore(s).PaletteTab != "kaomoji" {
		t.Fatalf("選了顏文字要記住分頁並存檔：%+v %q", snap, symbolStore(s).PaletteTab)
	}
	s.key(proto.KeyEnter)
	if snap := s.key("="); snap.Candidates.Kind != "kaomoji" {
		t.Fatalf("下次開在顏文字：%q", snap.Candidates.Kind)
	}
}

// 私人欄位或暫停學習時不記住分頁，也不改表情順序。
func TestPaletteTabNotRememberedWhenPaused(t *testing.T) {
	s := paletteSession(t, 0)
	s.send(proto.Request{Type: proto.Pause, On: true})
	s.key("=")
	s.key(proto.KeyTab)
	s.key("1")
	if symbolStore(s).PaletteTab != "" || len(symbolStore(s).EmojiRecent) != 0 {
		t.Fatalf("%q %v", symbolStore(s).PaletteTab, symbolStore(s).EmojiRecent)
	}
}
