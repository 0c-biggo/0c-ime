//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func spacingFlags(latin, digits bool) int {
	flags := 0
	if latin {
		flags |= ipcLatinSpace
	}
	if digits {
		flags |= ipcDigitSpace
	}
	return flags
}

func spaceSession(t *testing.T, flags int) *sessionBox {
	t.Helper()
	return mixedDataBox(t, englishBoundaryData(t), flags|ipcMixedInput, true, "")
}

func simplifiedSpaceBox(t *testing.T, flags int) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.CandidateLayout = "grid"
	s := openStyledBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		for _, e := range []struct {
			w, r string
			p    float64
		}{
			{"計畫", "ㄐㄧˋ ㄏㄨㄚˋ", 1e-3}, {"計", "ㄐㄧˋ", 1e-4}, {"畫", "ㄏㄨㄚˋ", 1e-4},
			{"臺灣", "ㄊㄞˊ ㄨㄢ", 1e-3}, {"台", "ㄊㄞˊ", 1e-4}, {"灣", "ㄨㄢ", 1e-4},
		} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		return lex, sys
	}, flags|ipcHideEquals, p)
	if snap := s.send(proto.Request{Type: proto.OutputSimplified, On: true}); !snap.OutputSimplified {
		t.Fatal(snap)
	}
	return s
}

// 中英混打：組字區照打的顯示，送出時才補；關閉時跟以前一樣。
func TestCJKLatinSpaceInMixedInput(t *testing.T) {
	for _, tc := range []struct{ keys, off, on string }{
		{"hellosu3cl3", "hello你好", "hello 你好"},
		{"ji3hellosu3", "我hello你", "我 hello 你"},
		{"ji3hello su3", "我hello 你", "我 hello 你"},
		{"ji3hello worldsu3", "我hello world你", "我 hello world 你"},
		{"apisu3", "api你", "api 你"},
		{"ji3", "我", "我"},
		{"hello", "hello", "hello"},
	} {
		for _, on := range []bool{false, true} {
			s := spaceSession(t, spacingFlags(on, false))
			snap := s.typeKeys(tc.keys)
			if snap.Text() != tc.off {
				t.Fatalf("%q 開關 %v：組字區照打的顯示 %q，要 %q", tc.keys, on, snap.Text(), tc.off)
			}
			want := map[bool]string{false: tc.off, true: tc.on}[on]
			if got := s.key(proto.KeyEnter).Commit; got != want {
				t.Errorf("%q 開關 %v：送出 %q，要 %q", tc.keys, on, got, want)
			}
		}
	}
}

// 全形標點旁不補：Ctrl＋, 打的「，」與 Shift＋, 的全形逗號。
func TestCJKLatinSpaceSkipsFullWidthPunctuation(t *testing.T) {
	for _, comma := range []string{proto.KeyCtrlComma, "<"} {
		s := spaceSession(t, ipcLatinSpace)
		s.typeKeys("ji3hello")
		s.key(comma)
		s.typeKeys("su3")
		if got := s.key(proto.KeyEnter).Commit; got != "我 hello，你" {
			t.Errorf("%s：送出 %q", comma, got)
		}
	}
}

// 一般模式（沒開中英混打）：組字中切到英文打的字母跟組字一起送出，交界一樣補。
func TestCJKLatinSpaceWithEnglishModeInsideComposition(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := openBox(t, sessiontest.Basic, spacingFlags(on, false))
		s.reading("ㄨㄛˇ")
		s.send(proto.Request{Type: proto.Toggle})
		s.typeKeys("API")
		s.send(proto.Request{Type: proto.Toggle})
		s.reading("ㄒㄧㄤˇ")
		want := map[bool]string{false: "我API想", true: "我 API 想"}[on]
		if snap := s.key(proto.KeyEnter); snap.Commit != want {
			t.Errorf("開關 %v：送出 %q，要 %q", on, snap.Commit, want)
		}
	}
	// 沒在組字時英文直接交給應用程式，引擎看不到，不補（L1）。
	s := openBox(t, sessiontest.Basic, ipcLatinSpace)
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key("a"); snap.Handled || snap.Commit != "" {
		t.Fatalf("英文模式沒在組字時照舊交還應用程式：%+v", snap)
	}
}

// 英文模式開了自動補字：組字中切過去打的英文字跟前面的組字一起送出，也補。
func TestCJKLatinSpaceWithEnglishAutocomplete(t *testing.T) {
	s := mixedDataBox(t, englishBoundaryData(t), ipcLatinSpace|ipcAutocomplete, true, "")
	s.reading("ㄨㄛˇ")
	s.send(proto.Request{Type: proto.Toggle})
	s.typeKeys("hello")
	if got := s.key(proto.KeyEnter).Commit; got != "我 hello" {
		t.Fatalf("送出 %q", got)
	}
}

