package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func TestOnePhoneticSymbolEdit(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"ㄋㄧㄢˊ", "ㄧㄢˊ", true}, {"ㄧㄢˊ", "ㄋㄧㄢˊ", true},
		{"ㄐㄧㄣˋ", "ㄐㄧㄥˋ", true}, {"ㄧㄢˊ", "ㄧㄢˇ", false},
		{"ㄋㄧㄢˊ", "ㄧㄣˊ", false}, {"ㄧㄢˊ", "ㄧㄢˊ", false},
	} {
		if got := oneSymbolApart(zhuyin.Syllable(tc.a), zhuyin.Syllable(tc.b)); got != tc.want {
			t.Errorf("%s → %s: %v", tc.a, tc.b, got)
		}
	}
}
