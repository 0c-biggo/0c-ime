//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #258：設定「Shift＋符號打半形」開啟時，注音模式的 Shift＋符號鍵打它原本那個全形標點的半形版本
// （Shift＋, 的「，」→ ,），全形沒有對應的半形 ASCII 時（『』……——）才打鍵帽字元；全形標點改用 Ctrl＋符號（#168）。
// 未按 Shift 的 [ ] ' \ 照舊打「」、，↓ 第二項是半形原字元。

// halfShiftKeys 是標準排列裡有全形標點的 Shift 符號鍵（standardPunct）。
var halfShiftKeys = []string{"<", ">", "?", ":", "\"", "!", "~", "{", "}", "(", ")", "&", "^", "_"}

// halfShiftWant：設定開啟後每個 Shift 符號鍵打出的字元（三種排列相同）。
var halfShiftWant = map[string]string{
	"<": ",", ">": ".", "?": "?", ":": ":", "\"": ";", "!": "!", "~": "~",
	"{": "{", "}": "}", "(": "(", ")": ")", "&": "&", "^": "^", "_": "_",
}

func TestShiftSymbolHalfwidthOffKeepsFullWidth(t *testing.T) {
	for _, k := range halfShiftKeys {
		s := newSession(t)
		p, _ := layout.Standard.Punct([]rune(k)[0])
		if k == "\"" {
			// Shift＋' 開符號選單，原始定義的「；」是第一顆。
			if snap := s.key(k); !snap.Handled || symbolTab(s) != "常用" || itemTexts(snap)[0] != p {
				t.Fatalf("設定關閉時 Shift＋' 開選單、第一顆 %q：%+v", p, snap)
			}
			continue
		}
		if snap := s.key(k); !snap.Handled || snap.Text() != p {
			t.Fatalf("設定關閉時 %q 照舊打 %q：%+v", k, p, snap)
		}
	}
}

// 沒在組字時：半形就是鍵帽字元的交還應用程式（同 @ # 等本來就是半形的符號），不同的（< > "）由核心直接送出；
// 組字中插在游標處、留在組字區。
func TestShiftSymbolHalfwidthTypesTheKey(t *testing.T) {
	for _, k := range halfShiftKeys {
		half := halfShiftWant[k]
		for _, tc := range []struct {
			flags int
			keys  string
		}{{ipcEtenLayout, "xo3"}, {ipcHsuLayout, "xhf"}} {
			b := ctrlBox(t, ipcShiftHalf|tc.flags)
			if got := b.typeKeys(tc.keys).Text(); got != "我" {
				t.Fatalf("排列 %d 輸入我，收到 %q", tc.flags, got)
			}
			if got := b.key(k).Text(); got != "我"+half {
				t.Fatalf("排列 %d 的 %q 應打 %q，收到 %q", tc.flags, k, half, got)
			}
		}
		s := ctrlBox(t, ipcShiftHalf)
		snap := s.key(k)
		if half == k && (snap.Handled || snap.Text() != "" || snap.Commit != "") {
			t.Fatalf("沒在組字時 %q 應交還應用程式：%+v", k, snap)
		}
		if half != k && (!snap.Handled || snap.Text() != "" || snap.Commit != half) {
			t.Fatalf("沒在組字時 %q 應直接送出 %q：%+v", k, half, snap)
		}
		s.reading("ㄨㄛˇ")
		if snap := s.key(k); !snap.Handled || snap.Commit != "" || snap.Text() != "我"+half {
			t.Fatalf("組字中 %q 應以半形 %q 留在組字區：%+v", k, half, snap)
		}
		if snap := s.reading("ㄒㄧㄤˇ"); snap.Text() != "我"+half+"想" {
			t.Fatalf("%q 之後應能繼續打字：%+v", k, snap)
		}
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+half+"想" {
			t.Fatalf("Enter 送出 %q：%+v", k, snap)
		}
	}
	// 未打完的注音同全形標點留成符號；游標在中間時插在游標處。
	s := ctrlBox(t, ipcShiftHalf)
	s.reading("ㄨㄛˇ")
	s.key("v") // ㄒ
	if snap := s.key("("); snap.Text() != "我ㄒ(" {
		t.Fatalf("未打完的注音應留成符號：%+v", snap)
	}
	s = ctrlBox(t, ipcShiftHalf)
	s.reading("ㄨㄛˇ")
	s.reading("ㄒㄧㄤˇ")
	s.key(proto.KeyLeft)
	if snap := s.key(":"); snap.Text() != "我:想" || snap.Cursor.Rune != 2 {
		t.Fatalf("應插在游標處：%+v", snap)
	}
}

