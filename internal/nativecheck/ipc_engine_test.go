//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

// 多個輸入框使用同一個 C 引擎。透過外殼看得到的開啟回覆和逐鍵快照檢查模式。
type engineIPC struct {
	*ipcProbe
	conn net.Conn
	ids  map[uint64]bool
}

// 與 testdata/ipc.c 的 flags 一致。
const (
	ipcSharedMode         = 1
	ipcStartEnglish       = 2
	ipcMixedInput         = 8
	ipcToneOptional       = 16
	ipcNineSegment        = 32
	ipcEtenLayout         = 1 << 6
	ipcHsuLayout          = 2 << 6
	ipcFailSimplifiedSave = 1 << 9
	ipcNoLearning         = 1 << 10
	ipcAllHalf            = 1 << 16
	ipcShiftHalf          = 1 << 17
	ipcRightRewrite       = 1 << 20
	ipcHideEquals         = 1 << 23
	ipcDigitSpace         = 1 << 24
	ipcNoEmoji            = 1 << 25
	ipcNoErrorHint        = 1 << 26
	ipcFuzzyCCh           = 1 << 27
	ipcLatinSpace         = 1 << 28
	ipcAltKeys            = 1 << 29
	ipcNoSimplifiedSwitch = 1 << 30
)

func toyPack(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	if err := datapack.CompileTSV("../../testdata/toy", data); err != nil {
		t.Fatal(err)
	}
	return data
}

func newEngineIPC(t *testing.T, flags int) *engineIPC {
	t.Helper()
	return connectEngine(t, startIPC(t, toyPack(t), flags))
}

func styledEngine(t *testing.T, flags int, p inputstyle.Preset) *engineIPC {
	t.Helper()
	user := filepath.Join(t.TempDir(), "user.json")
	return connectEngine(t, startStyledIPC(t, toyPack(t), flags, user, p, styleBits(p.Behavior, flags)))
}

func connectEngine(t *testing.T, p *ipcProbe) *engineIPC {
	t.Helper()
	e := &engineIPC{ipcProbe: p, conn: p.dial(p.current), ids: make(map[uint64]bool)}
	t.Cleanup(func() {
		for id := range e.ids {
			if !exchange(t, e.conn, ipc.Envelope{Op: ipc.OpClose, Session: id}).OK {
				t.Errorf("無法關閉輸入框 %d", id)
			}
		}
		if r := p.call(e.conn, ipc.OpDrain); !r.OK {
			t.Fatalf("交接失敗 %+v", r)
		}
		p.wait()
	})
	return e
}

func (e *engineIPC) open(want string) uint64 {
	e.Helper()
	r := e.call(e.conn, ipc.OpOpen)
	if !r.OK || r.Session == 0 || r.Info["initial_mode"] != want {
		e.Fatalf("開啟輸入框應為 %s，收到 %+v", want, r)
	}
	e.ids[r.Session] = true
	return r.Session
}

func (e *engineIPC) close(id uint64) {
	e.Helper()
	if !e.ids[id] || !exchange(e.T, e.conn, ipc.Envelope{Op: ipc.OpClose, Session: id}).OK {
		e.Fatalf("無法關閉輸入框 %d", id)
	}
	delete(e.ids, id)
}

func (e *engineIPC) do(id uint64, r proto.Request) *proto.Snapshot {
	e.Helper()
	reply := exchange(e.T, e.conn, ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &r})
	if !reply.OK || reply.Snapshot == nil {
		e.Fatalf("輸入框 %d %+v 失敗 %+v", id, r, reply)
	}
	return reply.Snapshot
}

func (e *engineIPC) key(id uint64, k string) *proto.Snapshot {
	e.Helper()
	return e.do(id, proto.Request{Type: proto.Key, Key: k})
}

func (e *engineIPC) typeKeys(id uint64, text string) *proto.Snapshot {
	e.Helper()
	return e.typeAt(e.conn, id, text)
}

func (e *engineIPC) typeReading(id uint64, reading string) *proto.Snapshot {
	e.Helper()
	return e.typeKeys(id, standardKeys(reading)[1:])
}

