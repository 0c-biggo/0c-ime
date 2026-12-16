//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #282：設定「標點寬度：所有符號鍵打半形」。某中英混打輸入法（Windows）預設的行為：注音模式的符號鍵不論有沒有按 Shift
// 都打鍵帽上的半形字元（Shift＋- 是 _、Shift＋, 是 <、[ 是 [），沒在組字時直接送出，組字中插進組字區、Enter 一起送出；
// 全形標點用 Ctrl＋符號。

// standardPunctKeys 是標準排列有全形標點的按鍵（standardPunct）。
var standardPunctKeys = []string{"<", ">", "?", ":", "\"", "!", "~", "[", "]", "{", "}", "'", "\\", "(", ")", "&", "^", "_"}

func TestAllSymbolsHalfwidthIdleKeysGoToTheApp(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		for _, k := range standardPunctKeys {
			flags := ipcAllHalf | ipcShiftHalf
			if mixed {
				flags |= ipcMixedInput
			}
			s := ctrlBox(t, flags)
			if snap := s.key(k); snap.Handled || snap.Commit != "" || snap.Text() != "" {
				t.Fatalf("混打=%v：沒在組字時 %q 應交還應用程式打半形：%+v", mixed, k, snap)
			}
		}
	}
}

func TestAllSymbolsHalfwidthInsideComposition(t *testing.T) {
	for _, k := range standardPunctKeys {
		s := ctrlBox(t, ipcAllHalf|ipcShiftHalf)
		s.reading("ㄨㄛˇ")
		if snap := s.key(k); !snap.Handled || snap.Commit != "" || snap.Text() != "我"+k {
			t.Fatalf("組字中 %q 應以半形留在組字區：%+v", k, snap)
		}
		if snap := s.reading("ㄒㄧㄤˇ"); snap.Text() != "我"+k+"想" {
			t.Fatalf("%q 之後應能繼續打字：%+v", k, snap)
		}
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+k+"想" {
			t.Fatalf("Enter 送出 %q：%+v", k, snap)
		}
	}
	// 游標在中間時插在游標處；未打完的注音同其他標點留成符號。
	s := ctrlBox(t, ipcAllHalf|ipcShiftHalf)
	s.reading("ㄨㄛˇ")
	s.reading("ㄒㄧㄤˇ")
	s.key(proto.KeyLeft)
	if snap := s.key("_"); snap.Text() != "我_想" || snap.Cursor.Rune != 2 {
		t.Fatalf("應插在游標處：%+v", snap)
	}
	s = ctrlBox(t, ipcAllHalf|ipcShiftHalf)
	s.reading("ㄨㄛˇ")
	s.key("v") // ㄒ
	if snap := s.key("_"); snap.Text() != "我ㄒ_" {
		t.Fatalf("未打完的注音應留成符號：%+v", snap)
	}
}

// ↓ 第二項是這一鍵原本的全形標點，選得回去；兩項都不重複。
func TestAllSymbolsHalfwidthDownOffersFullWidth(t *testing.T) {
	for _, k := range standardPunctKeys {
		full, _ := layout.Standard.Punct([]rune(k)[0])
		s := ctrlBox(t, ipcAllHalf|ipcShiftHalf)
		s.reading("ㄨㄛˇ")
		s.key(k)
		s.key(proto.KeyDown)
		got := symbolChoices(s)
		if len(got) < 2 || got[0] != k || got[1] != full {
			t.Fatalf("%q 的 ↓ 應以 %q %q 開頭：%q", k, k, full, got)
		}
		for _, w := range []string{k, full} {
			if strings.Count("\x00"+strings.Join(got, "\x00")+"\x00", "\x00"+w+"\x00") != 1 {
				t.Fatalf("%q 的 ↓ 不應重複列 %q：%q", k, w, got)
			}
		}
		s.key("2")
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+full {
			t.Fatalf("選第二項應換成全形 %q：%+v", full, snap)
		}
	}
}

