//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func pickText(t *testing.T, s *sessionBox, text string) proto.Snapshot {
	t.Helper()
	if c := s.last.Candidates; c != nil {
		for _, item := range c.Items {
			if item.Text == text {
				return s.send(proto.Request{Type: proto.Select, Index: item.ID})
			}
		}
	}
	t.Fatalf("候選沒有 %q，收到 %+v", text, s.last.Candidates)
	return proto.Snapshot{}
}

func TestAutomaticMixedChineseEnglishChinese(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ji3hellot ", "我hello吃"},
		{"helloji3", "hello我"},
		{"ji3hello worldji3", "我hello world我"},
		{"ji3Hello API ji3", "我Hello API 我"},
		{"ji3", "我"}, {"t ", "吃"}, {"a86z06", "麻煩"},
	} {
		s := mixedSession(t)
		s.typeKeys(tc.keys)
		snap := s.key(proto.KeyEnter)
		if snap.Commit != tc.want || snap.Text() != "" || !snap.Handled {
			t.Errorf("%q: %+v want %q", tc.keys, snap, tc.want)
		}
	}
}

func TestMixedRawKeysSurviveTyposAndIdentifiers(t *testing.T) {
	for _, raw := range []string{"recieve", "hellp", "helllo", "someNewName", "foo_bar123", "https://example.com/a?q=1", "C:\\Users\\kevin", "123456", "hello😀", "hello中文", strings.Repeat("x", 180)} {
		s := mixedSession(t)
		s.typeKeys(raw)
		if snap := s.key(proto.KeyEnter); snap.Commit != raw {
			t.Errorf("%s -> %s", raw, snap.Commit)
		}
	}
}

func TestMixedCompletionCorrectionAndUndo(t *testing.T) {
	for _, tc := range []struct{ raw, word string }{{"meet", "meeting"}, {"recieve", "receive"}, {"hellp", "hello"}} {
		s := mixedSession(t)
		s.typeKeys("ji3" + tc.raw)
		if snap := s.last; snap.SuggestedText() != "我"+tc.word {
			t.Fatalf("%s: %+v", tc.raw, snap)
		}
		if snap := s.key(proto.KeyTab); snap.Text() != "我"+tc.word || !snap.Handled {
			t.Fatalf("accept: %+v", snap)
		}
		if snap := s.key(proto.KeyEscape); snap.Text() != "我"+tc.raw {
			t.Fatalf("undo: %+v", snap)
		}
		s.key(proto.KeyTab)
		if snap := s.key(proto.KeyBackspace); snap.Text() != "我"+tc.raw {
			t.Fatalf("backspace undo: %+v", snap)
		}
		s.key(proto.KeyTab)
		if snap := s.key(proto.KeyEnter); snap.Commit != "我"+tc.word {
			t.Fatalf("commit: %+v", snap)
		}
		if st := s.learning(); st.Uni[tc.raw] != 0 || st.Uni[tc.word] != 0 {
			t.Fatal("prototype English must not poison Chinese learning")
		}
	}
}

func TestMixedCandidatesRetainRawAndTabDoesNotAccept(t *testing.T) {
	s := mixedSession(t)
	s.typeKeys("recieve")
	s.key(proto.KeyDown)
	before := s.last
	if before.Candidates == nil || len(before.Candidates.Items) == 0 || before.Candidates.Items[0].Text != "recieve" {
		t.Fatalf("raw candidate: %+v", before)
	}
	s.key(proto.KeyTab)
	if s.last.Text() != before.Text() {
		t.Fatal("candidate Tab accepted correction")
	}
	pickText(t, s, "receive")
	if snap := s.key(proto.KeyEscape); snap.Text() != "recieve" {
		t.Fatalf("candidate undo: %+v", snap)
	}
	s.key(proto.KeyDown)
	pickText(t, s, "recieve")
	if snap := s.key(proto.KeyEnter); snap.Commit != "recieve" {
		t.Fatal(snap.Commit)
	}
}

