//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// fix 失敗時什麼都不改，未打完的注音也一樣：不能先不打聲調把它收成音節（finishUntoned）才發現放不進去。
func TestFailedFixKeepsPendingZhuyin(t *testing.T) {
	for _, c := range []struct {
		name, word    string
		start, length int
	}{
		{"does not fit", "井", 0, 1},
		{"out of range", "我吃", 1, 2},
		{"length mismatch", "我吃", 0, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := coexistSession(t)
			before := symbolType(s, "ㄨㄛˇㄔ")
			got := s.send(proto.Request{Type: proto.Fix, To: c.start, Length: c.length, Word: c.word})
			if !slices.Contains(got.Notices, "沒有這個候選") {
				t.Fatalf("accepted: %+v", got)
			}
			if !slices.Equal(got.Preedit, before.Preedit) || got.Cursor != before.Cursor || fzStyled(got, proto.StylePending) != "ㄔ" || fzStyled(got, proto.StyleLocked) != "" {
				t.Fatalf("preedit changed: %+v → %+v", before.Preedit, got.Preedit)
			}
			if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我吃" {
				t.Fatalf("after the failed fix: %q", snap.Commit)
			}
		})
	}
}
