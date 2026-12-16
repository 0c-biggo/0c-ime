//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestMicrosoftIdleKeysDoNotClaimRawHalfwidthPunctuation(t *testing.T) {
	p, _ := inputstyle.Get("microsoft")
	e := styledEngine(t, 0, p)
	if strings.ContainsAny(e.info()["idle_keys"], "\\'\"<>?") {
		t.Fatalf("TestKeyDown must not claim halfwidth pass-through keys: %q", e.info()["idle_keys"])
	}
	if !strings.Contains(e.info()["idle_keys"], "`") {
		t.Fatal("the prefix must still reach the core")
	}
}

// #210：Shift＋字母打小寫時，沒在組字的大寫字母也由核心吃下改成小寫；Windows 的 TestKeyDown 照 idle_keys 決定。
func TestShiftLetterLowerClaimsIdleUppercase(t *testing.T) {
	p, _ := inputstyle.Get("0c")
	e := styledEngine(t, 0, p)
	if strings.ContainsAny(e.info()["idle_keys"], "AZ") {
		t.Fatalf("預設 Shift＋字母交還應用程式：%q", e.info()["idle_keys"])
	}
	p.Rules.ShiftLetter = "lower"
	e = styledEngine(t, 0, p)
	if !strings.Contains(e.info()["idle_keys"], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		t.Fatalf("小寫規則要吃大寫字母：%q", e.info()["idle_keys"])
	}
	id := e.open(proto.ModeZhuyin)
	if snap := e.key(id, "Q"); !snap.Handled || snap.Commit != "q" {
		t.Fatalf("閒置的 Shift＋Q：%+v", snap)
	}
}

func TestStyleWidthIsolatedAcrossEngineSessions(t *testing.T) {
	p, _ := inputstyle.Get("microsoft")
	e := styledEngine(t, ipcSharedMode|ipcStartEnglish, p)
	a, b := e.open(proto.ModeEnglish), e.open(proto.ModeEnglish)
	e.do(a, proto.Request{Type: proto.Mode, On: true})
	e.key(a, proto.KeyShiftSpace)
	if snap := e.key(a, "a"); snap.Commit != "ａ" || !snap.FullWidth || snap.Mode != proto.ModeEnglish {
		t.Fatalf("wide session: %+v", snap)
	}
	if snap := e.key(b, "a"); snap.Handled || snap.FullWidth || snap.Mode != proto.ModeEnglish {
		t.Fatalf("width leaked through shared language mode: %+v", snap)
	}
	e.do(a, proto.Request{Type: proto.Cancel})
	if snap := e.key(a, "1"); snap.Commit != "１" || !snap.FullWidth || snap.Mode != proto.ModeEnglish {
		t.Fatalf("reset lost width or mode: %+v", snap)
	}
	e.do(a, proto.Request{Type: proto.Toggle})
	e.key(a, "t")
	e.key(a, " ")
	if snap := e.do(a, proto.Request{Type: proto.Commit}); snap.Commit != "吃" || snap.Mode != proto.ModeZhuyin || !snap.FullWidth {
		t.Fatalf("focus commit changed mode or width: %+v", snap)
	}
	e.close(a)
	c := e.open(proto.ModeZhuyin)
	if snap := e.do(c, proto.Request{Type: proto.Display, Columns: 1}); snap.FullWidth {
		t.Fatalf("new session inherited old width: %+v", snap)
	}
}

