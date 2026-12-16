//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func englishBoundaryData(t *testing.T) string {
	t.Helper()
	lex, sys, words := sessiontest.EnglishBoundary()
	return mixedData(t, lex, sys, words)
}

// #119：英文後面不打空白直接接注音。「英文字＋s」也是英文字時，s（ㄋ）不能被英文吃掉；
// 不在字典裡的英文（ok、gmail、iphone）後面接明確的聲調也要切開。
func TestMixedEnglishThenZhuyinWithoutSpace(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"hellosu3cl3", "hello你好"}, // 不是 hellos以好
		{"testsu3", "test你"},       // 不是 tests以
		{"okji3", "ok我"},
		{"gmailsu3cl3", "gmail你好"},
		{"iphoneji3", "iphone我"},
		{"iPhoneji3", "iPhone我"},
		{"OKji3", "OK我"},
		{"ok2k7", "ok的"},
		{"okcjo4", "ok會"},          // 不是 okc為：會、為差不多常用，取較長的音節
		{"netflixu.3", "netflix有"}, // 不是 netfli柳
		// 原本就對的不變
		{"helloji3", "hello我"}, {"LINEji3", "LINE我"}, {"zoomji3", "zoom我"}, {"hello su3cl3", "hello 你好"},
		{"hellosu3", "hello你"},
		// 短的音節常用得多時，英文照舊保留結尾的字母：tests有、apps要，不是 test紐、app尿
		{"testsu.3", "tests有"}, {"appsul4", "apps要"},
		// 其他字母要中文明顯常用得多才讓：user應 不是 use競（r 是 ㄐ）
		{"useru/4", "user應"},
		// 英文字＋數字鍵：2 是 ㄉ，的 遠比 呃 常用（原本是 api2呃）
		{"api2k7", "api的"},
	} {
		s := openMixed(t, englishBoundaryData)
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// #119：英文、網址、識別字、型號與帳號照舊原樣，不被切成中文。不在字典裡的前段只在明確的聲調鍵
// （3 4 6 7）、後段至少兩個照順序打的注音鍵、而且組成常用字時才切；接空白的未知英文一律是英文。
func TestMixedUnknownEnglishStaysLiteral(t *testing.T) {
	for _, keys := range []string{
		"hello world ", "user_name ", "someNewName ", "okji ", "gmailsu ",
		"kevin87",            // ㄙㄚ˙ 只有罕用字
		"nina87", "lisa0304", // 聲調前一鍵是數字：帳號、生日，不是 nin嗎、lis滿
		"facebookg4",                        // kg 是 ㄜㄕ，順序顛倒：不是 faceboo社
		"hello4", "zoom3", "step3", "page3", // 完整英文字接數字：不是 hell欸、zoo與、st艮
		"test4", "win7", "mp3", "ps4", "gpt4", "h264", "abc3", "user4",
		"example.com/ji3", "https://example.com/su3",
	} {
		s := openMixed(t, englishBoundaryData)
		s.typeKeys(keys)
		if got := s.key(proto.KeyEnter).Commit; got != keys {
			t.Errorf("%q 不能切成中文：%q", keys, got)
		}
	}
}

// 打錯一鍵的注音（qji3 是 ㄆㄨㄛˇ、ju3 是 ㄨㄧˇ，組不成音節）照字面留下，後面的注音照常組成中文；
// 不再一路併成同一串，直到空白才整串變成英文字母（qji3su3cl3 不是整串照字面）。
func TestMixedTypoDoesNotSwallowFollowingZhuyin(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"qji3su3cl3", "qji3你好"},
		{"ju3su3cl3", "ju3你好"},
		{"qji3su3", "qji3你"},
		// 句首機率低、但不是罕用字的音節也切開（個人用字可能讓們、門的句首機率掉到 5e-5）
		{"qji3ap7su3", "qji3們你"},
		// 照舊：英文字或帳號後的數字不是打錯的注音
		{"hello4", "hello4"}, {"lisa0304", "lisa0304"}, {"kevin87", "kevin87"},
		// 只有數字與標點的前段是數字寫法，不切（-3 爾、.3 偶）
		{"1-4-3", "1-4-3"}, {"2025.3.31", "2025.3.31"}, {"2.7-3.1", "2.7-3.1"}, {"1-2-3-4-5-6", "1-2-3-4-5-6"},
		// 打錯那段後面的音節以數字鍵結尾（ㄊㄧㄢ 的 0、ㄏㄨㄢ 的 0）也切開；後段要有字母
		{"qji3wu0 ", "qji3天"}, {"qji3cj04", "qji3換"}, {"qji3cj04su3cl3", "qji3換你好"},
		// 型號、版本後面的單一字母接空白照字面（0.2.4 的行為）；單一聲母照樣切（ㄗ 資）
		{"qji3y ", "qji3資"},
		{"gpt4o ", "gpt4o "}, {"ps4u ", "ps4u "}, {"mp3u ", "mp3u "}, {"win7u ", "win7u "}, {"a4u ", "a4u "},
	} {
		s := openMixed(t, englishBoundaryData)
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}
