//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// 測試驅動程式讀這個環境變數。開好輸入框之後再改，不影響已經開的。
func guessCommit(t *testing.T, on bool) {
	t.Helper()
	t.Setenv("ZC_TEST_GUESS_AUTO_COMMIT", map[bool]string{true: "1", false: "0"}[on])
}

// 猜測已經列出，打 root 送出反白的字，組字區只剩 text。
func (s *sessionBox) wantNext(root, text string) string {
	s.engine.Helper()
	c := s.last.Candidates
	if c == nil || c.Highlight < 0 || !strings.HasPrefix(c.Items[c.Highlight].Note, "猜測") {
		s.engine.Fatalf("組字 %q 沒有列出猜測：%+v", s.last.Text(), c)
	}
	want := c.Items[c.Highlight].Text
	if snap := s.key(root); snap.Commit != want || snap.Text() != text || !snap.Handled || snap.Bell {
		s.engine.Fatalf("猜測後打 %q：送出 %q、組字 %q，應為 %q、%q", root, snap.Commit, snap.Text(), want, text)
	}
	return want
}

// 同一串按鍵，開啟與關閉的每一步都相同。
func wantSameOff(t *testing.T, open func() *sessionBox, keys ...string) {
	t.Helper()
	guessCommit(t, true)
	on := open()
	guessCommit(t, false)
	off := open()
	for i, k := range keys {
		a, b := on.key(k), off.key(k)
		a.Revision, b.Revision = 0, 0
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%q 第 %d 鍵：開啟 %+v %+v，關閉 %+v %+v", keys, i, a, a.Candidates, b, b.Candidates)
		}
	}
}

func split(keys string) []string { return strings.Split(keys, "") }

func TestZigenGuessCommitCangjie(t *testing.T) {
	guessCommit(t, true)
	for _, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := cangjieSession(t, preset, 0)
			// 打滿五碼直接列出，不必按空白。
			if snap := s.typeKeys("yrhih"); !slices.Equal(itemTexts(snap), []string{"謝"}) || snap.Commit != "" || snap.Bell || snap.Candidates.Highlight != 0 {
				t.Fatalf("打滿後 %+v %+v", snap, snap.Candidates)
			}
			s.wantNext("v", "女")
			s.typeKeys("nd")
			s.wantCommit(" ", "好")
			// 不滿五碼，沒按空白就接在後面，按過才送。
			if snap := s.typeKeys("vx"); snap.Candidates != nil {
				t.Fatalf("沒按空白就列出 %q", itemTexts(snap))
			}
			if snap := s.key("d"); snap.Text() != "女難木" || snap.Commit != "" || snap.Candidates != nil {
				t.Fatalf("沒按空白 %+v", snap)
			}
			s.press(" ")
			s.wantNext("o", "人")
			s.typeKeys("nf")
			s.wantCommit(" ", "你")
			// 漏打的碼在按過空白之後補打，是下一個字的第一碼。
			s.typeKeys("yrhh")
			s.press(" ")
			if got := s.wantNext("i", "戈"); got != "謝" {
				t.Errorf("送出 %q", got)
			}
			s.press(proto.KeyEscape)
			// 連著兩個字都打錯。
			s.typeKeys("yrhih")
			s.wantNext("y", "卜")
			s.typeKeys("rhih")
			s.wantNext("a", "日")
			s.wantCommit(" ", "日")
			// 送出反白的字，不一定是第一個。
			s.typeKeys("vxd")
			first := itemTexts(s.key(" "))[0]
			s.press("Down")
			if got := s.wantNext("a", "日"); s.last.Commit != got || preset == "0c" && got == first {
				t.Errorf("移動反白後送出 %q，第一個是 %q", got, first)
			}
			s.press(proto.KeyEscape)
			// 選字鍵、空白、Enter、Backspace、Esc 照舊。
			for _, k := range []string{"1", "KP1", " ", proto.KeyEnter} {
				s.typeKeys("yrhih")
				s.wantCommit(k, "謝")
			}
			s.typeKeys("yrhih")
			if snap := s.key(proto.KeyBackspace); snap.Text() != "卜口竹戈" || snap.Commit != "" || snap.Candidates != nil {
				t.Errorf("Backspace %+v", snap)
			}
			if snap := s.key("i"); snap.Text() != "卜口竹戈戈" || snap.Commit != "" {
				t.Errorf("退格後改碼 %+v", snap)
			}
			s.press(proto.KeyEscape)
			if s.composing() {
				t.Error("Esc 沒有清掉")
			}
		})
	}
}

