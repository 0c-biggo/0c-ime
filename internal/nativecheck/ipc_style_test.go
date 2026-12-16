//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 直接給 C 端序列化後的規則，避免另寫一份預設值。
func ipcStyle(flags int) (inputstyle.Preset, int) {
	id := flags >> 13 & 7
	if id == 0 {
		return inputstyle.Preset{}, 0
	}
	p, _ := inputstyle.Get([]string{"", "0c", "microsoft", "chewing", "mcbopomofo", "macos", "microsoft", "0c"}[id])
	if id == 6 {
		p.Rules.ShiftSpace = "single"
		p.Rules.ShiftLetter = "lower"
		p.Rules.CandidateTab = "next"
		p.Rules.CandidateSpace = "select"
		p.Rules.CandidateEnter = "commit"
		p.Behavior.AdvanceAfterSelect = true
	}
	if id == 7 {
		p.Rules.ShiftLetter = "lower"
		p.Rules.ShiftSpace = "fullwidth"
		p.Behavior.SpaceSelects = false
	}
	return p, styleBits(p.Behavior, flags)
}

func styleBits(b inputstyle.Behavior, flags int) int {
	var bits int
	for i, on := range []bool{b.CapsLockEnglish, b.CandidateCursor == "before", b.CandidateLayout == "horizontal", !b.EscClear, !b.SpaceSelects, b.AdvanceAfterSelect, b.EmojiShortcut == "off", b.CtrlPunctuation, flags&65536 != 0, flags&131072 != 0, b.CandidateLayout == "grid"} {
		if on {
			bits |= 1 << i
		}
	}
	return bits
}

func styleKeys(p *touchIPC, keys ...string) *proto.Snapshot {
	p.Helper()
	var r *proto.Snapshot
	for _, k := range keys {
		r = p.send(proto.Request{Type: proto.Key, Key: k})
	}
	return r
}

func TestIPCStyleKeys(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, flags := range []int{0, 1 << 13, 2 << 13, 3 << 13, 4 << 13, 5 << 13, 6 << 13, 7 << 13, 2<<13 | 8, 2<<13 | 65536, 2<<13 | 131072, 3<<13 | 64, 2<<13 | 128, 2<<13 | 192, 2<<13 | 256, 4<<13 | 8, 3<<13 | 131072, 2<<13 | 8 | 16 | 4096} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			p := newTouchIPC(t, dir, flags)
			info := p.run(ipc.Envelope{Op: "health"}).Info
			idle := info["idle_keys"]
			for w := 0; w < 2; w++ {
				if w == 1 && !styleKeys(p, "ShiftSpace").FullWidth {
					break
				}
				if w == 1 {
					idle = info["idle_keys_full_width"]
				}
				for k := ' '; k <= '~'; k++ {
					if r := styleKeys(p, string(k)); k != ' ' && r.Handled != strings.ContainsRune(idle, k) {
						t.Fatalf("按鍵 %q 全形 %v，handled=%v，清單 %q", k, r.FullWidth, r.Handled, idle)
					}
					p.action(proto.Cancel)
				}
				styleKeys(p, "KP1", "KP+", "Enter")
				p.action(proto.Cancel)
			}
			p.finish(false)
		})
	}
}

