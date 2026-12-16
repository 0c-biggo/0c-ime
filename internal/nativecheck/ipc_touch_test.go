//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
)

type touchIPC struct {
	*ipcProbe
	run func(ipc.Envelope) ipc.Reply
	id  uint64
}

func newTouchIPC(t *testing.T, dir string, flags int) *touchIPC {
	t.Helper()
	p := &touchIPC{ipcProbe: startIPC(t, dir, flags)}
	p.run = p.compare(flags)
	p.id = p.run(ipc.Envelope{Op: "open"}).Session
	return p
}

func (p *touchIPC) send(r proto.Request) *proto.Snapshot {
	p.Helper()
	return p.run(ipc.Envelope{Op: "handle", Session: p.id, Req: &r}).Snapshot
}
func (p *touchIPC) symbol(word string) *proto.Snapshot {
	p.Helper()
	return p.send(proto.Request{Type: proto.Symbol, Symbol: word})
}
func (p *touchIPC) literal(n int, word string) *proto.Snapshot {
	p.Helper()
	return p.send(proto.Request{Type: proto.Literal, Length: n, Word: word})
}
func (p *touchIPC) action(op string) *proto.Snapshot {
	p.Helper()
	return p.send(proto.Request{Type: op})
}
func (p *touchIPC) commit(word string) *proto.Snapshot {
	p.Helper()
	return p.send(proto.Request{Type: proto.Commit, Word: word})
}
func (p *touchIPC) finish(save bool) {
	p.Helper()
	p.run(ipc.Envelope{Op: "drain"})
	p.wait()
	if save {
		p.checkStore(p.Name())
	}
}

func TestIPCTouchLiteral(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, tc := range []struct {
		flags  int
		keys   string
		length int
	}{
		{1, "ㄨㄛˇㄇㄣㄣ", 0}, {17, "ㄨㄛㄇㄣㄣ", 1}, {9, "ㄨㄛˇㄇㄣㄣ", 0},
	} {
		t.Run(fmt.Sprint(tc.flags), func(t *testing.T) {
			p := newTouchIPC(t, dir, tc.flags)
			before := p.symbol(tc.keys)
			for _, w := range []string{"", "a\npp", "hello　there", "b\u0085", strings.Repeat("a", 49)} {
				if r := p.literal(tc.length, w); len(r.Notices) != 1 || r.Text() != before.Text() {
					t.Fatal(r)
				}
			}
			p.literal(-1, "app")
			p.literal(100, "app")
			if r := p.literal(tc.length, "app"); r.Text() != "我app" || r.Cursor.Rune != 4 {
				t.Fatal(r)
			}
			p.symbol("ㄏㄠˇ")
			p.action(proto.Backspace)
			if r := p.action(proto.Backspace); !reflect.DeepEqual(r.Preedit, before.Preedit) || r.Cursor != before.Cursor {
				t.Fatalf("%+v want %+v", r, before)
			}
			p.literal(tc.length, "app")
			p.symbol("ㄏㄠˇ")
			p.literal(1, "X 𠀀🙂")
			p.send(proto.Request{Type: proto.Key, Key: "Backspace"})
			p.action(proto.Backspace)
			p.action(proto.Backspace)
			p.literal(tc.length, "app")
			p.symbol("ㄏㄠˇ")
			if r := p.commit(""); r.Commit != "我app好" {
				t.Fatal(r)
			}
			p.action(proto.Backspace)
			p.finish(true)
		})
	}
}

func TestIPCTouchHistory(t *testing.T) {
	dir, _ := dataFixture(t)
	p := newTouchIPC(t, dir, 1)
	p.symbol("ㄏㄠˇ")
	for i := range 17 {
		p.literal(1, string(rune('a'+i)))
	}
	for range 16 {
		p.action(proto.Backspace)
	}
	if r := p.action(proto.Backspace); r.Text() != "" {
		t.Fatal(r)
	}
	p.symbol("ㄨㄛˇㄏㄠˇ")
	p.literal(1, "abc")
	p.send(proto.Request{Type: proto.Cursor, To: 2})
	p.literal(1, "X")
	p.action(proto.Backspace)
	p.send(proto.Request{Type: proto.Cursor, To: 9})
	p.action(proto.Backspace)
	p.action(proto.Cancel)
	p.symbol("ㄏㄠˇ")
	p.literal(1, strings.Repeat("𠀀", 12))
	p.action(proto.Backspace)
	p.action(proto.Cancel)
	p.finish(false)
}

