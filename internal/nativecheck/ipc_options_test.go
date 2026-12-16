//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 九宮格輸入「ㄨㄛ」不按聲調。只有自動切字會把兩個鍵合成同一段。
func TestOpenSessionCarriesNineSegment(t *testing.T) {
	for _, on := range []bool{false, true} {
		e := newEngineIPC(t, btoi(on)*ipcNineSegment)
		id := e.open(proto.ModeZhuyin)
		e.do(id, proto.Request{Type: proto.Symbol, Group: groups[5]})
		s := e.do(id, proto.Request{Type: proto.Symbol, Group: groups[4]})
		if !s.Handled || (len(s.NineSegments) != 0) != on || on && s.Text() != "我" {
			t.Fatalf("自動切字 %v，收到 %+v", on, s)
		}
	}
}

func TestOpenSessionCarriesSpaceSelection(t *testing.T) {
	for _, on := range []bool{false, true} {
		p, _ := inputstyle.Get("0c")
		p.Behavior.SpaceSelects = on
		e := styledEngine(t, 0, p)
		id := e.open(proto.ModeZhuyin)
		e.typeKeys(id, "ji3")
		s := e.key(id, " ")
		if !s.Handled || (s.Candidates != nil) != on || !on && s.Text() != "我 " {
			t.Fatalf("空白選字 %v，收到 %+v", on, s)
		}
	}
}

func TestOpenSessionCarriesAdvanceAfterSelect(t *testing.T) {
	for _, on := range []bool{false, true} {
		p, _ := inputstyle.Get("0c")
		p.Behavior.AdvanceAfterSelect = on
		e := styledEngine(t, 0, p)
		id := e.open(proto.ModeZhuyin)
		e.typeKeys(id, "ji3t ")
		e.key(id, "Home")
		if s := e.key(id, "Down"); s.Candidates == nil {
			t.Fatal("沒有開啟候選")
		}
		if s := e.key(id, "1"); s.Text() != "我吃" || s.Cursor.Rune != btoi(on) || s.Candidates != nil {
			t.Fatalf("選字後游標後移 %v，收到 %+v", on, s)
		}
	}
}

func TestOpenSessionCarriesSelectionKeys(t *testing.T) {
	for _, tc := range []struct {
		flags int
		keys  string
	}{{0, "1234567890"}, {ipcAltKeys, "1234qweras"}} {
		e := newEngineIPC(t, tc.flags)
		if got := e.info()["selection_keys"]; got != tc.keys {
			t.Fatalf("選字鍵 %q，預期 %q", got, tc.keys)
		}
		id := e.open(proto.ModeZhuyin)
		e.typeKeys(id, "ru/3")
		s := e.key(id, "Down")
		if s.Candidates == nil || len(s.Candidates.Items) < 5 || len(s.Candidates.Items) > len(tc.keys) {
			t.Fatalf("候選不足 %+v", s)
		}
		for i, item := range s.Candidates.Items {
			if item.Key != string(tc.keys[i]) {
				t.Fatalf("第 %d 項選字鍵 %q，預期 %q", i+1, item.Key, tc.keys[i])
			}
		}
		if got := e.key(id, string(tc.keys[4])).Text(); got != s.Candidates.Items[4].Text {
			t.Fatalf("第五項 %q，收到 %q", s.Candidates.Items[4].Text, got)
		}
	}
}

func fuzzyCandidates(t *testing.T, flags int) json.RawMessage {
	t.Helper()
	e := newEngineIPC(t, flags)
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "h ")
	return frame(t, e.conn, ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &proto.Request{Type: proto.Candidates, Length: 1}})
}

func TestOpenSessionCarriesFuzzyConfig(t *testing.T) {
	for _, on := range []bool{false, true} {
		raw := fuzzyCandidates(t, btoi(on)*ipcFuzzyCCh)
		var r ipc.Reply
		if err := json.Unmarshal(raw, &r); err != nil || !r.OK || r.Snapshot == nil {
			t.Fatalf("%s %v", raw, err)
		}
		found := false
		if c := r.Snapshot.Candidates; c != nil {
			for _, it := range c.Items {
				if it.Text == "吃" && it.Note == "近音 ㄔ" {
					found = true
				}
			}
		}
		if found != on {
			t.Fatalf("ㄘ／ㄔ 選字 %v，收到 %s", on, raw)
		}
	}
}

