package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func mixedLayoutSession(l layout.Layout) *Session {
	lex, sys, words := sessiontest.EnglishBoundary()
	s := New(personal.NewModel(lex, sys))
	s.MixedInput = true
	s.English = english.New(words)
	s.SetLayout(l)
	return s
}

// #158：中英混打的判斷以注音字符為準，不對應鍵位表，倚天 41 鍵也能用。
// 聲調在 1 2 3 4（輕聲、二、三、四聲），= 是 ㄦ、' 是 ㄘ、. , 是聲母 ㄔ ㄓ，5 6 不是注音鍵。
func TestETenMixedInput(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ne3hz3", "你好"}, // ㄋㄧˇ ㄏㄠˇ
		{"/4", "是"},      // ㄕˋ，不是 /4
		{"dr1", "的"},     // ㄉㄜ˙，輕聲在 1
		{"ma1", "嗎"},
		{"=4", "二"}, // ㄦˋ
		{"hello ", "hello "},
		{"hello world ", "hello world "},
		{"hellone3", "hello你"},
		{"hello/4", "hello是"},
		{"hello ne3hz3", "hello 你好"},
		{"testne3", "test你"},
		{"okne3", "ok你"},
		{"win10 ", "win10 "},
		{"mp3", "mp3"},
		{"ps4", "ps4"},
		{"2026 ", "2026 "},
		{"3.5 ", "3.5 "},
		{". ", ". "}, // . 是 ㄔ，單獨接空白照標點
		{", ", ", "},
		{"56 ", "56 "},
		{"hello. ", "hello. "},
		{"kevin87", "kevin87"},
	} {
		s := mixedLayoutSession(layout.ETen)
		for _, k := range tc.keys {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("倚天 %q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// #170 後續（維護者以正式詞庫測出）：倚天的聲母／韻母落在標點與數字鍵上，
// 標點聲母一聲（. ㄔ、; ㄗ）、數字韻母接標點聲母（,83 展）、英數詞聲調在中間（x264）都要照位置判斷。
func TestETenMixedPunctInitialAndAlnum(t *testing.T) {
	lex, sys := sessiontest.ETenMixed()
	for _, tc := range []struct{ keys, want string }{
		{". f84", "吃飯"},        // . 是 ㄔ，一聲接空白組字，不是「. 范」
		{"; lez4", "資料"},       // ; 是 ㄗ，不是「; 廖」
		{"d0384,83/4", "檔案展示"}, // ,83 是 ㄓㄢˇ 展，不是千分位把案改回 84
		{"x264", "x264"},       // x2 先組成無，整串是英數詞就改回原按鍵
		{"x265", "x265"},
		{"x264 ", "x264 "},
		{"x2", "無"},            // 單獨打照舊是字
		{". ", "吃"},            // 標點聲母一聲，入格看注音身分不看詞頻
		{", ", "之"},            //
		{"; ", "資"},            //
		{"/ ", "詩"},            // ㄕ 一聲，詞頻再低也是聲母
		{"' ", "疵"},            // ㄘ 一聲同理
		{", e ", "之一"},         // ㄓ 加空白是一聲的之，後文權重決定之一
		{", e4", "之意"},         // 同一個 ㄓ，後文決定之意
		{"hello. ", "hello. "}, // 緊接英文字的句點照舊是標點
		{"04,10", "04,10"},     // ,1 組不成音節，數字寫法照舊
	} {
		s := New(personal.NewModel(lex, sys))
		s.MixedInput = true
		s.English = english.New([]english.Word{{Text: "hello", Weight: 65}})
		s.SetLayout(layout.ETen)
		for _, k := range tc.keys {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("倚天 %q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// 大千混打不回歸：聲調在 3 4 6 7，同一批判斷照舊。
func TestStandardMixedInputUnchanged(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"su3cl3", "你好"},
		{"g4", "是"},
		{"2k7", "的"},
		{"hello ", "hello "},
		{"hellosu3", "hello你"},
		{"win10 ", "win10 "},
		{"mp3", "mp3"},
		{"2026 ", "2026 "},
	} {
		s := mixedLayoutSession(layout.Standard)
		for _, k := range tc.keys {
			key(s, string(k))
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("標準 %q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}
