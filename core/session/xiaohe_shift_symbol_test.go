package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestPinyinFamilyShiftSymbolHalfwidth(t *testing.T) {
	cases := []struct {
		key  string
		full string
	}{
		{`<`, "，"},
		{`>`, "。"},
		{`"`, "；"},
	}
	for _, l := range []layout.Layout{layout.Pinyin, layout.Xiaohe} {
		for _, toneless := range []bool{false, true} {
			for _, tc := range cases {
				s := newSession()
				s.SetLayout(l)
				s.Toneless = toneless
				s.ShiftSymbolHalfwidth = true

				// 沒在組字時應交還應用程式（Handled=false, Commit=""）。
				idle := key(s, tc.key)
				if idle.Handled || idle.Commit != "" || len(idle.Preedit) != 0 {
					t.Fatalf("%s toneless=%v idle %q: got %+v", l.Name(), toneless, tc.key, idle)
				}

				// 組字中插入鍵帽半形字元，按 ↓ 第二項保留原本的全形標點。
				key(s, "n")
				key(s, "i")
				if !toneless {
					key(s, "3")
				}
				key(s, tc.key)
				down := key(s, proto.KeyDown)
				var items []string
				if down.Candidates != nil {
					for _, it := range down.Candidates.Items {
						items = append(items, it.Text)
					}
				}
				if !slices.Contains(items, tc.full) {
					t.Fatalf("%s toneless=%v %q candidates=%v, want %q", l.Name(), toneless, tc.key, items, tc.full)
				}
				key(s, proto.KeyEscape)
				snap := key(s, proto.KeyEnter)
				if snap.Commit == "" || snap.Commit[len(snap.Commit)-len(tc.key):] != tc.key {
					t.Fatalf("%s toneless=%v %q commit=%q, want suffix %q", l.Name(), toneless, tc.key, snap.Commit, tc.key)
				}
			}
		}
	}
}
