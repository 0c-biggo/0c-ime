//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/session"
)

func typingSession(r *replay, tones bool, selectPairs, autoPairs int) *session.Session {
	s := session.New(r.m)
	s.Toneless = tones
	s.ZhuyinErrorHint = true
	for _, p := range fuzzy.Pairs() {
		if autoPairs&(1<<p) != 0 {
			s.Fuzzy = s.Fuzzy.With(p, fuzzy.Auto)
		} else if selectPairs&(1<<p) != 0 {
			s.Fuzzy = s.Fuzzy.With(p, fuzzy.Select)
		}
	}
	r.add(fmt.Sprintf("s\t0\t%d", 4*btoi(tones)+16*selectPairs+256*autoPairs), "0")
	return s
}

func TestTypingPack(t *testing.T) {
	r, _ := packReplay(t)
	s := typingSession(r, true, 0, 15)
	for _, k := range []string{
		"sucl", "cjou", "vu0y9", "jiap", "su3cl", "su cl", "vu'0", "hz0", "gj/4", "h z04", "up ", "y n4", "g4ru4", "j;3tj/", "5j/8", "sucl>sucl",
		"vu 0", "ji3su3cl3", "5j/1u", "xu0", "aupe", "gj/4vu04", "zu4g4", "ji3h z04", "up el", "vu0y94", "suclsucl",
		"y9v", "5j/6y9", "g4g4", "u4u4", "su3cjo4", "cjou4", "uo", "a8a8", "g6ru0", "tj/5j/", "y9n4", "n4y9", "cjovup", "cjo4u4",
	} {
		r.keys(s, "="+k, "Enter")
		r.save()
	}
	for _, k := range []string{"su", "cl", "cj", "h6", "h ", "y ", "up ", "sucl", "cjou"} {
		r.keys(s, "="+k, "Down", "PageDown", "PageUp", "2", "Enter")
		r.save()
	}
	r.run()
}

// #382 同一次單打聲母，預覽、開啟選單和送出都以正式詞庫對照。
func TestLoneInitialPack(t *testing.T) {
	r, _ := packReplay(t)
	x := spatialSession(r, session.SpatialOptions{}, true, false)
	for _, ch := range "ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄐㄑㄒㄓㄔㄕㄖㄗㄘㄙㄧㄨㄩㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥㄦ" {
		x.typeTouch(string(ch), "preview", "Down", "2", "commit")
	}
	r.run()
}

// #380 比對單打的組字、補全、候選及提交，包含強勢詞頭與混打應保留的字。
func TestTonedPrefixPack(t *testing.T) {
	r, dict := packReplay(t)
	s := typingSession(r, false, 0, 0)
	for _, reading := range []string{
		"ㄅㄧㄢ", "ㄅㄧㄥˇ", "ㄆㄧㄝ", "ㄇㄧㄢˊ", "ㄌㄩㄢˊ", "ㄎㄨㄤˋ", "ㄏㄠˊ", "ㄐㄧㄚ", "ㄑㄧ", "ㄒㄧ", "ㄗㄨㄥ",
		"ㄉㄧˋ", "ㄓㄤˇ", "ㄓㄢˋ", "ㄉㄧㄠˋ", "ㄑㄧˋ", "ㄏㄨ",
	} {
		r.keys(s, standardKeys(reading), "Down", "Escape", "Enter")
	}
	s = session.New(r.m)
	s.MixedInput, s.English = true, dict
	r.add("s\t0\t2", "0")
	for _, keys := range []string{"fu chill", "fu chu", "ru8 2", "ru8 chill"} {
		r.keys(s, "="+keys, "Enter")
	}
	r.run()
}