func (e *engineIPC) info() map[string]string {
	e.Helper()
	r := e.call(e.conn, ipc.OpHealth)
	if !r.OK || r.Info == nil {
		e.Fatalf("讀不到引擎設定 %+v", r)
	}
	return r.Info
}

func (e *engineIPC) mode(id uint64, r proto.Request) string {
	e.Helper()
	return e.do(id, r).Mode
}

// 小詞庫沒有 ㄧˋ 對應的字，混打選回帶聲調的注音後仍可逐字編輯。
func TestIPCMixedReadingCursor(t *testing.T) {
	e := newEngineIPC(t, ipcMixedInput)
	id := e.open(proto.ModeZhuyin)
	e.key(id, "u")
	e.key(id, "4")
	e.key(id, "Down")
	if s := e.key(id, "2"); s.Text() != "ㄧˋ" {
		t.Fatalf("選回注音 %+v", s)
	}
	if s := e.key(id, "Left"); s.Cursor != (proto.CursorPos{Rune: 1, UTF16: 1}) || len(s.Preedit) != 2 || s.Preedit[0].Text != "ㄧ" || s.Preedit[1].Text != "ˋ" {
		t.Fatalf("游標應在聲調前 %+v", s)
	}
	e.key(id, "Delete")
	if s := e.key(id, "Enter"); s.Commit != "ㄧ" {
		t.Fatalf("刪掉聲調後提交 %+v", s)
	}
}

// #160：開始時是英文。各自記住（native）時每個新 session 從英文開始，切換只影響自己；
// 第一個按鍵就是英文（字母交還應用程式），不是先組注音。
func TestStartEnglishEachSession(t *testing.T) {
	e := newEngineIPC(t, ipcStartEnglish)
	a := e.open(proto.ModeEnglish)
	snap := e.do(a, proto.Request{Type: proto.Key, Key: "t"})
	if snap.Mode != proto.ModeEnglish || snap.Handled || len(snap.Preedit) != 0 {
		t.Fatalf("第一個按鍵就是英文：%+v", snap)
	}
	if e.mode(a, proto.Request{Type: proto.Toggle}) != proto.ModeZhuyin {
		t.Fatal("切回注音")
	}
	b := e.open(proto.ModeEnglish)
	if e.mode(b, proto.Request{Type: proto.Key, Key: "t"}) != proto.ModeEnglish {
		t.Fatal("另一個新 session 仍從英文開始")
	}
	if e.mode(a, proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("切過的 session 維持自己的模式")
	}
	// 外殼明確設定模式（重連後還原、換輸入框回到開始時的模式）照它說的。
	if e.mode(b, proto.Request{Type: proto.Mode, On: false}) != proto.ModeZhuyin {
		t.Fatal("設成注音")
	}
	// 預設（零值）跟以前一樣從注音開始。
	z := newEngineIPC(t, 0)
	if z.mode(z.open(proto.ModeZhuyin), proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("預設注音")
	}
}

// #160：全部共用（shared）時，開始時的模式是引擎啟動（登入）後第一個共用的模式；之後跟著最後一次切換，
// 新 session 也跟上，initial_mode 回報目前共用的模式（外殼在第一個按鍵前據此顯示中／英）。
func TestStartEnglishShared(t *testing.T) {
	e := newEngineIPC(t, ipcSharedMode|ipcStartEnglish)
	a := e.open(proto.ModeEnglish)
	if e.mode(a, proto.Request{Type: proto.Key, Key: "t"}) != proto.ModeEnglish {
		t.Fatal("登入後一開始是英文")
	}
	// 外殼換輸入框時的「設成注音」回到共用的模式（英文），不是注音。
	b := e.open(proto.ModeEnglish)
	if e.mode(b, proto.Request{Type: proto.Mode, On: false}) != proto.ModeEnglish {
		t.Fatal("焦點重設回到共用的模式")
	}
	if e.mode(b, proto.Request{Type: proto.Toggle}) != proto.ModeZhuyin {
		t.Fatal("切到注音後共用的模式是注音")
	}
	c := e.open(proto.ModeZhuyin)
	if e.mode(c, proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("切換後新開的 session 跟著共用的模式，不再回到開始時的英文")
	}
	if e.mode(a, proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("舊 session 也跟上")
	}
}