func TestFuzzyNoteSurvivesTheByteProtocol(t *testing.T) {
	raw := fuzzyCandidates(t, ipcFuzzyCCh)
	var reply struct {
		Snapshot struct {
			Candidates struct{ Items []map[string]any }
		}
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		t.Fatal(err)
	}
	items := reply.Snapshot.Candidates.Items
	if len(items) < 2 || items[0]["note"] != "近音 ㄔ" {
		t.Fatalf("近音附註 %s", raw)
	}
	if _, ok := items[len(items)-1]["note"]; ok {
		t.Fatalf("原音不應有 note 欄位 %s", raw)
	}
}

func TestMixedToggleAndByteProtocol(t *testing.T) {
	plain := newEngineIPC(t, 0)
	if plain.info()["mixed_input"] != "false" {
		t.Fatal("預設應手動切換")
	}
	e := newEngineIPC(t, ipcMixedInput)
	id := e.open(proto.ModeZhuyin)
	e.key(id, "h")
	if e.info()["composing"] != "1" {
		t.Fatal("待定英文應擋住交接")
	}
	e.do(id, proto.Request{Type: proto.Cancel})
	e.typeKeys(id, "hellot ")
	if s := e.do(id, proto.Request{Type: proto.Commit}); s.Commit != "hello吃" {
		t.Fatalf("混打提交 %+v", s)
	}
	next := plain.open(proto.ModeZhuyin)
	if a, b := plain.typeKeys(next, "hello"), e.typeKeys(id, "hello"); a.Text() == "hello" || b.Text() != "hello" {
		t.Fatalf("混打開關應各自生效 %q %q", a.Text(), b.Text())
	}
}

func TestIdleKeysGoBackToTheApp(t *testing.T) {
	e := newEngineIPC(t, 0)
	id := e.open(proto.ModeZhuyin)
	for _, k := range []string{"Enter", "Tab", "Escape", "Left", "Down", " ", "A", "Control"} {
		if e.key(id, k).Handled {
			t.Errorf("閒置時 %q 應交還應用程式", k)
		}
	}
	if !e.key(id, "j").Handled {
		t.Fatal("注音鍵應被處理")
	}
}

// #408 試算表公式的等號要在同一鍵交給應用程式，後續按鍵才能照常組字。
func TestMixedIdleEqualsGoesBackToTheApp(t *testing.T) {
	e := newEngineIPC(t, ipcMixedInput|ipcNoEmoji)
	id := e.open(proto.ModeZhuyin)
	for range 2 {
		if s := e.key(id, "="); s.Handled || s.Text() != "" || e.info()["composing"] != "0" {
			t.Fatalf("等號應直接交還 %+v", s)
		}
	}
	if s := e.typeKeys(id, "su3"); !s.Handled || strings.Contains(s.Text(), "=") {
		t.Fatalf("等號後的注音 %+v", s)
	}
	if strings.Contains(e.info()["idle_keys"], "=") || !strings.Contains(e.info()["idle_keys_full_width"], "=") || !strings.Contains(newEngineIPC(t, ipcMixedInput).info()["idle_keys"], "=") {
		t.Fatal("等號與 Emoji 或全形設定不符")
	}
}

func TestMixedEqualsStaysInAnOngoingComposition(t *testing.T) {
	e := newEngineIPC(t, ipcMixedInput|ipcNoEmoji)
	id := e.open(proto.ModeZhuyin)
	before := e.typeKeys(id, "su3 ").Text()
	if s := e.key(id, "="); before == "" || !s.Handled || s.Text() != before+"=" {
		t.Fatalf("組字中的等號 %+v", s)
	}
	if c := e.key(id, "Down").Candidates; c == nil || len(c.Items) < 2 || c.Items[1].Text != "＝" {
		t.Fatalf("等號同組符號 %+v", c)
	}
	if s := e.typeKeys(e.open(proto.ModeZhuyin), "a="); !s.Handled || s.Text() != "a=" {
		t.Fatalf("待定英文後的等號 %+v", s)
	}
}

const mixedIdleSymbols = "#$%*+=@|"

