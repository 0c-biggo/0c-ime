//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
	"github.com/0c-biggo/0c-ime/internal/settings"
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
			for _, k := range "<>" {
				if !strings.ContainsRune(open.Info["idle_keys"], k) {
					t.Errorf("%s %s 閒置時沒接收 %c：%q", style, tc.kind, k, open.Info["idle_keys"])
				}
			}
			if snap := s.key(`"`); snap.Handled == half || (half && (snap.Commit != "" || snap.Text() != "")) {
				t.Errorf("%s %s 閒置時按 \"：%+v", style, tc.kind, snap)
			}
			s.key(proto.KeyEnter)
			s.typeKeys(tc.code)
			// 倉頡、行列連同前一個字當下送出；速成留在組字區，按 Enter 才送出。
			commit, text := tc.word+quote, ""
			if tc.kind == "quick" {
				commit, text = text, commit
			}
			if snap := s.key(`"`); snap.Commit != commit || snap.Text() != text {
				t.Errorf("%s %s 打完碼按 \" 送出 %q、組字區 %q，應為 %q、%q", style, tc.kind, snap.Commit, snap.Text(), commit, text)
			}
			if got := s.key(proto.KeyEnter).Commit; got != text {
				t.Errorf("%s %s 按 \" 後再按 Enter 送出 %q，應為 %q", style, tc.kind, got, text)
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
		// 切到全形時 Shift＋' 打「；」；倉頡參考的 < > 仍是《》。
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
			for _, k := range []string{"<", ">", `"`} {
				h.typeKeys("vnd")
				if got := h.key(k).Commit + h.key(proto.KeyEnter).Commit; got != "好"+k {
					t.Errorf("%s 標點寬度 %d 按 %s 送出 %q", style, flags, k, got)
				}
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

// 設定檔存 classic 時和 0c 一樣能與聲調選填並用，引擎不會把設定當成不相容而退回唯讀。
func TestCangjiePunctuationClassicKeepsToneless(t *testing.T) {
	if product.Zigen {
		t.Skip("靈犀字根沒有聲調選填")
	}
	s := settings.Default()
	if err := s.ProfileAction("copy", "0c", "custom"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("toneless", "on"); err != nil {
		t.Fatal(err)
	}
	root := hostDir(t)
	path := hostSettings(t, root, []byte("{}"))
	if err := settings.Save(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stored := bytes.ReplaceAll(raw, []byte(`"punctuation": "0c"`), []byte(`"punctuation": "classic"`))
	if bytes.Equal(stored, raw) {
		t.Fatal("設定檔沒有標點操作")
	}
	hostSettings(t, root, stored)
	h := runHost(t, nativeHost(t), root, sessionData(t, sessiontest.Toneless))
	if got := h.op("open").Info["toneless"]; got != "true" {
		t.Fatalf("聲調選填 = %q，應為 true", got)
	}
	h.op("drain")
	h.wait()
	if log := h.log.String(); strings.Contains(log, "唯讀") {
		t.Fatalf("引擎把設定當成不相容：%s", log)
	}
}
