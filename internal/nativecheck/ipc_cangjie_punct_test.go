//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 預設（0c，設定裡是「倉頡參考」）時，倉頡、速成的 Shift＋' 從「；」改成半形雙引號，Shift＋, 和 Shift＋. 從「，。」改成《》，
// 其他標點不變；選「靈犀」（classic）照原本的標點。行列的 , . ; 是字根，加 Shift 仍要打得出「，。；」。
func TestCangjiePunctuation(t *testing.T) {
	const others = `;',.\<>?:!()[]{}_^~&`
	data := builtinPack(t, "array", quickWords())
	for _, style := range []string{"classic", "0c"} {
		p, _ := inputstyle.Get("0c")
		p.Rules.Punctuation = style
		e := connectEngine(t, startStyledIPC(t, data, 0, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, 0)))
		for _, tc := range []struct{ kind, code, word string }{{"cangjie", "vnd", "好"}, {"quick", "of", "你"}, {"array", "a", "一"}} {
			half := style != "classic" && tc.kind != "array"
			quote := "；"
			if half {
				quote = `"`
			}
			open := e.openKind(tc.kind)
			s := &sessionBox{engine: e, id: open.Session}
			// 沒在打字時交還給應用程式，由它打出半形雙引號。
			if got := strings.Contains(open.Info["idle_keys"], `"`); got == half {
				t.Errorf("%s %s 閒置時接收的鍵：%q", style, tc.kind, open.Info["idle_keys"])
			}
			if snap := s.key(`"`); snap.Handled == half || (half && (snap.Commit != "" || snap.Text() != "")) {
				t.Errorf("%s %s 閒置時按 \"：%+v", style, tc.kind, snap)
			}
			s.key(proto.KeyEnter)
			s.typeKeys(tc.code)
			if got := s.key(`"`).Commit + s.key(proto.KeyEnter).Commit; got != tc.word+quote {
				t.Errorf("%s %s 打完碼按 \" 送出 %q，應為 %q", style, tc.kind, got, tc.word+quote)
			}
			left, right := "，", "。"
			if half {
				left, right = "《", "》"
			}
			for _, c := range []struct{ code, word string }{{"", ""}, {tc.code, tc.word}} {
				s.typeKeys(c.code)
				got := s.key("<").Commit + s.key(">").Commit + s.key(proto.KeyEnter).Commit
				if want := c.word + left + right; got != want {
					t.Errorf("%s %s 打 %q 後按 < > 送出 %q，應為 %q", style, tc.kind, c.code, got, want)
				}
			}
			if tc.kind == "array" {
				continue
			}
			sent := ""
			for _, k := range others {
				sent += s.key(string(k)).Commit
			}
			sent += s.key(proto.KeyEnter).Commit
			if want := "；、，。、" + left + right + "？：！（）「」『』——……～＆"; sent != want {
				t.Errorf("%s %s 其他標點送出 %q，應為 %q", style, tc.kind, sent, want)
			}
		}
		// 切到全形時標點都是全形，同靈犀。
		p.Rules.ShiftSpace = "fullwidth"
		wide := connectEngine(t, startStyledIPC(t, data, 0, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, 0)))
		w := &sessionBox{engine: wide, id: wide.openKind("cangjie").Session}
		w.key("ShiftSpace")
		if got := w.key(`"`).Commit + w.key(proto.KeyEnter).Commit; got != "；" {
			t.Errorf("%s 全形時按 \" 送出 %q", style, got)
		}
		title := "，。"
		if style != "classic" {
			title = "《》"
		}
		if got := w.key("<").Commit + w.key(">").Commit + w.key(proto.KeyEnter).Commit; got != title {
			t.Errorf("%s 全形時按 < > 送出 %q", style, got)
		}
		// 「標點寬度」選半形時照鍵帽，不打《》。
		for _, flags := range []int{ipcShiftHalf, ipcAllHalf | ipcShiftHalf} {
			half := connectEngine(t, startStyledIPC(t, data, flags, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, flags)))
			h := &sessionBox{engine: half, id: half.openKind("cangjie").Session}
			h.typeKeys("vnd")
			if got := h.key("<").Commit + h.key(proto.KeyEnter).Commit; got != "好<" {
				t.Errorf("%s 標點寬度 %d 按 < 送出 %q", style, flags, got)
			}
		}
		// 符號選單開著時再按 ` 照靈犀打出 `。
		s := &sessionBox{engine: e, id: e.openKind("cangjie").Session}
		s.key("`")
		if snap := s.key("`"); snap.Commit != "`" {
			t.Errorf("%s 連按兩下 ` 送出 %q", style, snap.Commit)
		}
	}
}

// 匯入的碼表不套用倉頡的標點。
func TestCangjiePunctuationLeavesImportedTables(t *testing.T) {
	for _, style := range []string{"classic", "0c"} {
		p, _ := inputstyle.Get("0c")
		p.Rules.Punctuation = style
		user := filepath.Join(t.TempDir(), "user.json")
		e := connectEngine(t, startStyledIPC(t, quickPack(t, quickWords()), 0, user, p, styleBits(p.Behavior, 0)))
		defaultTable().write(t, user, "table")
		s := &sessionBox{engine: e, id: e.openKind("table").Session}
		if got := s.key("<").Commit + s.key(">").Commit + s.key(proto.KeyEnter).Commit; got != "，。" {
			t.Errorf("%s 按 < > 送出 %q", style, got)
		}
		s.typeKeys("cd")
		if got := s.key(`"`).Commit + s.key(proto.KeyEnter).Commit; got != "妤；" {
			t.Errorf("%s 打完碼按 \" 送出 %q", style, got)
		}
	}
}