// Ctrl＋符號打全形。
func TestAllSymbolsHalfwidthCtrlTypesFullWidth(t *testing.T) {
	for _, tc := range ctrlPunctKeys {
		s := ctrlBox(t, ipcAllHalf|ipcShiftHalf)
		if snap := s.key(tc.key); !snap.Handled || snap.Text() != tc.want {
			t.Fatalf("%s 應打全形 %q：%+v", tc.key, tc.want, snap)
		}
	}
}

// 英文模式交還應用程式；候選開著時吃掉不動作；Shift＋, 是鍵帽的 <（不是「Shift＋符號打半形」的逗號）。
func TestAllSymbolsHalfwidthOtherStates(t *testing.T) {
	s := ctrlBox(t, ipcAllHalf|ipcShiftHalf)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if snap := s.key("_"); snap.Handled {
		t.Fatalf("英文模式交還應用程式：%+v", snap)
	}
	s = ctrlBox(t, ipcAllHalf|ipcShiftHalf)
	s.reading("ㄨㄛˇ")
	s.key(proto.KeyDown)
	before := symbolChoices(s)
	if snap := s.key("_"); !snap.Handled || snap.Text() != "我" || !reflect.DeepEqual(symbolChoices(s), before) {
		t.Fatalf("候選開著時吃掉不動作：%+v", snap)
	}
	s = ctrlBox(t, ipcAllHalf|ipcShiftHalf)
	if snap := s.key("<"); snap.Handled {
		t.Fatalf("沒在組字時 Shift＋, 交給程式打 <：%+v", snap)
	}
}

// 輸入習慣：設定排在風格的標點規則之前，各風格的符號鍵都打半形；微軟參考的反引號前導與 Shift＋空白切的全形照舊。
func TestAllSymbolsHalfwidthWithStyles(t *testing.T) {
	for _, style := range []string{"0c", "microsoft", "chewing", "mcbopomofo", "macos"} {
		for _, k := range standardPunctKeys {
			s := symbolStyle(t, style, ipcAllHalf|ipcShiftHalf)
			s.reading("ㄨㄛˇ")
			if snap := s.key(k); snap.Text() != "我"+k {
				t.Fatalf("%s 風格組字中 %q 應打半形：%+v", style, k, snap)
			}
		}
	}
	s := styleBox(t, "microsoft", ipcAllHalf|ipcShiftHalf)
	s.key("`")
	if snap := s.key("("); snap.Text() != "（" {
		t.Fatalf("反引號前導照舊打全形：%+v", snap)
	}
	for _, style := range []string{"microsoft", "chewing"} {
		a, b := styleBox(t, style, 0), styleBox(t, style, ipcAllHalf|ipcShiftHalf)
		for _, k := range []string{proto.KeyShiftSpace, "(", "[", "_", "\\", proto.KeyEnter} {
			if sa, sb := a.key(k), b.key(k); !reflect.DeepEqual(sa, sb) {
				t.Fatalf("%s 全形時 %q 應照舊：%+v != %+v", style, k, sa, sb)
			}
		}
	}
}

// 中英混打：打到一半的英文收下識別字、網址、路徑裡的符號，括號讓英文先定案；中文後面照樣半形。
func TestAllSymbolsHalfwidthMixedInput(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ji3_", "我_"},
		{"ji3(DNS)", "我(DNS)"},
		{"DNS(ji3)", "DNS(我)"},
		{"ji3[DNS]", "我[DNS]"},
		{"ji3<", "我<"},
		{"DNS<ji3", "DNS<我"},
		{"user_name", "user_name"},
		{"search?q=1", "search?q=1"},
		{"C:\\Users", "C:\\Users"},
		{"don't", "don't"},
		{"su_", "su_"},
		{"ji3 3:00", "我 3:00"},
	} {
		s := ctrlBox(t, ipcAllHalf|ipcShiftHalf|ipcMixedInput)
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 提交 %q，要 %q", tc.keys, got, tc.want)
		}
	}
}

func symbolStyle(t *testing.T, style string, flags int) *sessionBox {
	t.Helper()
	p, ok := inputstyle.Get(style)
	if !ok {
		t.Fatal(style)
	}
	p.Behavior.CtrlPunctuation = true
	return openStyledBox(t, sessiontest.Basic, flags, p)
}