// ↓ 第二項是全形（原本這一鍵打的標點），選得回去；鍵帽字元跟半形不同時（< > "）也列在後面，< > 仍打得到。
func TestShiftSymbolHalfwidthDownOffersFullWidth(t *testing.T) {
	for _, tc := range []struct {
		key  string
		want []string
	}{
		{"(", []string{"(", "（"}}, {"<", []string{",", "，", "<"}}, {">", []string{".", "。", ">"}}, {"\"", []string{";", "；", "\""}},
		{"?", []string{"?", "？"}}, {"{", []string{"{", "『"}}, {"&", []string{"&", "＆", "﹠"}}, {"^", []string{"^", "……"}}, {"_", []string{"_", "——"}},
	} {
		s := ctrlBox(t, ipcShiftHalf)
		s.reading("ㄨㄛˇ")
		s.key(tc.key)
		s.key(proto.KeyDown)
		got := symbolChoices(s)
		if len(got) < len(tc.want) || !reflect.DeepEqual(got[:len(tc.want)], tc.want) {
			t.Fatalf("%q 的 ↓ 應以 %q 開頭：%q", tc.key, tc.want, got)
		}
		for _, w := range tc.want {
			if strings.Count(strings.Join(got, "\x00")+"\x00", w+"\x00") != 1 {
				t.Fatalf("%q 的 ↓ 不應重複列 %q：%q", tc.key, w, got)
			}
		}
		s.key("2")
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+tc.want[1] {
			t.Fatalf("選第二項應換成全形 %q：%+v", tc.want[1], snap)
		}
		if len(tc.want) > 2 && tc.want[2] == tc.key {
			s = ctrlBox(t, ipcShiftHalf)
			s.reading("ㄨㄛˇ")
			s.key(tc.key)
			s.key(proto.KeyDown)
			s.key("3")
			if snap := s.key(proto.KeyEnter); snap.Commit != "我"+tc.key {
				t.Fatalf("選第三項應換成鍵帽字元 %q：%+v", tc.key, snap)
			}
		}
	}
}

// 未按 Shift 的 [ ] ' \ 照舊打全形；設定開著時 ↓ 第二項是半形原字元。
func TestShiftSymbolHalfwidthUnshiftedKeysStayFullWidth(t *testing.T) {
	for _, tc := range []struct{ key, full string }{{"[", "「"}, {"]", "」"}, {"'", "、"}, {"\\", "、"}} {
		s := ctrlBox(t, ipcShiftHalf)
		if snap := s.key(tc.key); !snap.Handled || snap.Text() != tc.full {
			t.Fatalf("%q 照舊打 %q：%+v", tc.key, tc.full, snap)
		}
		s.key(proto.KeyDown)
		if got := symbolChoices(s); len(got) < 2 || got[0] != tc.full || got[1] != tc.key {
			t.Fatalf("%q 的 ↓ 第二項應是半形 %q：%q", tc.full, tc.key, got)
		}
		s.key("2")
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.key {
			t.Fatalf("選第二項應換成半形 %q：%+v", tc.key, snap)
		}
		// 設定關閉時 ↓ 不附半形（#177）。
		s = newSession(t)
		s.key(tc.key)
		s.key(proto.KeyDown)
		if got := symbolChoices(s); len(got) > 1 && got[1] == tc.key {
			t.Fatalf("設定關閉時 %q 的 ↓ 不應附半形：%q", tc.full, got)
		}
	}
}

// Ctrl＋符號照舊打全形。
func TestShiftSymbolHalfwidthCtrlStaysFullWidth(t *testing.T) {
	for _, tc := range ctrlPunctKeys {
		s := ctrlBox(t, ipcShiftHalf)
		if snap := s.key(tc.key); !snap.Handled || snap.Text() != tc.want {
			t.Fatalf("%s 應照舊打 %q：%+v", tc.key, tc.want, snap)
		}
	}
}

// 英文模式、候選開著、全形模式（Shift＋空白切的全形）照舊。
func TestShiftSymbolHalfwidthOtherStatesUnchanged(t *testing.T) {
	s := ctrlBox(t, ipcShiftHalf)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if snap := s.key("("); snap.Handled {
		t.Fatalf("英文模式交還應用程式：%+v", snap)
	}
	s = ctrlBox(t, ipcShiftHalf)
	s.reading("ㄨㄛˇ")
	s.key(proto.KeyDown)
	before := symbolChoices(s)
	if snap := s.key("("); !snap.Handled || snap.Text() != "我" || !reflect.DeepEqual(symbolChoices(s), before) {
		t.Fatalf("候選開著時吃掉不動作：%+v", snap)
	}
	for _, style := range []string{"microsoft", "chewing"} {
		a, b := styleBox(t, style, 0), styleBox(t, style, ipcShiftHalf)
		for _, k := range []string{proto.KeyShiftSpace, "(", ")", "{", ":", proto.KeyEnter} {
			if sa, sb := a.key(k), b.key(k); !reflect.DeepEqual(sa, sb) {
				t.Fatalf("%s 全形模式的 %q 應照舊：%+v != %+v", style, k, sa, sb)
			}
		}
	}
	// 微軟參考的反引號前導照舊打全形。
	s = styleBox(t, "microsoft", ipcShiftHalf)
	s.key("`")
	if snap := s.key("("); snap.Text() != "（" {
		t.Fatalf("反引號前導照舊全形：%+v", snap)
	}
}