// #173 code review：全部共用（#115）時，一個輸入框開著 Caps Lock 的暫時英文，別的輸入框之後切換（最後回到注音）：
// 這個輸入框的下一個字母不能先「跟上別的輸入框」而變成注音；關掉 Caps Lock 才回到共用的模式。
func TestSharedModeKeepsCapsLockEnglishUntilReleased(t *testing.T) {
	e := newEngineIPC(t, ipcSharedMode)
	a, b := e.open(proto.ModeZhuyin), e.open(proto.ModeZhuyin)
	do := e.do
	if snap := do(a, proto.Request{Type: proto.CapsLock, On: true}); snap.Mode != proto.ModeEnglish || !snap.CapsEnglish {
		t.Fatalf("開 Caps Lock 切到暫時英文：%+v", snap)
	}
	do(b, proto.Request{Type: proto.Toggle})
	if snap := do(b, proto.Request{Type: proto.Toggle}); snap.Mode != proto.ModeZhuyin {
		t.Fatalf("另一個輸入框切兩次回到注音：%+v", snap)
	}
	for _, k := range []string{"A", "B"} {
		if snap := do(a, proto.Request{Type: proto.Key, Key: k}); snap.Mode != proto.ModeEnglish || snap.Handled || !snap.CapsLock || !snap.CapsEnglish {
			t.Fatalf("Caps Lock 還開著，%s 應照英文交給應用程式：%+v", k, snap)
		}
	}
	if snap := do(a, proto.Request{Type: proto.CapsLock, On: false}); snap.Mode != proto.ModeZhuyin || snap.CapsLock || snap.CapsEnglish {
		t.Fatalf("關 Caps Lock 回到共用的注音：%+v", snap)
	}
	if snap := do(a, proto.Request{Type: proto.Key, Key: "j"}); snap.Mode != proto.ModeZhuyin || snap.Text() != "ㄨ" {
		t.Fatalf("回到注音後照打注音：%+v", snap)
	}

	// Shift 切的英文再開 Caps Lock（只記下狀態）：別的輸入框切回注音時，Caps Lock 還開著就維持英文；關掉才回到共用的模式。
	do(a, proto.Request{Type: proto.Key, Key: proto.KeyEscape})
	do(a, proto.Request{Type: proto.Toggle}) // 共用的模式變成英文
	if snap := do(a, proto.Request{Type: proto.CapsLock, On: true}); snap.Mode != proto.ModeEnglish || snap.CapsEnglish || !snap.CapsLock {
		t.Fatalf("已經是英文時開 Caps Lock 只記下狀態：%+v", snap)
	}
	do(b, proto.Request{Type: proto.Toggle}) // 共用的模式回到注音
	if snap := do(a, proto.Request{Type: proto.Key, Key: "A"}); snap.Mode != proto.ModeEnglish || snap.Handled || !snap.CapsLock {
		t.Fatalf("Caps Lock 還開著，A 應照英文交給應用程式：%+v", snap)
	}
	if snap := do(a, proto.Request{Type: proto.CapsLock, On: false}); snap.Mode != proto.ModeZhuyin {
		t.Fatalf("關 Caps Lock 回到共用的注音：%+v", snap)
	}

	// Caps Lock 開著、自己切回注音的輸入框：別的輸入框切到英文時照常跟上（跟 Caps Lock 一樣是英文）。
	do(a, proto.Request{Type: proto.CapsLock, On: true})
	if snap := do(a, proto.Request{Type: proto.Toggle}); snap.Mode != proto.ModeZhuyin {
		t.Fatalf("Caps Lock 開著時 Shift 照常切回注音：%+v", snap)
	}
	do(b, proto.Request{Type: proto.Toggle}) // 共用的模式變成英文
	if snap := do(a, proto.Request{Type: proto.Key, Key: "A"}); snap.Mode != proto.ModeEnglish {
		t.Fatalf("別的輸入框切到英文：跟上共用的英文：%+v", snap)
	}
}