func TestIPCTouchShown(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, which := range []string{"fixture", "pack"} {
		t.Run(which, func(t *testing.T) {
			data := dir
			if which == "pack" {
				data = os.Getenv("ZC_NATIVE_DATA")
				if data == "" {
					t.Skip("未指定完整資料包")
				}
			}
			p := newTouchIPC(t, data, 17)
			p.symbol("ㄈㄥㄐㄧㄥㄨㄛ")
			if v := p.commit("風井我"); !v.Handled || v.Commit != "風井我" {
				t.Fatal(v)
			}
			for _, word := range []string{"風景你", "風景", "風景我我", "風景我"} {
				p.symbol("ㄈㄥㄐㄧㄥㄨㄛ")
				v := p.commit(word)
				if word == "風景我" {
					if !v.Handled || v.Commit != word {
						t.Fatal(v)
					}
				} else {
					if v.Handled || v.Commit != "" || v.Text() == "" {
						t.Fatal(v)
					}
					p.commit("")
				}
			}
			p.symbol("ㄈㄥㄐㄧㄥㄨㄛ")
			p.send(proto.Request{Type: proto.Fix, Length: 2, Word: "風景"})
			p.commit("風井我")
			p.action(proto.Cancel)
			p.symbol("ㄋㄧˇ")
			p.action(proto.Candidates)
			p.commit("妳")
			p.action(proto.Close)
			p.commit("妳")
			p.symbol("ㄨㄛˇㄇㄣㄣ")
			p.literal(1, "app")
			p.symbol("ㄋㄧˇ")
			p.commit("我abc妳")
			p.commit("我app妳")
			p.action(proto.Cancel)
			p.finish(true)
		})
	}
}

func TestIPCTouchComplete(t *testing.T) {
	dir, _ := dataFixture(t)
	p := newTouchIPC(t, dir, 17)
	q := proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "風景區", Readings: []string{"ㄈㄥ ㄐㄧㄥˇ ㄑㄩ"}}}}
	p.run(ipc.Envelope{Op: "vocab", Vocab: &q})
	for _, op := range []string{"pending", "menu", "cursor", "expired"} {
		p.symbol("ㄈㄥㄐㄧㄥ")
		switch op {
		case "menu":
			p.action(proto.Candidates)
		case "cursor":
			p.send(proto.Request{Type: proto.Cursor, To: 0})
		case "expired":
			if r := p.send(proto.Request{Type: proto.Complete, Word: "風景畫"}); r.Handled {
				t.Fatal(r)
			}
		}
		r := p.send(proto.Request{Type: proto.Complete, Word: "風景區"})
		if !r.Handled || r.Text() != "風景區" {
			t.Fatal(op, r)
		}
		p.commit("")
	}
	p.finish(true)
}

func TestIPCTouchPending(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, flags := range []int{1, 3, 9, 17, 33, 129, 193} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			p := newTouchIPC(t, dir, flags)
			key := func(k string) { p.send(proto.Request{Type: proto.Key, Key: k}) }
			complete := func(word string) { p.send(proto.Request{Type: proto.Complete, Word: word}) }
			pending := func() {
				switch flags {
				case 1, 17:
					p.symbol("ㄋㄧˇㄏㄠ")
				case 33:
					for _, k := range []int{7, 2, 0, 8, 8} {
						p.send(proto.Request{Type: proto.Symbol, Group: groups[k]})
					}
				case 193:
					for _, k := range "ni3hao" {
						key(string(k))
					}
				case 129:
					key("a")
					key("e")
					key("j")
				default:
					for _, k := range "hello" {
						key(string(k))
					}
				}
			}
			p.commit("空")
			p.literal(0, "app")
			pending()
			complete("")
			p.commit("你好")
			p.action(proto.Cancel)
			pending()
			p.literal(0, "app")
			p.action(proto.Backspace)
			p.action(proto.Cancel)
			pending()
			complete("不存在")
			p.action(proto.Cancel)
			p.finish(false)
		})
	}
}

