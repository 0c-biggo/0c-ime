//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/session"
)

func TestCandidatePack(t *testing.T) {
	r, _ := packReplay(t)
	for _, before := range []bool{false, true} {
		s := session.New(r.m)
		s.CandidateBeforeCursor = before
		s.CandidateColumns = 5
		s.SelectionKeys = "1234qweras"
		r.add(fmt.Sprintf("s\t0\t0,%d,5,1234qweras", btoi(before)), "0")
		for _, seq := range [][]string{
			{standardKeys("ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ"), "Down", "Up", "Tab", "PageDown", "Left", "Up", "Home", "Enter", "Enter"},
			{standardKeys("ㄨㄛˇ ㄒㄧㄤˇ ㄔ ㄉㄡˋ ㄈㄨˇ"), "Down", "j", "k", "Up", "Down", "Tab", "Enter", "Enter"},
			{standardKeys("ㄋㄧˇ ㄏㄠˇ"), "Home", "Down", "Right", "Down", "PageDown", "PageUp", "2", "Enter"},
			{standardKeys("ㄕˋ"), "Down", "Right", "Right", "Down", "Down", "Down", "Up", "q", "Enter"},
		} {
			r.keys(s, seq...)
			r.save()
		}
	}
	r.run()
}