// macOS 的 Caps Lock（#84）送「設成英文」，全部共用時只影響這個輸入框：別的輸入框之後切換也不能把它拉回注音，
// 直到 Caps Lock 關掉（「設成中文」回到共用的模式）或在這個輸入框切換。
func TestSharedModeKeepsModeOnEnglishUntilReleased(t *testing.T) {
	e := newEngineIPC(t, ipcSharedMode)
	a, b := e.open(proto.ModeZhuyin), e.open(proto.ModeZhuyin)
	do := e.do
	if snap := do(a, proto.Request{Type: proto.Mode, On: true}); snap.Mode != proto.ModeEnglish {
		t.Fatalf("設成英文：%+v", snap)
	}
	do(b, proto.Request{Type: proto.Toggle})
	do(b, proto.Request{Type: proto.Toggle})
	if snap := do(a, proto.Request{Type: proto.Key, Key: "A"}); snap.Mode != proto.ModeEnglish || snap.Handled {
		t.Fatalf("Caps Lock 還開著，A 應照英文交給應用程式：%+v", snap)
	}
	if snap := do(a, proto.Request{Type: proto.Mode, On: false}); snap.Mode != proto.ModeZhuyin {
		t.Fatalf("關掉 Caps Lock 回到共用的注音：%+v", snap)
	}
	// 回到共用之後照常跟上別的輸入框。
	do(b, proto.Request{Type: proto.Toggle})
	if snap := do(a, proto.Request{Type: proto.Key, Key: "a"}); snap.Mode != proto.ModeEnglish {
		t.Fatalf("回到共用後跟上別的輸入框：%+v", snap)
	}
	// 共用的模式已經是英文時的「設成英文」不是暫時的：別的輸入框切回注音時照常跟上（Windows 重開 session 還原共用的英文）。
	c := e.open(proto.ModeEnglish)
	do(c, proto.Request{Type: proto.Mode, On: true})
	do(b, proto.Request{Type: proto.Toggle})
	if snap := do(c, proto.Request{Type: proto.Key, Key: "j"}); snap.Mode != proto.ModeZhuyin {
		t.Fatalf("跟上共用的注音：%+v", snap)
	}
	// 暫時英文期間在這個輸入框切換：之後就是共用的模式。
	do(a, proto.Request{Type: proto.Key, Key: proto.KeyEscape})
	do(c, proto.Request{Type: proto.Key, Key: proto.KeyEscape})
	do(a, proto.Request{Type: proto.Mode, On: true})
	if snap := do(a, proto.Request{Type: proto.Toggle}); snap.Mode != proto.ModeZhuyin {
		t.Fatalf("切回注音：%+v", snap)
	}
	do(b, proto.Request{Type: proto.Toggle})
	if snap := do(a, proto.Request{Type: proto.Key, Key: "a"}); snap.Mode != proto.ModeEnglish {
		t.Fatalf("自己切換過就照常跟上：%+v", snap)
	}
}