func TestStylesAreCopiedAndCapsRemainLocal(t *testing.T) {
	p, _ := inputstyle.Get("mcbopomofo")
	e := styledEngine(t, ipcSharedMode, p)
	a := e.open(proto.ModeZhuyin)
	b := e.open(proto.ModeZhuyin)
	e.do(a, proto.Request{Type: proto.CapsLock, On: true})
	if snap := e.key(a, "a"); snap.Commit != "a" || !snap.CapsEnglish || snap.Mode != proto.ModeEnglish {
		t.Fatalf("McBopomofo lowercase route: %+v", snap)
	}
	if snap := e.key(a, "A"); !snap.Handled || snap.Commit != "A" {
		t.Fatalf("shell-normalized Caps+Shift must commit uppercase: %+v", snap)
	}
	if snap := e.do(b, proto.Request{Type: proto.Display, Columns: 1}); snap.Mode != proto.ModeZhuyin || snap.CapsLock {
		t.Fatalf("temporary caps leaked: %+v", snap)
	}
	// C 的設定隨服務啟動套用。切換設定後的新服務與舊輸入框同時存活。
	zero, _ := inputstyle.Get("0c")
	zero.Behavior.CapsLockEnglish = true
	next := styledEngine(t, ipcSharedMode, zero)
	id := next.open(proto.ModeZhuyin)
	next.do(id, proto.Request{Type: proto.CapsLock, On: true})
	if snap := next.key(id, "a"); snap.Handled {
		t.Fatalf("new 0c session inherited lowercase profile: %+v", snap)
	}
	if snap := e.do(a, proto.Request{Type: proto.CapsLock, On: false}); snap.Mode != proto.ModeZhuyin || snap.CapsEnglish {
		t.Fatalf("temporary mode did not restore: %+v", snap)
	}
}

func TestStylePrefixCannotCrossFocusOrMode(t *testing.T) {
	p, _ := inputstyle.Get("microsoft")
	e := styledEngine(t, 0, p)
	a, b := e.open(proto.ModeZhuyin), e.open(proto.ModeZhuyin)
	e.key(a, "`")
	if n := e.info()["composing"]; n != "1" {
		t.Fatalf("prefix must count as composition, got %s", n)
	}
	if snap := e.do(a, proto.Request{Type: proto.Commit}); snap.Commit != "`" || snap.Text() != "" {
		t.Fatalf("focus commits displayed prefix exactly once: %+v", snap)
	}
	if snap := e.do(a, proto.Request{Type: proto.Commit}); snap.Commit != "" {
		t.Fatalf("duplicate focus commit: %+v", snap)
	}
	e.do(b, proto.Request{Type: proto.Mode, On: true})
	if snap := e.key(b, ","); snap.Handled {
		t.Fatalf("prefix leaked to next field: %+v", snap)
	}
	for _, op := range []proto.Request{{Type: proto.Key, Key: proto.KeyEscape}, {Type: proto.Cancel}, {Type: proto.Mode, On: true}} {
		e.do(a, proto.Request{Type: proto.Mode, On: false})
		e.key(a, "`")
		if snap := e.do(a, op); snap.Text() != "" || snap.Commit != "" {
			t.Fatalf("prefix cancellation %+v: %+v", op, snap)
		}
		if n := e.info()["composing"]; n != "0" {
			t.Fatalf("stale prefix after %+v", op)
		}
	}
}

func TestStyleHorizontalCandidateColumnsSurviveDisplayNegotiation(t *testing.T) {
	for _, size := range []int{9, 10} {
		p, _ := inputstyle.Get("chewing")
		p.Rules.CandidatePageSize = size
		p.Behavior.CandidateCursor = "after"
		e := styledEngine(t, 0, p)
		id := e.open(proto.ModeZhuyin)
		e.do(id, proto.Request{Type: proto.Display, Columns: 10})
		e.key(id, "t")
		e.key(id, " ")
		snap := e.do(id, proto.Request{Type: proto.Candidates})
		if snap.Candidates == nil || snap.Candidates.Columns != size {
			t.Fatalf("horizontal page %d: %+v", size, snap)
		}
		// UI reports the available width, including a restored horizontal row.
		e.do(id, proto.Request{Type: proto.Display, Columns: 5})
		snap = e.do(id, proto.Request{Type: proto.Display, Columns: 10})
		if snap.Candidates == nil || snap.Candidates.Columns != size {
			t.Fatalf("display still clamped to grid: %+v", snap)
		}
		snap = e.key(id, proto.KeyRight)
		if snap.Candidates == nil || snap.Candidates.Highlight != 1 {
			t.Fatalf("horizontal navigation changed: %+v", snap)
		}
	}
}

