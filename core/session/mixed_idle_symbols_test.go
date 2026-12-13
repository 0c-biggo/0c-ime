package session

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// mixedIdleSymbols 是標準排列下不是注音鍵、不是標點、也不是字母的可見 ASCII：混打關著時沒在組字就交還應用程式。
const mixedIdleSymbols = "#$%*+=@|"

// #408 續：= 交還之後，Google 試算表接著按 + 再點儲存格還是帶不出參照——混打把沒在組字的 + 收進待定按鍵、留在組字區。
// 沒在組字時，這些符號跟混打關著時一樣交還應用程式（+ * % 是公式的運算子；@ # 是聊天、GitHub 的提及與標籤，
// 交還才會立刻跳出應用程式自己的清單）。Shift＋字母照舊收進待定按鍵（Google、API 要整串判斷）。
func TestMixedIdleSymbolsGoBackToTheApp(t *testing.T) {
	for _, emoji := range []string{"off", "equals"} {
		for _, k := range mixedIdleSymbols {
			if k == '=' && emoji == "equals" {
				continue // = 開 Emoji 選單
			}
			s := mixedSession()
			s.EmojiShortcut = emoji
			if snap := key(s, string(k)); snap.Handled || snap.Text() != "" || s.Composing() {
				t.Errorf("emoji=%s：混打沒在組字的 %q 應交還應用程式：handled=%v 組字=%q", emoji, k, snap.Handled, snap.Text())
			}
		}
	}
	// 試算表：= 點 A2（外殼沒送鍵）＋ 點 B2 * 點 C2，每一個運算子都在同一鍵交還。
	s := mixedSession()
	s.EmojiShortcut = "off"
	for _, k := range []string{"=", "+", "*", "%", "+"} {
		if snap := key(s, k); snap.Handled || s.Composing() {
			t.Fatalf("試算表公式的 %q 應交還應用程式：%+v", k, snap)
		}
	}
	// Shift＋字母照舊是待定按鍵。
	if snap := key(s, "A"); !snap.Handled || snap.Text() != "A" {
		t.Fatalf("沒在組字的 Shift＋字母照舊收進待定按鍵：%+v", snap)
	}
	// 預設設定（Emoji 選單開著）用 == 打出 = 之後，+ 也交還。
	s = mixedSession()
	key(s, "=")
	if snap := key(s, "="); snap.Commit != "=" || s.Composing() {
		t.Fatalf("前置條件：== 送出 =：%+v", snap)
	}
	if snap := key(s, "+"); snap.Handled || s.Composing() {
		t.Fatalf("== 之後的 + 應交還應用程式：%+v", snap)
	}
}

// IdleKeys 在混打時只比混打關著時多 Shift＋字母；兩種 Emoji 設定都一樣。全形時這些符號照舊由引擎打成全形。
func TestMixedIdleKeysOnlyAddCapitalLetters(t *testing.T) {
	for _, emoji := range []string{"off", "equals"} {
		var want strings.Builder
		plain := IdleKeys(layout.Standard, false, emoji)
		for r := rune(0x21); r <= 0x7e; r++ {
			if strings.ContainsRune(plain, r) || r >= 'A' && r <= 'Z' {
				want.WriteRune(r)
			}
		}
		if got := IdleKeys(layout.Standard, true, emoji); got != want.String() {
			t.Errorf("emoji=%s：混打的 IdleKeys %q，要 %q", emoji, got, want.String())
		}
		full := FullWidthIdleKeys(layout.Standard, true, emoji)
		for _, k := range mixedIdleSymbols {
			if !strings.ContainsRune(full, k) {
				t.Errorf("emoji=%s：全形時 %q 照舊由引擎處理", emoji, k)
			}
		}
	}
}

// 組字中（前面有字、打到一半的英數）的這些符號照舊併進待定按鍵，跟前後整串判斷，↓ 列同組符號（#406）。
func TestMixedSymbolsInsideACompositionStay(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ji3+886", "我+886"}, {"ji3@user", "我@user"}, {"ji3#1", "我#1"}, {"ji3$100", "我$100"},
		{"C++", "C++"}, {"a|b", "a|b"}, {"50%", "50%"}, {"2*3", "2*3"},
	} {
		s := mixedSession()
		s.EmojiShortcut = "off"
		mixedType(s, tc.keys)
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 提交 %q，要 %q", tc.keys, got, tc.want)
		}
	}
	s := mixedSession()
	s.EmojiShortcut = "off"
	typeSyl(s, "ㄨㄛˇ")
	key(s, "+")
	key(s, proto.KeyDown)
	if got := candidateTexts(s); len(got) < 3 || got[0] != "+" || got[2] != "±" {
		t.Fatalf("組字中的 + 按 ↓ 照舊列同組符號：%q", got)
	}
}

// 交還的符號後面接著打的英數照常判斷：數字照字面、英文照英文、注音照注音。
func TestMixedTextAfterAnIdleSymbol(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"+886912345678", "+886912345678"}, {"@user", "@user"}, {"#1", "#1"}, {"$100", "$100"},
		{"*ji3", "*我"}, {"+ ji3", "+ 我"},
	} {
		s := mixedSession()
		s.EmojiShortcut = "off"
		var doc strings.Builder
		for _, r := range tc.keys {
			snap := key(s, string(r))
			doc.WriteString(snap.Commit)
			if !snap.Handled {
				doc.WriteRune(r)
			}
		}
		doc.WriteString(key(s, proto.KeyEnter).Commit)
		if doc.String() != tc.want {
			t.Errorf("%q 得到 %q，要 %q", tc.keys, doc.String(), tc.want)
		}
	}
}
