//go:build nativecheck && !nativegolden

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/session"
	"github.com/0c-biggo/0c-ime/internal/simplified"
)

const simplifiedFlag = 1 << 30

func (r *replay) simplified(flags int) *session.Session {
	s := r.spacing(flags | simplifiedFlag)
	conv, err := simplified.TW2S()
	if err != nil {
		r.t.Fatal(err)
	}
	s.Simplified = conv
	return s
}

func TestSimplifiedPack(t *testing.T) {
	r, _ := packReplay(t)
	for _, flags := range []int{0, 4} {
		s := r.simplified(flags)
		for _, y := range []string{"ㄐㄧˋ ㄏㄨㄚˋ", "ㄊㄨˇ ㄓㄨˋ", "ㄒㄧㄢˇ ㄓㄨˋ", "ㄑㄧㄢˊ ㄢ", "ㄍㄢ ㄐㄧㄥˋ", "ㄇㄧㄥˊ ㄌㄧㄠˇ", "ㄒㄧㄚˋ ㄔㄣˊ", "ㄌㄧㄠˋ ㄨㄤˋ", "ㄊㄞˊ ㄨㄢ ㄉㄚˋ ㄒㄩㄝˊ"} {
			keys := standardKeys(y)
			if flags != 0 {
				keys = strings.NewReplacer("3", "", "4", "", "6", "", "7", "", " ", "").Replace(keys)
			}
			r.keys(s, keys, "Enter")
		}
		r.save()
	}
	r.run()
}
