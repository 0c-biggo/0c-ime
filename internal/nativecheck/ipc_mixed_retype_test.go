//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 中英混打時，聲調前再按同類注音（聲母、介音或韻母）就覆蓋前一個，不必按 Backspace。
func TestMixedRetypeSameSlotReplacesSymbol(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"uji3", "我"},   // 介音 ㄧ→ㄨ
		{"jki3", "我"},   // 韻母 ㄜ→ㄛ
		{"fvu;3", "想"},  // ㄑ→ㄒ
		{"fvmu;3", "想"}, // 同一音節連改聲母與介音
	} {
		s := mixedSession(t)
		s.typeKeys(tc.keys)
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("%q -> %q want %q", tc.keys, snap.Commit, tc.want)
		}
	}
}

// 覆蓋不能吃掉前面的英文，也不能改變一般英文的送出結果。
func TestMixedRetypeKeepsEnglish(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"helloji3", "hello我"},
		{"inji3", "in我"},
		{"script", "script"},
		{"DDR5", "DDR5"},
	} {
		s := mixedSession(t)
		s.typeKeys(tc.keys)
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("%q -> %q want %q", tc.keys, snap.Commit, tc.want)
		}
	}
}
