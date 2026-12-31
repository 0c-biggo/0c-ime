//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func knownAlnumData(t *testing.T) string {
	t.Helper()
	lex, sys, words := sessiontest.KnownAlnum()
	return mixedData(t, lex, sys, words)
}

func checkKnownAlnum(t *testing.T, cases []struct{ keys, want string }) {
	t.Helper()
	for _, tc := range cases {
		s := openMixed(t, knownAlnumData)
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// #249 第一項（2026-11-11 負責人決定）：真的存在的英數詞接空白照字面，不切成英文字＋一聲的字（win班、java阿、i埃、gen之）。
// 接聲調鍵的 usb4 也照字面（以前是 us日）。後面接著打的注音照常是中文。
func TestMixedKnownAlnumThenSpace(t *testing.T) {
	checkKnownAlnum(t, []struct{ keys, want string }{
		{"win10 ", "win10 "}, {"Win10 ", "Win10 "}, {"WIN10 ", "WIN10 "}, {"windows10 ", "windows10 "}, {"win8 ", "win8 "},
		{"java8 ", "java8 "}, {"i9 ", "i9 "}, {"gen5 ", "gen5 "}, {"raid0 ", "raid0 "}, {"top10 ", "top10 "}, {"TOP10 ", "TOP10 "},
		{"win10 ji3", "win10 我"}, {"usb4", "usb4"}, {"usb42k7", "usb4的"},
	})
}

// #249 第一項：不是英數詞的照現在的組法（Line之、BUG之一、mini安），A5、A8 照 #249 是 A之、A阿。
func TestMixedUnknownAlnumThenSpaceKeeps(t *testing.T) {
	checkKnownAlnum(t, []struct{ keys, want string }{
		{"line5 ", "line之"}, {"Line5 ", "Line之"}, {"bug5 u ", "bug之一"}, {"mini0 ", "mini安"}, {"A8 ", "A阿"}, {"A5 ", "A之"},
		{"A5", "A5"}, {"A5 u ", "A之一"},
	})
	// 5 加空白是一聲，選回原鍵時連同分隔空白一起保留。
	s := openMixed(t, knownAlnumData)
	s.typeKeys("A5 ")
	s.key(proto.KeyDown)
	s.key("2")
	if got := s.key(proto.KeyEnter).Commit; got != "A5 " {
		t.Errorf("A5␣ 選回原按鍵後提交 %q", got)
	}
}

// #249 第二項：字母與數字混打接空白組成的一聲只有罕用字時照字面（2k␣ 不是嘚）。打到一半的畫面（ㄉㄜ）不變，2k7 照舊是的。
func TestMixedRareAlnumSpaceLiteral(t *testing.T) {
	checkKnownAlnum(t, []struct{ keys, want string }{
		{"2k ", "2k "}, {"32k ", "32k "}, {"2k7", "的"}, {"2k ji3", "2k 我"},
	})
	s := openMixed(t, knownAlnumData)
	if got := s.typeKeys("2k").Text(); got != "ㄉㄜ" {
		t.Errorf("2k 打到一半顯示 %q，要照舊是 ㄉㄜ", got)
	}
}

// #249 第三項：前段是英數詞（DDR5、Q3）、整串不是，後面的數字鍵組成常用字就從詞的後面切開，↓ 第二個是原按鍵。
func TestMixedKnownAlnumThenDigitKeys(t *testing.T) {
	checkKnownAlnum(t, []struct{ keys, want string }{
		{"DDR52. ", "DDR5都"}, {"ddr52. ", "ddr5都"}, {"Q354gl3", "Q3至少"}, {"DDR52. ji3", "DDR5都我"},
	})
	s := openMixed(t, knownAlnumData)
	s.typeKeys("DDR52. ")
	if got := itemTexts(s.key(proto.KeyDown)); len(got) < 2 || got[0] != "都" || got[1] != "2. " {
		t.Errorf("DDR52.␣ 按 ↓：%q，要第一個 都、第二個原按鍵", got)
	}
}

// #249 第三項不切的：切出的字後面再接數字是更長的型號（DDR5＋5600），詞的最後一個數字鍵連後段也組得成字（B504 站、Q187 吧），
// #241 前段沒有數字的（RX104 辦），以 1 2 5 結尾的英數詞後面接數字鍵開頭的字（SATA的、PS電、Q的）照舊。
func TestMixedKnownAlnumThenDigitKeysKeeps(t *testing.T) {
	checkKnownAlnum(t, []struct{ keys, want string }{
		{"DDR55600", "DDR55600"}, {"F12 ", "F12 "}, {"RX104", "RX辦"},
		{"M354", "M354"}, {"M454", "M454"}, {"I354", "I354"}, {"I754", "I754"}, {"MP354", "MP3至"},
		{"SATA2k7", "SATA的"}, {"PS2u04", "PS電"}, {"Q2k7", "Q的"},
	})
	for _, keys := range []string{"B504", "Q187"} {
		s := openMixed(t, knownAlnumData)
		s.typeKeys(keys)
		if got := s.key(proto.KeyEnter).Commit; got == "B5案" || got == "Q1啊" {
			t.Errorf("%q：%q，詞的最後一個數字鍵連後段也組得成字時不從詞的後面切", keys, got)
		}
	}
}
