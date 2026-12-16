package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// GitHub #120：單一個大寫字母後面接數字鍵開頭的注音（L的 的 2k7），以前整串照字面留下。
func TestMixedSingleCapitalThenDigitInitialReading(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"L2k7", "L的"}, {"Q2k7", "Q的"}, {"ji3L2k7", "我L的"},
		// 字母開頭的後段、已知英數後面的切法照舊。
		{"Lxk7", "L了"}, {"GTA62k7", "GTA6的"},
		// 型號、代號、罕用字與接空白的照字面。
		{"L2k", "L2k"}, {"L2k ", "L2k "}, {"F104", "F104"}, {"T184", "T184"}, {"C2d4", "C2d4"}, {"L286", "L286"},
	} {
		s := alnumTokenSession()
		mixedType(s, tc.keys)
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}