func TestIPCStyleComposition(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, flags := range []int{0, 1 << 13, 2 << 13, 3 << 13, 4 << 13, 5 << 13, 6 << 13, 7 << 13, 2<<13 | 8, 3<<13 | 8, 4<<13 | 4, 2<<13 | 4} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			p := newTouchIPC(t, dir, flags)
			for _, seq := range [][]string{
				{"j", "i", "3", "ShiftDelete", "3", "ShiftBackspace", "Backspace", "Escape"},
				{"j", "i", "3", "A", "B", "Escape", "Enter"},
				{"j", "i", "3", " ", "Tab", "Right", "Down", "Up", "Left", " ", "Enter"},
				{"z", "/", " ", "r", "u", "/", "3", "Tab", "Tab", "BackTab", "Up", "Left", "Tab", "Tab", "Enter"},
				{"z", "/", " ", "r", "u", "/", "3", "Left", "ShiftSpace", "Right", "Enter"},
				{"z", "/", " ", "r", "u", "/", "3", "Down", "Right", "Right", "Tab", "Down", "Up", "Left", "PageDown", "Enter", "Enter"},
				{"j", "i", "3", "ShiftSpace", "Enter", "ShiftSpace"},
				{"j", "i", "?", "Enter"}, {"\\", "Down", "Enter", "Enter"}, {"Ctrl+,", "Enter"},
				{"a", "b", "c", "?", "c", "\\", "d", "Enter"},
			} {
				styleKeys(p, seq...)
				p.action(proto.Cancel)
			}
			p.send(proto.Request{Type: proto.CapsLock, On: true})
			styleKeys(p, "a", "B", "Enter")
			p.action(proto.Cancel)
			p.send(proto.Request{Type: proto.CapsLock})
			p.action(proto.Toggle)
			styleKeys(p, "h", "e", "ShiftSpace", "A", "?", "KP3", "Enter")
			p.action(proto.Cancel)
			p.finish(true)
		})
	}
}

func TestIPCStyleMicrosoft(t *testing.T) {
	dir, _ := dataFixture(t)
	p := newTouchIPC(t, dir, 2<<13|1)
	for _, s := range []string{"\\", "'", "\"", "<", ">", "?", "!", ",", ".", "~", ";", "@", "a", " ", "Escape", "Backspace", "中"} {
		styleKeys(p, "j", "`", s, "Enter")
		p.action(proto.Cancel)
	}
	styleKeys(p, "ShiftSpace")
	a := p.id
	p.id = p.run(ipc.Envelope{Op: "open"}).Session
	if styleKeys(p, "@").FullWidth {
		t.Fatal("新輸入框沿用了全形")
	}
	p.id = a
	for _, k := range "=+@#$%*|\\'\"<>?" {
		styleKeys(p, string(k), "Down", "Down", "Enter", "Enter")
		p.action(proto.Cancel)
	}
	p.finish(false)
}

func TestIPCStylePack(t *testing.T) {
	dir := os.Getenv("ZC_NATIVE_DATA")
	if dir == "" {
		t.Skip("需要完整資料包")
	}
	for _, flags := range []int{2<<13 | 4, 3 << 13, 4 << 13, 6 << 13} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			p := newTouchIPC(t, dir, flags)
			for _, seq := range [][]string{
				{"j", "i", "3", "Down", "Tab", "Right", "Down", "Up", "PageDown", "PageUp", "Enter", "Enter"},
				{"z", "/", " ", "r", "u", "/", "3", "Up", "Up", "Tab", "Tab", "BackTab", "Enter"},
				{"j", "i", "3", "Tab", "Tab", "BackTab", "BackTab", "Enter"},
			} {
				styleKeys(p, seq...)
				p.action(proto.Cancel)
			}
			p.action(proto.Toggle)
			styleKeys(p, "h", "e", "ShiftSpace", "A", "Enter")
			p.action(proto.Cancel)
			p.finish(true)
		})
	}
}

