//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/emoji"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestPaletteDefaultEqualsChoiceAndOptOut(t *testing.T) {
	for _, columns := range []int{1, 5} {
		for _, first := range []bool{true, false} {
			p := basicStyle()
			if columns == 5 {
				p.Behavior.CandidateLayout = "grid"
			}
			s := openStyledBox(t, sessiontest.Basic, btoi(!first)*ipcHideEquals, p)
			s.key("=")
			if got := s.send(proto.Request{Type: proto.Select, Index: emoji.ID("😂")}); got.Commit != "😂" {
				t.Fatal(got)
			}
			snap := s.key("=")
			want := "😂"
			if first {
				want = "="
			}
			if snap.Candidates == nil || snap.Candidates.Items[0].Text != want {
				t.Fatalf("first=%v columns=%d: %+v", first, columns, snap)
			}
			if first {
				if snap.Candidates.Items[0].ID != emoji.EqualsID || snap.Candidates.Items[1].Text != "😂" {
					t.Fatalf("equals displaced recent ordering or ID: %+v", snap)
				}
				if snap = s.send(proto.Request{Type: proto.Select, Index: emoji.EqualsID}); snap.Commit != "=" || snap.PersonalChanged {
					t.Fatalf("literal choice: %+v", snap)
				}
				s.key("=")
			}
			if snap = s.key("="); snap.Commit != "=" || snap.PersonalChanged || snap.Candidates != nil {
				t.Fatalf("double equals first=%v: %+v", first, snap)
			}
			if len(symbolStore(s).EmojiRecent) != 1 || symbolStore(s).EmojiRecent[0] != "😂" {
				t.Fatal("literal equals learned as recent emoji")
			}
			s.key("=")
			if snap = s.key(proto.KeyTab); snap.Candidates.Items[0].Text == "=" {
				t.Fatal("literal option belongs only in the emoji palette")
			}
			s.key(proto.KeyEscape)
			s.key("r")
			s.key("=")
			if snap = s.key("="); snap.Text() != "ㄐ=" || snap.Commit != "" || snap.PersonalChanged {
				t.Fatalf("double equals lost pending composition: %+v", snap)
			}
		}
	}
}