// 關閉時打滿不列、按過空白也接在後面。
func TestZigenGuessCommitOff(t *testing.T) {
	guessCommit(t, false)
	s := cangjieSession(t, "0c", 0)
	if snap := s.typeKeys("yrhih"); snap.Candidates != nil {
		t.Fatalf("列出 %q", itemTexts(snap))
	}
	s.press(" ")
	if snap := s.key("v"); snap.Commit != "" || !snap.Bell || snap.Text() != "卜口竹戈竹" {
		t.Errorf("第六碼 %+v", snap)
	}
	s.press(proto.KeyEscape)
	s.typeKeys("vx")
	s.press(" ")
	if snap := s.key("d"); snap.Commit != "" || snap.Text() != "女難木" {
		t.Errorf("接著打 %+v", snap)
	}
	b := tableSession(t, "table", "0c", 0, defaultTable())
	if snap := b.typeKeys("abcx"); snap.Candidates != nil {
		t.Fatalf("碼表列出 %q", itemTexts(snap))
	}
	b.press(" ")
	if snap := b.key("c"); snap.Commit != "" || snap.Text() != "C" {
		t.Errorf("碼表接著打 %+v", snap)
	}
}

func TestZigenGuessCommitTables(t *testing.T) {
	guessCommit(t, true)
	for _, kind := range []string{"lingmi", "table"} {
		s := tableSession(t, kind, "0c", 0, defaultTable())
		s.typeKeys("abcx") // 最長四碼
		if got := s.wantNext("c", "C"); got != "他" {
			t.Errorf("%s 送出 %q", kind, got)
		}
		s.typeKeys("d")
		s.wantCommit(" ", "妤")
		if snap := s.typeKeys("abd"); snap.Candidates != nil {
			t.Errorf("%s 沒按空白就列出 %q", kind, itemTexts(snap))
		}
		s.press(" ")
		s.wantNext("[", "[")
		s.typeKeys("a")
		s.wantCommit(" ", "你")
	}
	// 行列最長五碼，大易四碼。
	array := builtinSession(t, "array", "0c", 0)
	for _, code := range []string{"cafz ", "aaabz"} {
		array.typeKeys(code)
		array.wantNext("a", "1-")
		array.press(proto.KeyEscape)
	}
	dayi := dayiSession(t, 0)
	for _, code := range []string{"ccx ", "ccax"} {
		dayi.typeKeys(code)
		dayi.wantNext("c", "鹿")
		dayi.press(proto.KeyEscape)
	}
	// 大易的數字是字根，不是選字鍵；= 是符號碼的第一鍵。
	dayi.typeKeys("ccax")
	dayi.wantNext("1", "言")
	dayi.press(proto.KeyEscape)
	dayi.typeKeys("ccax")
	if got := dayi.wantNext("=", "="); got != "明" {
		t.Errorf("大易送出 %q", got)
	}
	dayi.typeKeys(",")
	dayi.wantCommit(" ", "，")
	// 沒有 a 開頭的碼，不能當第一碼。
	for _, code := range []string{"ccx ", "ccax"} {
		dayi.typeKeys(code)
		before := dayi.key("Down")
		if snap := dayi.key("a"); !snap.Bell || snap.Commit != "" || snap.Text() != before.Text() || !reflect.DeepEqual(snap.Candidates, before.Candidates) {
			t.Errorf("大易 %q 之後按 a：%+v", code, snap)
		}
		dayi.press(proto.KeyEscape)
	}
}