func TestMixedExplicitPhoneticAndLiteralAmbiguity(t *testing.T) {
	// One physical key can be kept literally or explicitly interpreted as ㄔ.
	s := mixedSession(t)
	s.typeKeys("t")
	s.key(proto.KeyDown)
	pickText(t, s, "t")
	if snap := s.key(" "); snap.Text() != "t " {
		t.Fatalf("explicit raw: %+v", snap)
	}
	s = mixedSession(t)
	s.typeKeys("t")
	s.key(proto.KeyDown)
	pickText(t, s, "ㄔ")
	if snap := s.key(" "); snap.Text() != "吃" {
		t.Fatalf("explicit phonetic: %+v", snap)
	}
	s = openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		lex.Add(lexicon.Entry{Surface: "誰", Reading: zhuyin.ParseReading("ㄕㄟ"), PRW: 1})
		return lex, sys
	}, ipcMixedInput)
	s.typeKeys("go")
	s.key(proto.KeyDown)
	pickText(t, s, "go")
	s.key(" ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "go " {
		t.Fatalf("English whitespace boundary: %+v", snap)
	}
	s.typeKeys("go")
	s.key(proto.KeyDown)
	pickText(t, s, "ㄕㄟ")
	if snap := s.key(" "); snap.Text() != "誰" {
		t.Fatalf("phonetic alternative for English word: %+v", snap)
	}
}