// 不啟動 Go 服務，固定按鍵、候選狀態與送出文字。
func TestIPCStyleFixed(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, id := range []int{2, 3, 4, 5, 6} {
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			p := startIPC(t, dir, id<<13)
			c := p.dial(p.current)
			session := p.call(c, "open").Session
			keys := func(steps ...string) *proto.Snapshot {
				t.Helper()
				var r *proto.Snapshot
				for _, k := range steps {
					q := proto.Request{Type: proto.Key, Key: k}
					r = exchange(t, c, ipc.Envelope{Op: "handle", Session: session, Req: &q}).Snapshot
					if r == nil || !r.Handled {
						t.Fatalf("%q 沒有處理 %q，%+v", steps, k, r)
					}
				}
				return r
			}
			switch id {
			case 2:
				if r := keys("ShiftSpace", "A"); !r.FullWidth || r.Commit != "Ａ" {
					t.Fatal(r)
				}
				if r := keys("@"); r.Text() != "＠" || r.Commit != "" {
					t.Fatal(r)
				}
				if r := keys("Escape", "ShiftSpace", "`", "'", "Enter"); r.FullWidth || r.Commit != "、" {
					t.Fatal(r)
				}
				if r := keys("r", "u", "/", "3", "Down", "Tab"); r.Candidates == nil || r.Candidates.Columns != 5 {
					t.Fatal(r)
				}
			case 3:
				if r := keys("z", "/", " ", "r", "u", "/", "3", "Tab", "Down"); r.Text() != "風景" || r.Candidates == nil || r.Candidates.Length != 1 || r.Candidates.Columns != 10 {
					t.Fatal(r)
				}
				if r := keys("Escape", "Tab", "Down"); r.Text() != "風景" || r.Candidates == nil || r.Candidates.Length != 2 {
					t.Fatal(r)
				}
			case 4:
				if r := keys("r", "u", "/", "3", "Tab"); r.Text() != "警" || r.Candidates != nil || r.Cursor.Rune != 1 {
					t.Fatal(r)
				}
				if r := keys("BackTab", "Escape", "ShiftSpace"); r.Commit != "景 " {
					t.Fatal(r)
				}
			case 5:
				if r := keys("j", "i", "3", "ShiftBackspace"); r.Text() != "ㄨㄛ" {
					t.Fatal(r)
				}
				if r := keys("3", "Enter"); r.Commit != "我" {
					t.Fatal(r)
				}
			case 6:
				if r := keys("A"); r.Commit != "a" {
					t.Fatal(r)
				}
				if r := keys("r", "u", "/", "3", "ShiftSpace", "Tab", "Enter"); r.Commit != "警" {
					t.Fatal(r)
				}
			}
			exchange(t, c, ipc.Envelope{Op: "handle", Session: session, Req: &proto.Request{Type: proto.Cancel}})
			p.call(c, "drain")
			p.wait()
		})
	}
}

func TestIPCStyleEditing(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, flags := range []int{2 << 13, 3 << 13, 4 << 13, 5 << 13, 6 << 13, 2<<13 | 8, 4<<13 | 8, 2<<13 | 65536, 3<<13 | 131072} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			p := newTouchIPC(t, dir, flags)
			for _, seq := range [][]string{
				{"r", "u", "/", "3", "Tab", "Tab", "BackTab", "BackTab", "Up", "Up", "Enter"},
				{"\\", "Tab", "BackTab", "Enter"},
				{"j", "i", "3", "r", "u", "/", "3", "Left", "Down", "1", "Enter"},
				{"j", "i", "3", "KP.", " ", "Enter"},
				{"j", "i", "3", "\\", " ", "Enter"},
				{"j", "i", "3", "`", "Escape", "Enter"},
				{"j", "i", "3", "`", "`", "Enter"},
				{"j", "i", "3", "`", "Tab", "Down", "Escape", "Enter"},
				{"j", "i", "3", "`", "Enter"},
				{"j", "i", "3", "`", "ShiftSpace", "?", "Enter", "ShiftSpace"},
				{"j", "i", "3", "a", "?", "q", "=", "1", "Enter"},
			} {
				styleKeys(p, seq...)
				p.action(proto.Cancel)
			}
			p.finish(true)
		})
	}
}

func TestIPCStyleValidation(t *testing.T) {
	preset, _ := inputstyle.Get("0c")
	for _, change := range []func(*inputstyle.Rules){
		func(r *inputstyle.Rules) { r.Version++ },
		func(r *inputstyle.Rules) { r.CandidatePageSize = 11 },
		func(r *inputstyle.Rules) { r.Punctuation = "other" },
		func(r *inputstyle.Rules) { r.ShiftSpace = "" },
		func(r *inputstyle.Rules) { r.CandidateTab = "next\x00ignored" },
	} {
		rules := preset.Rules
		change(&rules)
		raw, err := json.Marshal(rules)
		if err != nil {
			t.Fatal(err)
		}
		if rules.Validate() == nil {
			t.Fatal("測資應該無效", rules)
		}
		cmd := driver(t, "ipc", "", "", "", "0", "", string(raw), "0")
		if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 1 || len(out) != 0 {
			t.Fatalf("未在啟動前拒絕規則 %s %v %s", raw, err, out)
		}
	}
}