// #115：全部共用時，一個輸入框切到英文，其他輸入框（含新開的）下一個請求就是英文；外殼換輸入框時送的
// 「設成中文」改成回到共用的模式；macOS Caps Lock 的「設成英文」只影響那個輸入框。
func TestSharedModeAcrossSessions(t *testing.T) {
	e := newEngineIPC(t, ipcSharedMode)
	a, b := e.open(proto.ModeZhuyin), e.open(proto.ModeZhuyin)
	mode := e.mode
	if mode(a, proto.Request{Type: proto.Toggle}) != proto.ModeEnglish {
		t.Fatal("切到英文")
	}
	if mode(b, proto.Request{Type: proto.Key, Key: "a"}) != proto.ModeEnglish {
		t.Fatal("另一個輸入框跟上")
	}
	c := e.open(proto.ModeEnglish)
	if mode(c, proto.Request{Type: proto.Mode, On: false}) != proto.ModeEnglish {
		t.Fatal("新輸入框的焦點重設回到共用的模式（英文）")
	}
	if mode(b, proto.Request{Type: proto.Toggle}) != proto.ModeZhuyin || mode(a, proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("切回注音也同步")
	}
	if mode(a, proto.Request{Type: proto.Mode, On: true}) != proto.ModeEnglish || mode(b, proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("Caps Lock 的設成英文只影響那個輸入框")
	}
	// #173 Caps Lock 開著時直接打英文：開啟只影響那個輸入框；關閉回到共用的模式（期間別的輸入框切到英文就是英文）。
	e3 := newEngineIPC(t, ipcSharedMode)
	p, q := e3.open(proto.ModeZhuyin), e3.open(proto.ModeZhuyin)
	mode3 := e3.mode
	if mode3(p, proto.Request{Type: proto.CapsLock, On: true}) != proto.ModeEnglish || mode3(q, proto.Request{Type: proto.Key, Key: "j"}) != proto.ModeZhuyin {
		t.Fatal("Caps Lock 的暫時英文只影響那個輸入框")
	}
	if mode3(p, proto.Request{Type: proto.CapsLock, On: false}) != proto.ModeZhuyin {
		t.Fatal("關 Caps Lock 回到共用的注音")
	}
	mode3(p, proto.Request{Type: proto.CapsLock, On: true})
	mode3(q, proto.Request{Type: proto.Key, Key: proto.KeyEscape})
	if mode3(q, proto.Request{Type: proto.Toggle}) != proto.ModeEnglish || mode3(p, proto.Request{Type: proto.CapsLock, On: false}) != proto.ModeEnglish {
		t.Fatal("暫時英文期間別的輸入框切到英文：關 Caps Lock 後是共用的英文")
	}
	// 沒有開全部共用：各自的模式，照外殼原本的做法。
	e2 := newEngineIPC(t, 0)
	x, y := e2.open(proto.ModeZhuyin), e2.open(proto.ModeZhuyin)
	e2.do(x, proto.Request{Type: proto.Toggle})
	if snap := e2.do(y, proto.Request{Type: proto.Key, Key: "j"}); snap.Mode != proto.ModeZhuyin {
		t.Fatal("各自的模式")
	}
}

// #83、#135：預設標準排列。倚天的 5 交還應用程式，1 是輕聲。
func TestOpenSessionCarriesLayout(t *testing.T) {
	plain := newEngineIPC(t, 0)
	if s := plain.key(plain.open(proto.ModeZhuyin), "1"); !s.Handled || s.Text() != "ㄅ" {
		t.Fatalf("標準排列的 1 應為 ㄅ %+v", s)
	}
	eten := newEngineIPC(t, ipcEtenLayout)
	if s := eten.key(eten.open(proto.ModeZhuyin), "5"); s.Handled {
		t.Fatalf("倚天排列的 5 應交還應用程式 %+v", s)
	}
	id := eten.open(proto.ModeZhuyin)
	eten.key(id, "1")
	if s := eten.key(id, " "); s.Text() != "˙" {
		t.Fatalf("倚天排列的 1 加空白應為輕聲 %+v", s)
	}
}

// #135、#150、#158：標準與倚天排列開啟混打才交由混打處理聲調鍵。聲調選填會停用一般混打。
func TestToneMarkKeysFollowMixedInputAndLayout(t *testing.T) {
	for _, tc := range []struct {
		flags int
		want  string
	}{
		{0, "true"}, {ipcMixedInput, "false"}, {ipcEtenLayout | ipcMixedInput, "false"}, {ipcToneOptional | ipcMixedInput, "true"},
	} {
		e := newEngineIPC(t, tc.flags)
		if got := e.info()["tone_mark_keys"]; got != tc.want {
			t.Errorf("設定 %d 的 tone_mark_keys = %q，預期 %q", tc.flags, got, tc.want)
		}
	}
}