// 出貨的大易碼表不在這份原始碼裡，另編一份小的。
func dayiSession(t *testing.T, flags int) *sessionBox {
	t.Helper()
	table, err := zigen.Dayi([]byte("cc\t麻 麀\nccab\t明\nccac\t妤\nx\t水\n1a\t謝\n"), []byte("=\t＝\n=,\t，\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := table.Encode()
	if err != nil {
		t.Fatal(err)
	}
	data := quickPack(t, quickWords())
	if err := os.WriteFile(filepath.Join(data, "zigen", "dayi.bin"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	p, _ := inputstyle.Get("0c")
	e := connectEngine(t, startStyledIPC(t, data, flags, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, flags)))
	return &sessionBox{engine: e, id: e.openKind("dayi").Session}
}

// 按鍵同時是選字鍵與字根時選字。
func TestZigenGuessCommitSelectionKeysFirst(t *testing.T) {
	spec := defaultTable()
	spec.selection = "zsdf"
	open := func() *sessionBox { return tableSession(t, "table", "0c", 0, spec) }
	guessCommit(t, true)
	s := open()
	s.typeKeys("abcx")
	s.wantCommit("z", "他")
	// 沒有第二個字，不送出也不當字根。
	s.typeKeys("abcx")
	if snap := s.key("s"); snap.Commit != "" || snap.Text() != "ＡB火CX" {
		t.Errorf("選不到時 %+v", snap)
	}
	s.wantNext("b", "B火")
	s.press(proto.KeyEscape)
	// xyz 有字，但猜測已經列出，z 標示成選字鍵，就是選字。
	s.typeKeys("xy")
	s.press(" ")
	if s.last.Candidates == nil || s.last.Candidates.Items[0].Key != "z" {
		t.Fatalf("候選 %+v", s.last.Candidates)
	}
	s.wantCommit("z", itemTexts(s.last)[0])
	// 行列的數字是選字鍵，不能當第一碼。
	a := builtinSession(t, "array", "0c", 0)
	a.typeKeys("cafz")
	a.press(" ")
	a.wantCommit("1", itemTexts(a.last)[0])
}

// 碼有對應的字、*、猜不到、簡碼、符號碼都和關閉時相同，速成也是。
func TestZigenGuessCommitLeavesTheRest(t *testing.T) {
	cangjie := func() *sessionBox { return cangjieSession(t, "0c", 0) }
	for _, keys := range []string{
		"yrhhiv ", "vndv", "vnd vnd ", "a2a ", // 有對應的字
		"v*dn", "v* n", "yr*hiv", "yr*hi v", // 忘記的字根
		"qqqqqv", "qqqqq v", "qq q", // 猜不到
		"vxd,", "vxd1", "zxab ",
		"zxa b", "zxaba", "yyyaa a", "yyya a", // 符號碼
	} {
		wantSameOff(t, cangjie, split(keys)...)
	}
	table := func() *sessionBox { return tableSession(t, "table", "0c", 0, defaultTable()) }
	for _, keys := range []string{"abcda ", "abcdaa", "qqqqq", "qqqq cd ", "ab c", "a*c c", "cd2"} {
		wantSameOff(t, table, split(keys)...)
	}
	lingmi := func() *sessionBox { return tableSession(t, "lingmi", "0c", 0, defaultTable()) }
	for _, keys := range []string{"abvv", "abcdv", "abcdx", "abr "} {
		wantSameOff(t, lingmi, split(keys)...)
	}
	array := func() *sessionBox { return builtinSession(t, "array", "0c", 0) }
	for _, keys := range []string{"a1", "ca2", "a a", "caf a", "w1a", "aaab1a", "aaab1 a", "w1 2", "w19", "m,hua7caf", "m,hua 7caf"} {
		wantSameOff(t, array, split(keys)...)
	}
	dayi := func() *sessionBox { return dayiSession(t, 0) }
	for _, keys := range []string{"=,", "=, a", "= ", "cc c", "cc'", "cca=c", "cca= c"} {
		wantSameOff(t, dayi, split(keys)...)
	}
	quick := func() *sessionBox { return quickSession(t) }
	wantSameOff(t, quick, "o", "f", "v", "d", "q", "q", " ", "v", proto.KeyBackspace, "Down", " ", proto.KeyEnter)
}

// 送出的字是下一個字的前文：「你」後面「好」排前面。
func TestZigenGuessCommitContext(t *testing.T) {
	guessCommit(t, true)
	for _, kind := range []string{"cangjie", "table"} {
		s := guessSession(t, kind, 0)
		s.wantGuess("vxd", "她")
		s.typeKeys("onx ")
		if s.key("v"); s.last.Commit != "你" {
			t.Fatalf("%s 送出 %q", kind, s.last.Commit)
		}
		s.typeKeys("xd")
		if got := itemTexts(s.key(" ")); got[0] != "好" {
			t.Errorf("%s：「你」後面 %q", kind, got)
		}
	}
}

// 猜測列著時沒有補全提示，Tab 照舊；送出後，下一個字照樣提示自訂詞。私密輸入框不提示。
func TestZigenGuessCommitCompletion(t *testing.T) {
	guessCommit(t, true)
	s := guessSession(t, "cangjie", rootWords)
	zigenPhrase(t, s.engine, proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"日子"}})
	s.typeKeys("yrhhx")
	if snap := s.key("Tab"); snap.Suggestion != "" || snap.Commit != "" || snap.Text() != "卜口竹竹難" || snap.Candidates == nil {
		t.Errorf("猜測時按 Tab %+v", snap)
	}
	if s.wantNext("a", "日"); s.last.Suggestion != "日子" {
		t.Fatalf("下一個字的補全提示 %q", s.last.Suggestion)
	}
	s.wantCommit("Tab", "日子")
	for _, k := range split("yrhhxa") {
		s.send(proto.Request{Type: proto.Key, Key: k, Private: true})
	}
	if s.last.Commit != "謝" || s.last.Text() != "日" || s.last.Suggestion != "" {
		t.Errorf("私密輸入框送出 %q、提示 %q", s.last.Commit, s.last.Suggestion)
	}
	// 大易的 = 一般會提示開 Emoji 選單，私密輸入框不能。
	for _, private := range []bool{false, true} {
		for keys, want := range map[string]string{"ccax=": "明", "cc =": "麻"} { // 自動送出的猜測、自己選的同碼字
			d := dayiSession(t, 0)
			for _, k := range split(keys) {
				d.send(proto.Request{Type: proto.Key, Key: k, Private: private})
			}
			if c := d.last.Candidates; d.last.Commit != want || c == nil || (c.Title == "") != private {
				t.Errorf("大易打 %q 私密 %v：送出 %q、候選 %+v", keys, private, d.last.Commit, c)
			}
		}
	}
}

// 自動送出後只剩一個字根，連按兩次不能刪到剛送出的字。
func TestZigenGuessCommitDoubleBackspace(t *testing.T) {
	guessCommit(t, true)
	auto := func(s *sessionBox) {
		s.typeKeys("yrhih")
		s.wantNext("v", "女")
	}
	// 連按的設定關閉時不保護。
	s := cangjieSession(t, "0c", 0)
	auto(s)
	s.erase("", true)
	s.erase("", false)
	s = cangjieSession(t, "0c", ipcDoubleBackspace)
	auto(s)
	s.erase("", true)
	s.erase("", true)
	s.erase("", false) // 只多收一下
	// 停一下再按，交給程式。
	auto(s)
	s.erase("", true)
	s.engine.advance(s.engine.conn)
	s.erase("", false)
	// 多打的字根刪掉後又只剩一個，還是保護。
	auto(s)
	s.typeKeys("n")
	s.erase("女", true)
	s.engine.advance(s.engine.conn)
	s.erase("", true)
	s.erase("", true)
	s.erase("", false)
	// Esc 照舊，之後的 Backspace 交給程式。
	auto(s)
	s.press(proto.KeyEscape)
	s.erase("", false)
	// 新的字根打完或原樣送出之後，下一個字不受影響。
	for _, end := range []string{"nd ", "\n"} {
		auto(s)
		if end == "\n" {
			s.wantCommit(proto.KeyEnter, "v")
		} else {
			s.typeKeys("nd")
			s.wantCommit(" ", "好")
		}
		s.typeKeys("a")
		s.erase("", true)
		s.erase("", false)
	}
	b := tableSession(t, "table", "0c", ipcDoubleBackspace, defaultTable())
	b.typeKeys("abcx")
	b.wantNext("c", "C")
	b.erase("", true)
	b.erase("", true)
	b.erase("", false)
	// 猜不到之後重打的碼，前面不是剛送出的字。
	b.typeKeys("abcx")
	b.wantNext("q", "Q")
	b.typeKeys("q c")
	b.erase("", true)
	b.erase("", false)
	// 下一個字是自己選的，再下一個字根也不受影響。
	d := dayiSession(t, ipcDoubleBackspace)
	d.typeKeys("ccax")
	d.wantNext("c", "鹿")
	d.typeKeys("c ")
	if snap := d.key("x"); snap.Commit != "麻" || snap.Text() != "水" {
		t.Fatalf("同碼字後接著打 %+v", snap)
	}
	d.erase("", true)
	d.erase("", false)
}

func TestZigenGuessCommitSurvivesRandomKeys(t *testing.T) {
	guessCommit(t, true)
	keys := []string{" ", " ", " ", "1", "2", "KP1", ",", "*", "=", "Tab", "Down", "Up", "Left", "PageDown", "Home", "End", proto.KeyBackspace, proto.KeyBackspace, proto.KeyEscape, proto.KeyEnter}
	overlap := defaultTable()
	overlap.selection = "asdfv"
	for i, c := range []struct {
		open        func() *sessionBox
		roots, last string
		key, want   string
	}{
		{func() *sessionBox { return cangjieSession(t, "microsoft", ipcDoubleBackspace) }, "vndpabqzxyrhi", "vnd", " ", "好"},
		{func() *sessionBox { return tableSession(t, "table", "0c", ipcDoubleBackspace, overlap) }, "abcdvsqxyz,[", "xyz", " ", "世界"},
		{func() *sessionBox { return tableSession(t, "lingmi", "0c", ipcDoubleBackspace, defaultTable()) }, "abcdvrsfqxyz,[", "xyz", " ", "世界"},
		{func() *sessionBox { return builtinSession(t, "array", "0c", ipcDoubleBackspace) }, "abcfzw.,/xmeg", "caf ", "2", "汙"},
		{func() *sessionBox { return dayiSession(t, ipcDoubleBackspace) }, "abcx1=", "cc ", "'", "麀"},
	} {
		s := c.open()
		r := rand.New(rand.NewPCG(5, uint64(i)))
		for range 4000 {
			switch x := r.IntN(100); {
			case x < 70:
				s.key(string(c.roots[r.IntN(len(c.roots))]))
			case x < 96:
				s.key(keys[r.IntN(len(keys))])
			case x < 98:
				s.send(proto.Request{Type: proto.Select, Index: r.IntN(4)})
			case x < 99:
				s.send(proto.Request{Type: proto.Commit})
			default:
				s.send(proto.Request{Type: proto.Toggle})
			}
		}
		s.send(proto.Request{Type: proto.Cancel})
		s.send(proto.Request{Type: proto.Mode})
		s.typeKeys(c.last)
		s.wantCommit(c.key, c.want)
	}
}

// 設定檔的值到引擎，health 回報實際使用的值。
func TestZigenGuessCommitSetting(t *testing.T) {
	for _, c := range []struct{ field, want string }{
		{`,"guess_auto_commit":true`, "true"}, {`,"guess_auto_commit":false`, "false"}, {"", "false"},
		{`,"guess_auto_commit":"true"`, "false"}, {`,"guess_auto_commit":1`, "false"}, {`,"guess_auto_commit":null`, "false"},
	} {
		root := hostDir(t)
		hostSettings(t, root, []byte(`{"selection":"statistical"`+c.field+`}`))
		h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
		r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
		if snap := h.keys(r.Session, split("yrhihv")...); (snap.Commit == "謝") != (c.want == "true") {
			t.Errorf("%s：送出 %q", c.field, snap.Commit)
		}
		if got, ok := h.op("health").Info["guess_auto_commit"]; (ok || product.Zigen) && got != c.want {
			t.Errorf("%s：health %q，應為 %q", c.field, got, c.want)
		}
		h.keys(r.Session, "Escape")
		h.op("drain")
		h.wait()
	}
}

// 間隔設到最短時，自動送出後 0.3 秒內按的第二下仍不刪剛送出的字。
func TestZigenGuessCommitKeepsGuard(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"guess_auto_commit":true,"double_backspace_ms":100}`))
	h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
	r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
	// 回傳第二下有沒有被吃掉，以及從第一下之前到第二下之後的時間，引擎算的間隔不會更長。
	second := func(gap time.Duration) (bool, time.Duration) {
		if snap := h.keys(r.Session, split("yrhihv")...); snap.Commit != "謝" {
			t.Fatalf("送出 %q", snap.Commit)
		}
		start := time.Now()
		h.keys(r.Session, "Backspace")
		time.Sleep(gap)
		snap := h.keys(r.Session, "Backspace")
		return snap.Handled, time.Since(start)
	}
	// 機器太忙而超過 0.3 秒的那次不算，重來。
	for try := 1; ; try++ {
		kept, spent := second(120 * time.Millisecond)
		if kept {
			break
		}
		if spent < 300*time.Millisecond {
			t.Fatalf("隔不到 %v 就交給程式", spent)
		}
		if try == 20 {
			t.Fatalf("試了 %d 次都超過 0.3 秒", try)
		}
	}
	if kept, _ := second(400 * time.Millisecond); kept {
		t.Error("停過 0.3 秒後還在收 Backspace")
	}
	h.op("drain")
	h.wait()
}