func TestMixedIdleSymbolsGoBackToTheApp(t *testing.T) {
	for _, emoji := range []bool{false, true} {
		e := newEngineIPC(t, ipcMixedInput|btoi(!emoji)*ipcNoEmoji)
		for _, k := range mixedIdleSymbols {
			if k == '=' && emoji {
				continue
			}
			id := e.open(proto.ModeZhuyin)
			if s := e.key(id, string(k)); s.Handled || s.Text() != "" || e.info()["composing"] != "0" {
				t.Fatalf("Emoji %v 按鍵 %q 應交還應用程式 %+v", emoji, k, s)
			}
		}
		id := e.open(proto.ModeZhuyin)
		if emoji {
			e.key(id, "=")
			if s := e.key(id, "="); s.Commit != "=" || e.info()["composing"] != "0" {
				t.Fatalf("連按兩次等號 %+v", s)
			}
			if s := e.key(id, "+"); s.Handled || e.info()["composing"] != "0" {
				t.Fatalf("送出等號後的加號 %+v", s)
			}
			continue
		}
		for _, k := range "=+*%+" {
			if s := e.key(id, string(k)); s.Handled || e.info()["composing"] != "0" {
				t.Fatalf("試算表公式的 %q 應交還 %+v", k, s)
			}
		}
		if s := e.key(id, "A"); !s.Handled || s.Text() != "A" {
			t.Fatalf("大寫字母應收進待定按鍵 %+v", s)
		}
	}
}

func TestMixedIdleKeysOnlyAddCapitalLetters(t *testing.T) {
	for _, flags := range []int{0, ipcNoEmoji} {
		plain := newEngineIPC(t, flags).info()["idle_keys"]
		mixed := newEngineIPC(t, flags|ipcMixedInput).info()
		var want strings.Builder
		for k := '!'; k <= '~'; k++ {
			if strings.ContainsRune(plain, k) || k >= 'A' && k <= 'Z' {
				want.WriteRune(k)
			}
		}
		if got := mixed["idle_keys"]; got != want.String() {
			t.Fatalf("混打閒置鍵 %q，預期 %q", got, want.String())
		}
		for _, k := range mixedIdleSymbols {
			if !strings.ContainsRune(mixed["idle_keys_full_width"], k) {
				t.Errorf("全形時應處理 %q", k)
			}
		}
	}
}

func TestMixedSymbolsInsideACompositionStay(t *testing.T) {
	e := newEngineIPC(t, ipcMixedInput|ipcNoEmoji)
	for _, tc := range []struct{ keys, want string }{
		{"ji3+886", "我+886"}, {"ji3@user", "我@user"}, {"ji3#1", "我#1"}, {"ji3$100", "我$100"},
		{"C++", "C++"}, {"a|b", "a|b"}, {"50%", "50%"}, {"2*3", "2*3"},
	} {
		id := e.open(proto.ModeZhuyin)
		e.typeKeys(id, tc.keys)
		if s := e.key(id, "Enter"); s.Commit != tc.want {
			t.Errorf("%q 提交 %q，預期 %q", tc.keys, s.Commit, tc.want)
		}
	}
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "ji3+")
	if c := e.key(id, "Down").Candidates; c == nil || len(c.Items) < 3 || c.Items[0].Text != "+" || c.Items[2].Text != "±" {
		t.Fatalf("加號同組符號 %+v", c)
	}
}

func TestMixedTextAfterAnIdleSymbol(t *testing.T) {
	e := newEngineIPC(t, ipcMixedInput|ipcNoEmoji)
	for _, tc := range []struct{ keys, want string }{
		{"+886912345678", "+886912345678"}, {"@user", "@user"}, {"#1", "#1"}, {"$100", "$100"},
		{"*ji3", "*我"}, {"+ ji3", "+ 我"},
	} {
		id := e.open(proto.ModeZhuyin)
		var doc strings.Builder
		for _, k := range tc.keys {
			s := e.key(id, string(k))
			doc.WriteString(s.Commit)
			if !s.Handled {
				doc.WriteRune(k)
			}
		}
		doc.WriteString(e.key(id, "Enter").Commit)
		if doc.String() != tc.want {
			t.Errorf("%q 得到 %q，預期 %q", tc.keys, doc.String(), tc.want)
		}
	}
}