func TestMixedPendingEditsCancelAndManualMode(t *testing.T) {
	s := mixedSession(t)
	s.typeKeys("ji3hello")
	for range 5 {
		s.key(proto.KeyBackspace)
	}
	if snap := s.last; snap.Text() != "我" {
		t.Fatalf("raw backspace: %+v", snap)
	}
	s.typeKeys("hello")
	s.key(proto.KeyLeft)
	s.key(proto.KeyBackspace)
	if snap := s.key(proto.KeyEnter); snap.Commit != "我helo" {
		t.Fatalf("edit literal: %+v", snap)
	}
	s = mixedSession(t)
	s.typeKeys("ji3t ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.typeKeys("hello")
	if snap := s.last; snap.Text() != "我hello吃" || snap.Cursor.Rune != 6 {
		t.Fatalf("middle: %+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "我hello吃" {
		t.Fatal(snap.Commit)
	}
	s = mixedSession(t)
	s.typeKeys("hello")
	s.send(proto.Request{Type: proto.Toggle})
	s.typeKeys(" 123")
	if snap := s.key(proto.KeyEnter); snap.Commit != "hello 123" || snap.Mode != proto.ModeEnglish {
		t.Fatalf("manual mode: %+v", snap)
	}
	s.send(proto.Request{Type: proto.Toggle})
	s.typeKeys("meet")
	s.key(proto.KeyTab)
	s.send(proto.Request{Type: proto.Cancel})
	if s.composing() || s.learning().Total != 0 {
		t.Fatal("cancel must clear all pending input without learning")
	}
	if s.key(proto.KeyTab).Handled {
		t.Fatal("idle Tab must reach app")
	}
}

func TestMixedOffPreservesLegacyKeys(t *testing.T) {
	s := newSession(t)

	if s.key("A").Handled {
		t.Fatal("disabled must not intercept idle English")
	}
	if snap := s.typeKeys("ji3"); snap.Text() != "我" {
		t.Fatalf("phonetic keys: %+v", snap)
	}
	s.send(proto.Request{Type: proto.Toggle})
	s.typeKeys("hello")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我hello" {
		t.Fatalf("manual mix: %+v", snap)
	}
}

func TestMixedRestorePendingZhuyinAfterKeypadDigits(t *testing.T) {
	s := mixedSession(t)
	s.typeKeys("ji")
	for _, k := range []string{"KP1", "KP2", "KP3"} {
		s.key(k)
	}
	for range 3 {
		s.key(proto.KeyBackspace)
	}
	if snap := s.key("3"); snap.Text() != "我" {
		t.Fatalf("pending restoration: %+v", snap)
	}
}

// 中英混打的英文在組字最後時，→ 同 Tab 接受往後補的補全（我meet → 我meeting）；拼字修正仍只有 Tab 能接受。
func TestMixedRightArrowAcceptsCompletionAtEnd(t *testing.T) {
	s := mixedSession(t)
	if snap := s.typeKeys("ji3meet"); snap.SuggestedText() != "我meeting" {
		t.Fatalf("應有補全建議：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); !snap.Handled || snap.Text() != "我meeting" {
		t.Fatalf("→ 沒有接受補全：%+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "我meeting" {
		t.Fatalf("送出 %+v", snap)
	}

	s = mixedSession(t)
	if snap := s.typeKeys("ji3recieve"); snap.SuggestedText() != "我receive" {
		t.Fatalf("應有拼字修正：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); snap.Text() != "我recieve" {
		t.Fatalf("→ 接受了拼字修正：%+v", snap)
	}

	// 游標不在最後時 → 是移游標。
	s = mixedSession(t)
	s.typeKeys("meet")
	s.key(proto.KeyHome)
	if snap := s.key(proto.KeyRight); snap.Text() != "meet" {
		t.Fatalf("→ 不在句尾卻接受了補全：%+v", snap)
	}
}

// 非 ASCII 可見字元只有在組字中才攔下，原始按鍵可由 Enter 一次送出。
func TestUnicodeKeyDuringComposition(t *testing.T) {
	for _, k := range []string{"中", "𠀀", "😀", "é", "。", "\u0301"} {
		s := mixedSession(t)
		if v := s.key(k); v.Handled || v.Text() != "" {
			t.Fatalf("閒置 %q %+v", k, v)
		}
		s.typeKeys("hello")
		if v := s.key(k); !v.Handled || v.Text() != "hello"+k || v.Commit != "" {
			t.Fatalf("混打 %q %+v", k, v)
		}
		if v := s.key(proto.KeyEnter); v.Commit != "hello"+k {
			t.Fatalf("提交 %q %+v", k, v)
		}
	}
	s := newSession(t)
	s.typeKeys("ji3vu")
	for _, k := range []string{"\u0085", "\u00a0", "\u200d", "\u3000", "\ue000", "中文", "👋🏽"} {
		if v := s.key(k); v.Handled || v.Text() != "我ㄒㄧ" {
			t.Fatalf("不應當成單一可見字元 %q %+v", k, v)
		}
	}
	if v := s.key("😀"); !v.Handled || v.Text() != "我ㄒㄧ😀" {
		t.Fatalf("注音暫存後輸入 %+v", v)
	}
	if v := s.key(proto.KeyBackspace); v.Text() != "我ㄒㄧ" || unfinished(v) != "ㄒㄧ" {
		t.Fatalf("退格後還原暫存 %+v", v)
	}
	s.send(toEnglish)
	if v := s.key("中"); !v.Handled || v.Text() != "我中" {
		t.Fatalf("英文模式組字中 %+v", v)
	}
}

// 成對括號裡打英文時游標停在右括號前（Q/(4pi eps｜)）。後面只剩右括號、右引號時 → 同句尾接受補全，
// 再按一次才往右移出括號；後面還有其他字時 → 照舊是移游標。中文後面的括號是全形，英文後面的是半形。
func TestMixedRightArrowAcceptsCompletionBeforeClosers(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"ji3()", "我（meeting）"}, {"Q/()", "Q/(meeting)"}, {"Q/(())", "Q/(（meeting）)"}, {"Q/([])", "Q/(「meeting」)"},
	} {
		s := mixedSession(t)
		s.typeKeys(tc.keys)
		closers := (len(tc.keys) - 2) / 2
		if tc.keys[0] == 'j' {
			closers = 1
		}
		for range closers {
			s.key(proto.KeyLeft)
		}
		at := len([]rune(tc.want)) - closers
		if snap := s.typeKeys("meet"); snap.SuggestedText() != tc.want {
			t.Fatalf("%q 應有補全建議：%+v", tc.keys, snap)
		}
		snap := s.key(proto.KeyRight)
		if !snap.Handled || snap.Text() != tc.want || snap.Cursor.Rune != at {
			t.Fatalf("%q → 沒有接受補全：%+v", tc.keys, snap)
		}
		if snap = s.key(proto.KeyRight); snap.Text() != tc.want || snap.Cursor.Rune != at+1 {
			t.Fatalf("%q 收下後 → 應移出括號：%+v", tc.keys, snap)
		}
		if snap = s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Fatalf("送出 %+v", snap)
		}
	}

	// 右括號後面還有字：不是句尾。
	s := mixedSession(t)
	s.typeKeys("Q/()x")
	s.key(proto.KeyLeft)
	s.key(proto.KeyLeft)
	s.typeKeys("meet")
	if snap := s.key(proto.KeyRight); snap.Text() != "Q/(meet)ㄌ" || snap.Cursor.Rune != 8 {
		t.Fatalf("→ 不在句尾卻接受了補全：%+v", snap)
	}

	// 拼字修正會改已打的字，沒開「→ 也接受改字建議」時仍只有 Tab 能接受。
	s = mixedSession(t)
	s.typeKeys("ji3()")
	s.key(proto.KeyLeft)
	if snap := s.typeKeys("recieve"); snap.SuggestedText() != "我（receive）" {
		t.Fatalf("應有拼字修正：%+v", snap)
	}
	if snap := s.key(proto.KeyRight); snap.Text() != "我（recieve）" {
		t.Fatalf("→ 接受了拼字修正：%+v", snap)
	}
}