// 客戶的設定（我的原有設定、標準排列、Shift＋空白切全形，#278）：@ # * + 與數字鍵盤都要打全形，
// 注音鍵與標點照舊；閒置的聲調鍵照半形時的答案。
func TestIdleKeysFullWidthLegacyStandard(t *testing.T) {
	p, _ := inputstyle.Get("0c")
	p.Rules.ShiftSpace = "fullwidth"
	e := styledEngine(t, 4, p)
	keys := e.info()["idle_keys_full_width"]
	for _, k := range "@#$%*+=|ABZjm,.;[" {
		if !strings.ContainsRune(keys, k) {
			t.Errorf("全形時 %q 要由引擎處理：%q", k, keys)
		}
	}
	for _, r := range e.info()["idle_keys"] {
		if !strings.ContainsRune(keys, r) {
			t.Errorf("半形會處理的 %q 全形也要處理：%q", r, keys)
		}
	}
	id := e.open(proto.ModeZhuyin)
	e.key(id, proto.KeyShiftSpace)
	for k, want := range map[string]string{"@": "＠", "*": "＊", "#": "＃", "+": "＋", "KP1": "１", "KP*": "＊"} {
		if snap := e.key(id, k); !snap.Handled || snap.Commit != want {
			t.Errorf("全形 %q：%+v", k, snap)
		}
	}
}

// #258：設定「Shift＋符號打半形」由引擎帶給每個 session；沒在組字時這些鍵交還應用程式，
// idle_keys 不能再列（Windows 的 TestKeyDown 照它決定要不要吃）。未按 Shift 的 [ ] 照舊。
func TestShiftSymbolHalfwidthReachesSessionsAndIdleKeys(t *testing.T) {
	e := newEngineIPC(t, 0)
	keys := e.info()["idle_keys"]
	if !strings.ContainsAny(keys, "(){}:") {
		t.Fatalf("預設 Shift 符號由核心打全形：%q", keys)
	}
	p, _ := inputstyle.Get("0c")
	e = styledEngine(t, ipcShiftHalf, p)
	keys = e.info()["idle_keys"]
	if strings.ContainsAny(keys, "(){}:?!~&^_") {
		t.Fatalf("Shift＋符號打半形時不能吃半形就是鍵帽字元的閒置 Shift 符號：%q", keys)
	}
	if !strings.Contains(keys, "<") || !strings.Contains(keys, ">") || !strings.Contains(keys, "\"") {
		t.Fatalf("< > \" 由核心送出半形 , . ;，閒置時也要吃：%q", keys)
	}
	if !strings.Contains(keys, "[") || !strings.Contains(keys, "`") {
		t.Fatalf("[ 與 ` 照舊由核心處理：%q", keys)
	}
	id := e.open(proto.ModeZhuyin)
	if snap := e.key(id, "("); snap.Handled {
		t.Fatalf("閒置的 ( 交還應用程式：%+v", snap)
	}
	if snap := e.key(id, "<"); !snap.Handled || snap.Commit != "," {
		t.Fatalf("閒置的 Shift＋, 直接送出半形逗號：%+v", snap)
	}
	if snap := e.key(id, "["); !snap.Handled || snap.Text() != "「" {
		t.Fatalf("[ 照舊打「：%+v", snap)
	}
	if snap := e.key(id, "("); !snap.Handled || snap.Text() != "「(" {
		t.Fatalf("組字中的 ( 是半形：%+v", snap)
	}
}

func TestAllSymbolsHalfwidthCtrlComma(t *testing.T) {
	p, _ := inputstyle.Get("0c")
	e := styledEngine(t, ipcShiftHalf|ipcAllHalf, p)
	id := e.open(proto.ModeZhuyin)
	e.key(id, proto.KeyCtrlComma)
	if snap := e.key(id, "["); snap.Text() != "，[" {
		t.Fatalf("Ctrl＋, 打全形、[ 打半形：%+v", snap)
	}
}

// #273：設定「中英文之間自動加空格」由引擎帶給之後開的每個 session；關閉時送出的文字照舊。
func TestCJKLatinSpaceReachesSessions(t *testing.T) {
	for _, on := range []bool{false, true} {
		e := newEngineIPC(t, btoi(on)*ipcLatinSpace)
		id := e.open(proto.ModeZhuyin)
		e.key(id, "t")
		e.key(id, " ") // 吃
		e.do(id, proto.Request{Type: proto.Toggle})
		for _, k := range "OK" {
			e.key(id, string(k))
		}
		want := map[bool]string{false: "吃OK", true: "吃 OK"}[on]
		if snap := e.key(id, proto.KeyEnter); snap.Commit != want {
			t.Fatalf("開關 %v：送出 %q，要 %q", on, snap.Commit, want)
		}
	}
}