func TestIPCTouchPrivate(t *testing.T) {
	dir, _ := dataFixture(t)
	p := newTouchIPC(t, dir, 17)
	p.symbol("ㄈㄥㄐㄧㄥㄨㄛ")
	if r := p.send(proto.Request{Type: proto.Commit, Word: "風井我", Private: true}); r.Commit != "風井我" {
		t.Fatal(r)
	}
	p.symbol("ㄨㄛˇㄇㄣㄣ")
	p.send(proto.Request{Type: proto.Literal, Length: 1, Word: "app", Private: true})
	p.commit("我app")
	p.finish(true)
	if ipcLearned(t, p.user) {
		t.Fatal("私密提交留下紀錄")
	}
}

func TestIPCTouchMixed(t *testing.T) {
	dir, _ := dataFixture(t)
	const flags = 4096 | 1 | 8 | 16
	p := newTouchIPC(t, dir, flags)
	key := func(k string) *proto.Snapshot { return p.send(proto.Request{Type: proto.Key, Key: k}) }
	keys := func(text string) {
		for _, k := range text {
			key(string(k))
		}
	}
	for _, undo := range []bool{false, true} {
		p.symbol("ㄨㄛ")
		if undo {
			p.literal(0, "wo")
			p.action(proto.Backspace)
		}
		keys("hello")
		p.symbol("ㄨㄛˇ")
		if v := p.commit(""); v.Commit != "我hello我" {
			t.Fatal(v)
		}
	}
	p.symbol("ㄨㄛ")
	if v := key("Backspace"); v.Text() != "ㄨ" {
		t.Fatal(v)
	}
	p.symbol("ㄛˇㄏ")
	key("Escape")
	p.commit("")
	keys("ji3")
	p.commit("")
	p.symbol("ㄋㄏ")
	p.commit("")
	keys("hello")
	p.literal(1, "abc")
	p.commit("")
	p.finish(true)
}

// 固定預期值不呼叫 Go 的輸入流程。對照引擎移除後仍可檢查指定整句的斷詞與學習來源。
func TestIPCTouchGolden(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 17)
	c := p.dial(p.current)
	id := p.call(c, "open").Session
	send := func(q proto.Request) *proto.Snapshot {
		t.Helper()
		v := exchange(t, c, ipc.Envelope{Op: "handle", Session: id, Req: &q}).Snapshot
		if v == nil {
			t.Fatal(q)
		}
		return v
	}
	send(proto.Request{Type: proto.Symbol, Symbol: "ㄈㄥㄐㄧㄥㄨㄛ"})
	if v := send(proto.Request{Type: proto.Commit, Word: "風井我"}); !v.Handled || v.Commit != "風井我" || v.Text() != "" {
		t.Fatal(v)
	}
	send(proto.Request{Type: proto.Symbol, Symbol: "ㄨㄛㄇㄣㄣ"})
	if v := send(proto.Request{Type: proto.Literal, Word: "app", Length: 1}); v.Text() != "我app" {
		t.Fatal(v)
	}
	send(proto.Request{Type: proto.Backspace})
	if v := send(proto.Request{Type: proto.Literal, Word: "app", Length: 1}); v.Text() != "我app" {
		t.Fatal(v)
	}
	send(proto.Request{Type: proto.Cancel})
	q := proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "風景區", Readings: []string{"ㄈㄥ ㄐㄧㄥˇ ㄑㄩ"}}}}
	if r := exchange(t, c, ipc.Envelope{Op: "vocab", Vocab: &q}).Vocab; r == nil || !r.Changed {
		t.Fatal(r)
	}
	send(proto.Request{Type: proto.Symbol, Symbol: "ㄈㄥㄐㄧㄥ"})
	if v := send(proto.Request{Type: proto.Complete, Word: "風景畫"}); v.Handled {
		t.Fatal(v)
	}
	if v := send(proto.Request{Type: proto.Complete, Word: "風景區"}); !v.Handled || v.Text() != "風景區" {
		t.Fatal(v)
	}
	send(proto.Request{Type: proto.Cancel})
	p.call(c, "drain")
	p.wait()
	// 本例只有第一筆手選會學習，後面的組字都已取消。
	var s struct {
		Bi       map[string]float64
		Readings map[string]bool
		Picked   map[string]json.RawMessage
	}
	if err := json.Unmarshal(dataRead(t, filepath.Dir(p.user), "user.json"), &s); err != nil {
		t.Fatal(err)
	}
	if s.Bi["風\t井"] == 0 || s.Bi["井\t我"] == 0 || len(s.Picked) != 0 || len(s.Readings) != 0 {
		t.Fatal(s)
	}
}