// Shift＋字母送出組字再打那個字母（風格「Shift＋字母：送出組字」）是同一次送出，交界也補。
func TestCJKLatinSpaceWithShiftLetterCommit(t *testing.T) {
	p := basicStyle()
	p.Rules.ShiftLetter = "commit"
	s := openStyledBox(t, sessiontest.Basic, ipcLatinSpace, p)
	s.reading("ㄨㄛˇ")
	if snap := s.key("A"); !snap.Handled || snap.Commit != "我 A" {
		t.Fatalf("Shift＋A：%+v", snap)
	}
}

// 輸出簡體字：轉換後的漢字一樣補，讀音決定的簡體寫法不受影響。
func TestCJKLatinSpaceWithSimplifiedOutput(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := simplifiedSpaceBox(t, spacingFlags(on, false))
		s.reading("ㄐㄧˋ ㄏㄨㄚˋ")
		s.send(proto.Request{Type: proto.Toggle})
		s.typeKeys("OK")
		s.send(proto.Request{Type: proto.Toggle})
		s.reading("ㄊㄞˊ ㄨㄢ")
		want := map[bool]string{false: "计划OK台湾", true: "计划 OK 台湾"}[on]
		if got := s.key(proto.KeyEnter).Commit; got != want {
			t.Errorf("開關 %v：送出 %q，要 %q", on, got, want)
		}
	}
}

// 私人欄位（密碼等）照原樣送出。
func TestCJKLatinSpaceSkipsPrivateFields(t *testing.T) {
	s := spaceSession(t, ipcLatinSpace)
	for _, k := range "ji3hello" {
		s.send(proto.Request{Type: proto.Key, Key: string(k), Private: true})
	}
	if got := s.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter, Private: true}).Commit; got != "我hello" {
		t.Fatalf("私人欄位：%q", got)
	}
	// 下一段不是私人欄位就照設定補。
	s.typeKeys("ji3hello")
	if got := s.key(proto.KeyEnter).Commit; got != "我 hello" {
		t.Fatalf("回到一般欄位：%q", got)
	}
}

// 符號表直接送出的組字（含換行的片語連同前面的組字）跟 Enter 送出一樣補，同輸出簡體字；片語內部照原樣
// （#365，cjk_space_phrase_test.go），前面的組字跟片語相接的地方照補。
func TestCJKLatinSpaceWithPaletteDirectCommit(t *testing.T) {
	s := paletteSession(t, ipcLatinSpace)
	addSpacingPhrases(t, s, "OK\n好")
	s.reading("ㄨㄛˇ")
	s.key("=")
	if snap := s.key(proto.KeyBackTab); snap.Candidates == nil || snap.Candidates.Kind != "phrases" {
		t.Fatalf("我的片語：%+v", snap.Candidates)
	}
	if snap := s.key("1"); snap.Commit != "我 OK\n好" {
		t.Fatalf("含換行的片語連同組字直接提交：%+v", snap)
	}
}

// 學習跟沒開時完全一樣（用補空格前的文字），前文確認照常：外殼比對的是補過空格的 Commit，引擎記的末詞不變。
func TestCJKLatinSpaceKeepsLearningAndDocumentContext(t *testing.T) {
	// 只有「你好」之後會聯想到「嗎」，透過確認後的聯想檢查實際記下的末詞。
	lex, sys, words := sessiontest.EnglishBoundary()
	sys.SetBi("你好", "嗎", 0.9)
	data := mixedData(t, lex, sys, words)
	var stores [2]string
	for i, on := range []bool{false, true} {
		s := mixedDataBox(t, data, ipcMixedInput|spacingFlags(on, false), true, "")
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		s.typeKeys("ji3hellosu3cl3")
		snap := s.key(proto.KeyEnter)
		want := map[bool]string{false: "我hello你好", true: "我 hello 你好"}[on]
		if snap.Commit != want || snap.ContextID == 0 {
			t.Fatalf("開關 %v：%q 前文代號 %d", on, snap.Commit, snap.ContextID)
		}
		s.engine.advance(s.engine.conn)
		stores[i] = string(dataRead(t, filepath.Dir(s.engine.user), "user.json"))
		s.send(proto.Request{Type: proto.Context, On: true, ContextID: snap.ContextID})
		if got := snapCandidates(s.send(proto.Request{Type: proto.Predict})); !slices.Equal(got, []string{"嗎"}) {
			t.Fatalf("開關 %v：確認「你好」後的聯想 %q", on, got)
		}
	}
	if stores[0] != stores[1] {
		t.Fatalf("補空格不能改變學到的東西：\n%s\n%s", stores[0], stores[1])
	}
}
