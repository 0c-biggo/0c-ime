package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

func leftSpaceSession(on bool) *Session {
	s := spaceSession(on)
	s.CJKLeftSpace = true
	return s
}

// 開關關著（預設）時跟以前一樣：自動加空格開著也只看同一次送出的字。
func TestLeftSpaceOffByDefault(t *testing.T) {
	s := spaceSession(true)
	s.CJKDigitSpace = true
	mixedType(s, "hello")
	key(s, proto.KeyEnter)
	mixedType(s, "su3")
	if got := key(s, proto.KeyEnter).Commit; got != "你" {
		t.Fatalf("開關關著：送出 %q", got)
	}
}

// 先送出英文（中英混打按 Enter），接著打的中文前面自動補空格，不必自己先按空白。
func TestLeftSpaceAfterCommittedEnglish(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := leftSpaceSession(on)
		mixedType(s, "hello")
		if got := key(s, proto.KeyEnter).Commit; got != "hello" {
			t.Fatalf("開關 %v：送出 %q", on, got)
		}
		mixedType(s, "su3")
		want := map[bool]string{false: "你", true: " 你"}[on]
		if got := key(s, proto.KeyEnter).Commit; got != want {
			t.Errorf("開關 %v：送出 %q，要 %q", on, got, want)
		}
	}
}

// 英文模式交還應用程式的按鍵：最後一個是字母、數字、符號時補，是空白時不補；Enter、方向鍵之後不知道游標前是什麼，不補。
func TestLeftSpaceAfterPassedKeys(t *testing.T) {
	for _, tc := range []struct {
		keys          []string
		latin, digits bool
		want          string
	}{
		{[]string{"a"}, true, false, " 我"},
		{[]string{"a"}, false, false, "我"},
		{[]string{"3"}, true, false, "我"},
		{[]string{"3"}, true, true, " 我"},
		{[]string{"KP3"}, true, true, " 我"},
		{[]string{"%"}, true, true, " 我"},
		{[]string{")"}, true, true, " 我"},
		{[]string{"("}, true, true, "我"},
		{[]string{","}, true, true, "我"},
		{[]string{"."}, true, true, "我"},
		{[]string{"a", " "}, true, true, "我"},
		{[]string{"a", proto.KeyEnter}, true, true, "我"},
		{[]string{"a", proto.KeyLeft}, true, true, "我"},
		{[]string{"a", proto.KeyBackspace}, true, true, "我"},
	} {
		s := newSession()
		s.CJKLeftSpace = true
		s.CJKLatinSpace, s.CJKDigitSpace = tc.latin, tc.digits
		s.Handle(toEnglish)
		for _, k := range tc.keys {
			if snap := key(s, k); snap.Handled {
				t.Fatalf("%q：英文模式沒在組字時應交還應用程式", k)
			}
		}
		s.Handle(toEnglish)
		typeSyl(s, "ㄨㄛˇ")
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q latin=%v digits=%v：送出 %q，要 %q", tc.keys, tc.latin, tc.digits, got, tc.want)
		}
	}
}

// 只看這次送出的第一個字：不是漢字（全形標點、英文）不補；送出漢字之後再打中文也不補。
func TestLeftSpaceOnlyBeforeHan(t *testing.T) {
	s := leftSpaceSession(true)
	mixedType(s, "hello")
	key(s, proto.KeyEnter)
	key(s, proto.KeyCtrlComma)
	if got := key(s, proto.KeyEnter).Commit; got != "，" {
		t.Fatalf("全形標點：%q", got)
	}
	mixedType(s, "su3")
	if got := key(s, proto.KeyEnter).Commit; got != "你" {
		t.Fatalf("前面是全形標點：%q", got)
	}
	mixedType(s, "su3")
	if got := key(s, proto.KeyEnter).Commit; got != "你" {
		t.Fatalf("前面是漢字：%q", got)
	}
}

// 游標可能移走時清掉：外殼放棄組字（reset／點滑鼠）、結束組字（失焦）、切到英文模式、私人欄位、外殼讀到前一個字不是數字。
func TestLeftSpaceForgetsWhenTheCaretMayHaveMoved(t *testing.T) {
	for name, between := range map[string][]proto.Request{
		"cancel":  {{Type: proto.Cancel}},
		"commit":  {{Type: proto.Commit}},
		"english": {toEnglish, toEnglish},
		"private": {{Type: proto.Key, Key: proto.KeyLeft, Private: true}},
	} {
		s := leftSpaceSession(true)
		mixedType(s, "hello")
		key(s, proto.KeyEnter)
		for _, r := range between {
			s.Handle(r)
		}
		mixedType(s, "su3")
		if got := key(s, proto.KeyEnter).Commit; got != "你" {
			t.Errorf("%s 之後：送出 %q", name, got)
		}
	}
	no, yes := false, true
	for _, tc := range []struct {
		digit *bool
		want  string
	}{{&yes, " 我"}, {&no, "我"}, {nil, " 我"}} {
		s := newSession()
		s.CJKLeftSpace = true
		s.CJKLatinSpace, s.CJKDigitSpace = true, true
		s.Handle(toEnglish)
		key(s, "3")
		s.Handle(toEnglish)
		ks := []string{"j", "i", "3"} // ㄨㄛˇ
		s.Handle(proto.Request{Type: proto.Key, Key: ks[0], DigitBefore: tc.digit})
		for _, k := range ks[1:] {
			key(s, k)
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("digit_before=%v：送出 %q，要 %q", tc.digit, got, tc.want)
		}
	}
	// 私人欄位不補，前面送出的也不記。
	s := newSession()
	s.CJKLeftSpace = true
	s.CJKLatinSpace = true
	s.Handle(toEnglish)
	key(s, "a")
	s.Handle(toEnglish)
	for _, k := range []string{"j", "i", "3", proto.KeyEnter} {
		if snap := s.Handle(proto.Request{Type: proto.Key, Key: k, Private: true}); k == proto.KeyEnter && snap.Commit != "我" {
			t.Fatalf("私人欄位：%q", snap.Commit)
		}
	}
}
