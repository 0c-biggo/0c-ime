//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 以觸控字面替換送入完整原文，保留大小寫、全形符號與標點。空字串直接按 Enter。
func spaceLiteral(t *testing.T, s *sessionBox, text string) string {
	t.Helper()
	if text != "" {
		s.key("j")
		if snap := s.send(proto.Request{Type: proto.Literal, Word: text}); !snap.Handled || snap.Text() != text {
			t.Fatalf("輸入字面文字 %q：%+v", text, snap)
		}
	}
	return s.key(proto.KeyEnter).Commit
}

// 數字旁也補空格（GitHub 0c-ime#91；設定「自動加空格」選「中英文與數字之間」，#365）：漢字與半形數字直接相連時補一個
// 半形空格。session 的兩個開關各自獨立，設定只提供「關閉／中英文之間／中英文與數字之間」。
func TestSpaceCJKDigitRules(t *testing.T) {
	boxes := map[int]*sessionBox{}
	for _, tc := range []struct {
		in            string
		latin, digits bool
		want          string
	}{
		{"第2版", false, true, "第 2 版"},
		{"2026年11月25日", false, true, "2026 年 11 月 25 日"},
		{"3月", false, true, "3 月"},
		{"共 3 個", false, true, "共 3 個"},
		// 小數點、全形數字、全形標點旁不補；緊跟在數字後面的 % 算數字的一部分（#365，見 TestSpaceCJKPercentBelongsToTheNumber）
		{"3.5倍", false, true, "3.5 倍"},
		{"50%的人", false, true, "50% 的人"},
		{"第２版", false, true, "第２版"},
		{"（3）號", false, true, "（3）號"},
		// 只開數字時英文旁不補；英文與數字之間本來就不補
		{"用Python3寫", false, true, "用Python3 寫"},
		{"用Python3寫", true, false, "用 Python3寫"},
		{"用Python3寫", true, true, "用 Python3 寫"},
		{"iPhone15手機", true, true, "iPhone15 手機"},
		// 兩個都關時不動
		{"第2版", false, false, "第2版"},
		{"2", false, true, "2"}, {"", false, true, ""},
	} {
		flags := spacingFlags(tc.latin, tc.digits)
		if boxes[flags] == nil {
			boxes[flags] = openBox(t, sessiontest.Basic, flags)
		}
		if got := spaceLiteral(t, boxes[flags], tc.in); got != tc.want {
			t.Errorf("%q latin=%v digits=%v：%q，要 %q", tc.in, tc.latin, tc.digits, got, tc.want)
		}
	}
}

// 組字中切到英文打的數字跟組字一起送出，交界補；只開中英文空格時數字旁照舊不補。
func TestCJKDigitSpaceInsideComposition(t *testing.T) {
	for _, tc := range []struct {
		latin, digits bool
		want          string
	}{{false, false, "我3想"}, {true, false, "我3想"}, {false, true, "我 3 想"}, {true, true, "我 3 想"}} {
		s := openBox(t, sessiontest.Basic, spacingFlags(tc.latin, tc.digits))
		s.reading("ㄨㄛˇ")
		s.send(proto.Request{Type: proto.Toggle})
		s.typeKeys("3")
		s.send(proto.Request{Type: proto.Toggle})
		s.reading("ㄒㄧㄤˇ")
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("latin=%v digits=%v：送出 %q，要 %q", tc.latin, tc.digits, snap.Commit, tc.want)
		}
	}
}

// 私人欄位照原樣送出。
func TestCJKDigitSpaceSkipsPrivateFields(t *testing.T) {
	s := openBox(t, sessiontest.Basic, ipcDigitSpace)
	s.reading("ㄨㄛˇ")
	s.send(proto.Request{Type: proto.Toggle})
	s.send(proto.Request{Type: proto.Key, Key: "3", Private: true})
	if got := s.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter, Private: true}).Commit; got != "我3" {
		t.Fatalf("私人欄位：%q", got)
	}
}