func TestOpenSessionCarriesToneless(t *testing.T) {
	plain := newEngineIPC(t, 0).info()
	mixed := newEngineIPC(t, ipcMixedInput).info()
	e := newEngineIPC(t, ipcToneOptional|ipcMixedInput)
	optional := e.info()
	if plain["toneless"] != "false" || optional["toneless"] != "true" ||
		plain["idle_keys"] != optional["idle_keys"] || plain["idle_keys"] == mixed["idle_keys"] {
		t.Fatalf("聲調選填與一般混打的閒置鍵不符 %v %v %v", plain, mixed, optional)
	}
	id := e.open(proto.ModeZhuyin)
	e.key(id, "j")
	e.key(id, "i")
	if s := e.key(id, "Enter"); s.Commit != "我" {
		t.Fatalf("聲調選填應可省略三聲 %+v", s)
	}
}

// #183：許氏的數字交還應用程式，關閉 Emoji 後等號也交還。
func TestIdleKeysFollowLayout(t *testing.T) {
	if keys := newEngineIPC(t, 0).info()["idle_keys"]; !strings.Contains(keys, "1") || !strings.Contains(keys, "=") {
		t.Fatalf("標準排列 %q", keys)
	}
	if keys := newEngineIPC(t, ipcHsuLayout).info()["idle_keys"]; strings.ContainsAny(keys, "0123456789") || !strings.Contains(keys, "a") || !strings.Contains(keys, ",") {
		t.Fatalf("許氏排列 %q", keys)
	}
	e := newEngineIPC(t, ipcHsuLayout|ipcNoEmoji)
	if strings.Contains(e.info()["idle_keys"], "=") || e.key(e.open(proto.ModeZhuyin), "=").Handled {
		t.Fatal("關閉 Emoji 後等號應交還應用程式")
	}
}

// #300：開啟提示時先擋下沒有對應字的聲調，再按一次就留下原樣注音。
func TestZhuyinErrorHintReachesSessions(t *testing.T) {
	for _, tc := range []struct {
		flags int
		text  string
		bell  bool
	}{{0, "ㄏㄟ", true}, {ipcNoErrorHint, "ㄏㄟˊ", false}} {
		e := newEngineIPC(t, tc.flags)
		id := e.open(proto.ModeZhuyin)
		e.key(id, "c")
		e.key(id, "o")
		if s := e.key(id, "6"); s.Text() != tc.text || s.Bell != tc.bell {
			t.Fatalf("提示 %v，預期 %q，收到 %+v", tc.bell, tc.text, s)
		}
		raw := frame(t, e.conn, ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &proto.Request{Type: proto.Key, Key: "6"}})
		var r ipc.Reply
		if err := json.Unmarshal(raw, &r); err != nil || !r.OK || r.Snapshot == nil || tc.bell && r.Snapshot.Text() != "ㄏㄟˊ" || bytes.Contains(raw, []byte(`"bell"`)) {
			t.Fatalf("再按一次聲調不應有提示 %s", raw)
		}
	}
}

// #297：關閉學習時仍應送出相同的字，交接後不應新增個人資料。
func TestNoLearningReachesSessions(t *testing.T) {
	for _, flags := range []int{0, ipcNoLearning} {
		p := startIPC(t, toyPack(t), flags)
		c := p.dial(p.current)
		id := p.call(c, ipc.OpOpen).Session
		if s := p.typeAt(c, id, "t \n"); s.Commit != "吃" {
			t.Fatalf("設定 %d 送出 %q", flags, s.Commit)
		}
		if !p.call(c, ipc.OpDrain).OK {
			t.Fatal("交接失敗")
		}
		p.wait()
		raw, err := os.ReadFile(p.user)
		if flags == ipcNoLearning {
			if !os.IsNotExist(err) {
				t.Fatalf("關閉學習時產生個人檔 %s %v", raw, err)
			}
			continue
		}
		var store struct{ Total float64 }
		if err != nil || json.Unmarshal(raw, &store) != nil || store.Total == 0 {
			t.Fatalf("開啟學習時未保存次數 %s %v", raw, err)
		}
	}
}
