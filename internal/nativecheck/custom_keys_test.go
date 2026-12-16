//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/session"
)

func (r *replay) markSession(flags int) *session.Session {
	s := session.New(r.m)
	r.vocabKeys = true
	s.Preview02 = true
	s.ZhuyinErrorHint = true
	s.Toneless = flags&4 != 0
	s.MixedInput = flags&2 != 0
	s.EnglishAutocomplete = flags&1 != 0
	if flags&3 != 0 {
		s.English = ranked(r.t)
		r.dictionary(s.English.Encode(), true)
	}
	r.add(fmt.Sprintf("s\t0\t%d", 131072+flags), "0")
	return s
}

func TestCustomMarkPack(t *testing.T) {
	r, _ := packReplay(t)
	s := r.markSession(0)
	r.keys(s, standardKeys("ㄋㄧˇ ㄏㄠˇ"), "ShiftLeft", "ShiftLeft", "Enter", "Enter")
	if !r.m.IsVocab("你好") {
		t.Fatal("完整詞庫沒有設為優先")
	}
	r.saveCustom()
	r.save()
	r.keys(s, standardKeys("ㄋㄧˇ ㄏㄠˇ"), "Down", "ShiftDelete", "Escape", "Enter")
	r.saveCustom()
	r.save()
	r.run()
}