// 中英混打：Shift 符號一律半形；閉括號不再跟著全形的開括號（設定就是要半形，全形用 Ctrl）。
// 未按 Shift 的 [ ] 照 #232 配對。英文後面的 : 照舊併進網址、路徑。
func TestShiftSymbolHalfwidthMixedInput(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ji3(DNS)", "我(DNS)"},
		{"DNS(ji3)", "DNS(我)"},
		{"ji3{DNS}", "我{DNS}"},
		{"ji3<", "我,"},
		{"ji3>", "我."},
		{"DNS<ji3", "DNS,我"},
		{"ji3[DNS]", "我「DNS」"},
		{"DNS[ji3]", "DNS[我]"},
		{"ji3?", "我?"},
		{"ji3 3:00", "我 3:00"},
	} {
		s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcShiftHalf)
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 提交 %q，要 %q", tc.keys, got, tc.want)
		}
	}
	s := openBox(t, sessiontest.Basic, ipcMixedInput|ipcShiftHalf)
	if snap := s.key("("); snap.Handled {
		t.Fatalf("混打沒在組字時 ( 交還應用程式：%+v", snap)
	}
}

// 倚天、許氏：Shift 符號一樣打半形；許氏未按 Shift 的 , . ; 照舊打「，。；」。
func TestShiftSymbolHalfwidthOtherLayouts(t *testing.T) {
	for _, flags := range []int{ipcEtenLayout, ipcHsuLayout} {
		s := openBox(t, sessiontest.Hsu, flags|ipcShiftHalf)
		s.key("a")
		s.key(" ")
		if snap := s.key("("); !strings.HasSuffix(snap.Text(), "(") {
			t.Fatalf("排列 %d 的 ( 應是半形：%+v", flags, snap)
		}
	}
	s := openBox(t, sessiontest.Hsu, ipcHsuLayout|ipcShiftHalf)
	if snap := s.key(","); snap.Text() != "，" {
		t.Fatalf("許氏的 , 照舊打「，」：%+v", snap)
	}
}

// 微軟參考風格的 \ ' " < > ? 本來就打半形原字元（microsoftRawPunctuation）。這個設定的意思是「Shift 組合不打全形」，
// 不是換成另一個字，所以開了也照風格（#272）：Shift＋, 仍是 <、Shift＋. 仍是 >、Shift＋' 仍是 "，閒置、組字中、
// ↓、中英混打都跟沒開時一樣。其他 Shift 符號（( ) { } : ! ~ & ^ _）照設定打半形；反引號前導照舊打全形。
func TestShiftSymbolHalfwidthKeepsMicrosoftRawKeys(t *testing.T) {
	same := func(name string, flags int, run func(s *sessionBox) proto.Snapshot, after func(s *sessionBox) []string) {
		t.Helper()
		off, on := styleBox(t, "microsoft", flags), styleBox(t, "microsoft", flags|ipcShiftHalf)
		a, b := run(off), run(on)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("微軟風格%s開了設定應照風格：關 %+v，開 %+v", name, a, b)
		}
		if after != nil && !reflect.DeepEqual(after(off), after(on)) {
			t.Errorf("微軟風格%s的 ↓ 應照風格：關 %q，開 %q", name, after(off), after(on))
		}
	}
	for _, k := range []string{"<", ">", "\"", "?", "\\", "'"} {
		same("閒置 "+k, 0, func(s *sessionBox) proto.Snapshot { return s.key(k) }, nil)
		same("組字中 "+k, 0, func(s *sessionBox) proto.Snapshot { s.reading("ㄨㄛˇ"); s.key(k); return s.key(proto.KeyEnter) }, nil)
		same("組字中 ↓ "+k, 0, func(s *sessionBox) proto.Snapshot {
			s.reading("ㄨㄛˇ")
			s.key(k)
			s.key(proto.KeyLeft)
			return s.key(proto.KeyDown)
		}, symbolChoices)
		same("混打 "+k, ipcMixedInput, func(s *sessionBox) proto.Snapshot {
			s.typeKeys("ji3" + k + "DNS" + k + "ji3")
			return s.key(proto.KeyEnter)
		}, nil)
	}
	s := styleBox(t, "microsoft", ipcShiftHalf)
	if snap := s.key("<"); snap.Handled {
		t.Fatalf("微軟風格閒置的 Shift＋, 照風格交還應用程式打 <：%+v", snap)
	}
	s.reading("ㄨㄛˇ")
	s.key("<")
	s.key(">")
	s.key("\"")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我<>\"" {
		t.Fatalf("微軟風格組字中 Shift＋, . ' 照風格打 < > \"：%+v", snap)
	}
	// 其他 Shift 符號照設定打半形。
	for _, k := range []string{"(", ")", "{", "}", ":", "!", "~", "&", "^", "_"} {
		s := styleBox(t, "microsoft", ipcShiftHalf)
		s.reading("ㄨㄛˇ")
		s.key(k)
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+k {
			t.Errorf("微軟風格開了設定時 %q 打半形：%+v", k, snap)
		}
	}
	s = styleBox(t, "microsoft", ipcShiftHalf)
	s.key("`")
	if snap := s.key("<"); snap.Text() != "＜" {
		t.Fatalf("反引號前導照舊全形：%+v", snap)
	}
}
