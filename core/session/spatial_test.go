package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func TestSyllableKeyEdits(t *testing.T) {
	if got := missedKey()["ㄏㄚ"]; !slices.Contains(got, "ㄏㄨㄚ") || slices.Contains(got, "ㄏㄚ") {
		t.Errorf("ㄏㄚ missed %v", got)
	}
	if got := missedKey()["ㄒㄠ"]; !slices.Equal(got, []zhuyin.Syllable{"ㄒㄧㄠ"}) {
		t.Errorf("ㄒㄠ (illegal as typed) missed %v", got)
	}
}
