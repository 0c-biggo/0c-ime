//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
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

// #249：網址協定和郵件帳號恰好是已知英文字時，網域裡的數字仍是原文。
// 倚天可將 /a2 整個讀成「啥」，連第二個斜線都必須保留。
func TestMixedDomainKeepsToneKeys(t *testing.T) {
	lex, sys, words := sessiontest.EnglishBoundary()
	words = append(words, english.Word{Text: "https", Weight: 65}, english.Word{Text: "foo", Weight: 65})
	lex.Add(lexicon.Entry{Surface: "啥", Reading: zhuyin.ParseReading("ㄕㄚˊ"), PRW: 1})
	sys.SetUni("啥", 1e-3)
	data := mixedData(t, lex, sys, words)
	for _, tc := range []struct {
		layout     int
		keys, want string
	}{
		{0, "https://m3.io", "https://m3.io"},
		{0, "foo@su3.com", "foo@su3.com"},
		{0, "foo@m3.com su3", "foo@m3.com 你"},
		{0, "https://su3.io/path", "https://su3.io/path"},
		{0, "hello,su3", "hello,你"},
		{0, "https:/su3", "https:/你"}, // 少一條斜線，沒有明確的網址前綴
		{0, "foo@,su3", "foo@,你"},     // 半形逗號後可以繼續打中文
		{0, "ji3@su3", "我@你"},
		{ipcEtenLayout, "https://a2.io", "https://a2.io"},
		{ipcEtenLayout, "https://ne3.io ne3", "https://ne3.io 你"},
		{ipcEtenLayout, "foo@ne3.com", "foo@ne3.com"},
	} {
		s := mixedDataBox(t, data, ipcMixedInput|tc.layout, false, "")
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 送出 %q，要 %q", tc.keys, got, tc.want)
		}
	}
}

func TestMixedDomainEditAndSelect(t *testing.T) {
	s := openMixed(t, englishBoundaryData)
	if got := s.typeKeys("hello@su3").Text(); got != "hello@su3" {
		t.Fatalf("網域在按下聲調鍵時已改成 %q", got)
	}
	if got := s.key(proto.KeyBackspace).Text(); got != "hello@su" {
		t.Fatalf("退格後 %q", got)
	}
	s.key("3")
	if items := itemTexts(s.key(proto.KeyDown)); len(items) < 2 || items[0] != "hello@su3" || items[1] != "hello@你" {
		t.Fatalf("應能手選中文：%q", items)
	}
	s.key("2")
	if got := s.key(proto.KeyEnter).Commit; got != "hello@你" {
		t.Errorf("手選後 %q", got)
	}
	s.typeKeys("hello@")
	s.key(proto.KeyBackspace)
	s.typeKeys("su3")
	if got := s.key(proto.KeyEnter).Commit; got != "hello你" {
		t.Errorf("刪除 @ 後應恢復英文接注音，得到 %q", got)
	}
}

// #249：移動游標或選回原按鍵後，協定與帳號已落在組字區裡，仍是同一個網址或電子郵件。
func TestMixedDomainAfterEdit(t *testing.T) {
	checkMixedDomainAfterEdit(t, englishBoundaryData(t))
}

func TestMixedDomainPack(t *testing.T) {
	data := os.Getenv("ZC_NATIVE_DATA")
	if data == "" {
		t.Skip("未指定完整資料包")
	}
	checkMixedDomainAfterEdit(t, data)
}

func checkMixedDomainAfterEdit(t *testing.T, data string) {
	t.Helper()
	standard := mixedDataBox(t, data, ipcMixedInput, false, "")
	eten := mixedDataBox(t, data, ipcMixedInput|ipcEtenLayout, false, "")
	for _, tc := range []struct {
		s                 *sessionBox
		left, right, want string
	}{
		{standard, "hello@", "su3.com", "hello@su3.com"},
		{standard, "hello@", "su", "hello@su"},
		{standard, "hello@", ",su3", "hello@,你"},
		{standard, "https://", "su3.io", "https://su3.io"},
		{standard, "https:/", "/su3.io", "https://su3.io"},
		{standard, "link(https://", "ji3.io)", "link(https://ji3.io)"},
		{standard, "link[https:/", "/su3.io]", "link[https://su3.io]"},
		{standard, "link(foo+bar@", "su3.io)", "link(foo+bar@su3.io)"},
		{standard, "hello@,", "su3", "hello@,你"},
		{standard, "hello@abc.", "su3.io su3", "hello@abc.su3.io 你"},
		{standard, "hello@abc.com ", "su3", "hello@abc.com 你"},
		{standard, "ji3@", "su3", "我@你"},
		{eten, "hello@", "ne3.io", "hello@ne3.io"},
	} {
		s := tc.s
		s.typeKeys(tc.left)
		s.press(proto.KeyLeft, proto.KeyRight)
		s.typeKeys(tc.right)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q ← → %q 送出 %q，要 %q", tc.left, tc.right, got, tc.want)
		}
	}
	s := standard
	// 網域中的數字逐鍵保留原文，也不提示空白鍵可完成的注音。
	for _, tail := range []string{"0.io", "1.com", "20.org", "8.io"} {
		s.typeKeys("hello@")
		s.press(proto.KeyLeft, proto.KeyRight)
		for i, k := range tail {
			snap := s.key(string(k))
			if snap.ReadingHint != nil || snap.Text() != "hello@"+tail[:i+1] {
				t.Errorf("網域 %q 顯示 %q，讀音提示 %v", tail[:i+1], snap.Text(), snap.ReadingHint)
			}
		}
		if got := s.key(proto.KeyEnter).Commit; got != "hello@"+tail {
			t.Errorf("網域 %q 送出 %q", tail, got)
		}
	}
	if got := s.press("m", "3", proto.KeyDown, "2").Text(); got != "m3" {
		t.Fatalf("選回原按鍵得到 %q", got)
	}
	s.typeKeys("@su3.com")
	if got := s.key(proto.KeyEnter).Commit; got != "m3@su3.com" {
		t.Errorf("選回原按鍵後送出 %q", got)
	}
	long := "https://" + strings.Repeat("a", 55) + ".su3.com"
	s.typeKeys(long)
	if got := s.key(proto.KeyEnter).Commit; got != long {
		t.Errorf("跨段網域送出 %q", got)
	}
	s.typeKeys("hello@")
	s.press(proto.KeyLeft, proto.KeyRight)
	if got := s.typeKeys("su").Text(); got != "hello@su" {
		t.Errorf("移動游標後網域顯示 %q", got)
	}
	if got := s.press("3", proto.KeyDown, "2", proto.KeyEnter).Commit; got != "hello@你" {
		t.Errorf("移動游標後手選中文送出 %q", got)
	}
}
