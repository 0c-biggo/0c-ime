//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/session"
)

func (r *replay) pinyinSession(id int, toneless bool) *session.Session {
	s := session.New(r.m)
	s.SetLayout([]layout.Layout{layout.Pinyin, layout.Xiaohe}[id-3])
	s.Toneless = toneless
	s.ZhuyinErrorHint = true
	s.CapsLockEnglish = true
	s.MixedInput = true
	r.add(fmt.Sprintf("s\t%d\t%d", id, 2+4*btoi(toneless)), "0")
	return s
}

func TestPinyinPack(t *testing.T) {
	r, _ := packReplay(t)
	for _, toneless := range []bool{false, true} {
		s := r.pinyinSession(3, toneless)
		for _, k := range []string{"ni3hao3shi4jie4", "nihaoshijie", "zhonghuaminguo", "fangan", "xi'an", "xian", "mingzi5", "taiwan", "women", "wo3ai4ni3", "lue4", "nue4", "shuangpin", "pinyin", "zhongguoren", "tiananmen", "chang'an", "shanghaishi", "xiexie", "xuexishurufa"} {
			r.keys(s, "="+k, "Enter")
		}
		r.keys(s, "=ni3", "Down", "2", "Enter", "=nihao", "Left", "Down", "1", "Enter")
		s = r.pinyinSession(4, toneless)
		r.keys(s, "=nihcuijp", "Enter", "=ni3hc3", "Enter", "=jv4qv4xv4yv4", "Enter")
	}
	r.save()
	r.run()
}
