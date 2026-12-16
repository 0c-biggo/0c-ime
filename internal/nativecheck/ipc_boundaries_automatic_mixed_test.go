//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #58: common English words must not steal a reachable first-tone reading.
func TestMixedFirstToneEnglishCollisions(t *testing.T) {
	for _, tc := range []struct{ raw, reading, word, completion string }{
		{"up", "ㄧㄣ", "音", "update"}, {"co", "ㄏㄟ", "黑", "code"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			lex, sys := sessiontest.Basic()
			lex.Add(lexicon.Entry{Surface: tc.word, Reading: zhuyin.ParseReading(tc.reading), PRW: 1})
			data := mixedData(t, lex, sys, []english.Word{{Text: tc.raw, Weight: 100}, {Text: tc.completion, Weight: 50}})
			fresh := func() *sessionBox { return mixedDataBox(t, data, ipcMixedInput, false, "") }
			s := fresh()
			if snap := s.typeKeys(tc.raw); snap.Text() != tc.reading || snap.SuggestionEdit != nil {
				t.Fatalf("pending reading: %+v", snap)
			}
			s.key(proto.KeyBackspace)
			if snap := s.key(tc.raw[1:]); snap.Text() != tc.reading {
				t.Fatalf("retyped reading: %+v", snap)
			}
			if snap := s.key(" "); snap.Text() != tc.word {
				t.Fatalf("first tone: %+v", snap)
			}
			if snap := s.key(proto.KeyEnter); snap.Commit != tc.word {
				t.Fatalf("Chinese commit: %+v", snap)
			}
			if len(s.englishRecords().English) != 0 {
				t.Fatal("phonetic keys learned as English")
			}
			s = fresh()
			s.typeKeys(tc.raw)
			s.key(proto.KeyDown)
			pickText(t, s, tc.raw)
			s.key(" ")
			if snap := s.key(proto.KeyEnter); snap.Commit != tc.raw+" " {
				t.Fatalf("explicit English: %+v", snap)
			}
			for _, suffix := range []string{tc.completion[len(tc.raw):], "://example.com", "_name", "/path"} {
				s = fresh()
				s.typeKeys(tc.raw + suffix)
				if snap := s.key(proto.KeyEnter); snap.Commit != tc.raw+suffix {
					t.Fatalf("English continuation %q: %+v", suffix, snap)
				}
			}
			s = fresh()
			s.typeKeys(tc.raw)
			s.key(proto.KeyDown)
			pickText(t, s, tc.raw)
			if snap := s.key(proto.KeyTab); snap.Text() != tc.completion {
				t.Fatalf("explicit English completion: %+v", snap)
			}
			if snap := s.key(proto.KeyEscape); snap.Text() != tc.raw {
				t.Fatalf("English completion undo: %+v", snap)
			}
			s = fresh()
			s.typeKeys("ji3" + tc.raw + " ji3")
			if snap := s.key(proto.KeyEnter); snap.Commit != "我"+tc.word+"我" {
				t.Fatalf("Chinese context: %+v", snap)
			}
		})
	}
}

// #59: a complete English word keeps its space; only an unseparated tail
// (helloji␣) or a whole first-tone reading (up␣) becomes Chinese.
func TestMixedCompleteEnglishWordKeepsSpace(t *testing.T) {
	lex, sys := sessiontest.Basic()
	var words []english.Word
	for _, w := range []string{"hello", "hell", "thank", "than", "you", "yo", "open", "ope", "the", "door", "see", "up"} {
		words = append(words, english.Word{Text: w, Weight: 100})
	}

	for _, e := range []struct{ surface, reading string }{{"欸", "ㄟ"}, {"婀", "ㄜ"}, {"斯", "ㄙ"}, {"一", "ㄧ"}, {"窩", "ㄨㄛ"}, {"音", "ㄧㄣ"}} {
		lex.Add(lexicon.Entry{Surface: e.surface, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
	}
	data := mixedData(t, lex, sys, words)
	fresh := func() *sessionBox { return mixedDataBox(t, data, ipcMixedInput, false, "") }
	for _, tc := range []struct{ keys, want string }{
		{"hello ", "hello "}, {"thank you ", "thank you "}, {"open the door ", "open the door "},
		{"see you ", "see you "}, {"helloji ", "hello窩"}, {"up ", "音"}, {"ji3hello ji3", "我hello 我"},
	} {
		s := fresh()
		if snap := s.typeKeys(tc.keys); snap.Text() != tc.want {
			t.Errorf("%q composition: %q want %q", tc.keys, snap.Text(), tc.want)
		}
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("%q commit: %+v want %q", tc.keys, snap, tc.want)
		}
	}
	// Explicitly choosing the raw keys through ↓ keeps the same space boundary.
	s := fresh()
	s.typeKeys("you")
	s.key(proto.KeyDown)
	pickText(t, s, "you")
	if snap := s.key(" "); snap.Text() != "you " {
		t.Fatalf("explicit English: %+v", snap)
	}
}

func TestMixedCommitWithNeuralDisplayCache(t *testing.T) {
	// 多字詞中間插入英文，會把畫面上的詞切成兩半。
	pair := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		for _, w := range []string{"我景", "我井"} {
			lex.Add(lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading("ㄨㄛˇ ㄐㄧㄥˇ"), PRW: 1})
		}
		sys.SetUni("我景", 1e-3)
		sys.SetUni("我井", 3e-4)
		return lex, sys
	}
	for _, tc := range []struct {
		words sessionWords
		at    int
		blur  bool
		want  string
	}{
		{sessiontest.Basic, 2, false, "我井hello"},
		{sessiontest.Basic, 2, true, "我井hello"},
		{sessiontest.Basic, 0, false, "hello我井"},
		{pair, 1, true, "我hello井"},
	} {
		s := scoringBox(t, tc.words, ipcMixedInput, 0)
		s.reading("ㄨㄛˇ")
		s.reading("ㄐㄧㄥˇ")
		if tc.at != 2 {
			s.send(proto.Request{Type: proto.Cursor, To: tc.at})
		}
		before := s.typeKeys("hello").Text()
		count := len(scoreTrace(s))
		if count == 0 || before != tc.want {
			t.Fatalf("display: %q want %q", before, tc.want)
		}
		end := proto.Request{Type: proto.Key, Key: proto.KeyEnter}
		if tc.blur {
			end = proto.Request{Type: proto.Commit}
		}
		if snap := s.send(end); snap.Commit != before || len(scoreTrace(s)) != count {
			t.Fatalf("commit changed text or reranked: %+v calls=%d→%d", snap, count, len(scoreTrace(s)))
		}
	}
}

// 直接送注音符號沒有實體按鍵。在原本的音節位置打同一字，候選也不應再列出上一段的按鍵。
func checkNoPhysicalKeys(t *testing.T, s *sessionBox) {
	t.Helper()
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄨㄛˇ"})
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil || !slices.Contains(itemTexts(snap), "我") {
		t.Fatalf("沒有「我」的候選：%+v", snap)
	}
	for _, it := range snap.Candidates.Items {
		if it.Note == "原始按鍵" {
			t.Fatalf("殘留的原始按鍵：%+v", it)
		}
	}
}

func TestMixedCompletedChineseCanRecoverPhysicalKeys(t *testing.T) {
	for _, tc := range []struct {
		keys, shown string
		length      int
	}{
		{"ji3", "我", 1}, {"a86z06", "麻煩", 2},
	} {
		s := mixedSession(t)
		if snap := s.typeKeys(tc.keys); snap.Text() != tc.shown {
			t.Fatalf("before recovery: %+v", snap)
		}
		s.send(proto.Request{Type: proto.Cursor, To: 0})
		snap := s.send(proto.Request{Type: proto.Candidates, Length: tc.length})
		found := false
		for _, item := range snap.Candidates.Items {
			if item.Text == tc.keys {
				found = true
				if item.Note != "原始按鍵" || item.Label != "" {
					t.Fatalf("raw keys mislabeled: %+v", item)
				}
			}
		}
		if !found {
			t.Fatalf("missing physical keys: %+v", snap)
		}
		pickText(t, s, tc.keys)
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.keys {
			t.Fatalf("recovered: %+v", snap)
		}
		if s.englishRecords().Uni[tc.keys] != 0 {
			t.Fatal("raw keys learned as Chinese")
		}
		checkNoPhysicalKeys(t, s)
	}
}

func TestMixedPhysicalKeysFollowCursorEditsAndCancel(t *testing.T) {
	s := mixedSession(t)
	s.typeKeys("ji3t ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.typeKeys("hello")
	s.send(proto.Request{Type: proto.Cursor, To: 6})
	s.key(proto.KeyDown)
	if snap := pickText(t, s, "t "); snap.Text() != "我hellot " {
		t.Fatalf("shifted keys: %+v", snap)
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.key(proto.KeyBackspace)
	checkNoPhysicalKeys(t, s)
	s.send(proto.Request{Type: proto.Cancel})
	s.typeKeys("ji3")
	s.send(proto.Request{Type: proto.Cancel})
	checkNoPhysicalKeys(t, s)
}

// #69：中英混打時 i＋空白／i7 要打出「喔」；i 後面接著打完整英文單字（i am、i love you）
// 時回頭改成英文。a 仍是保留空白的英文單字。詞庫沒有輕聲 ㄛ˙、ㄜ˙ 時取其他聲調的語氣詞
// （喔、呃），沒有語氣詞的才退回一聲。
func TestMixedLetterIAndNeutralToneParticle(t *testing.T) {
	lex, sys := sessiontest.Basic()
	var words []english.Word
	for _, w := range []string{"a", "i", "am", "iphone", "think", "love", "you"} {
		words = append(words, english.Word{Text: w, Weight: 100})
	}

	for _, e := range []struct{ surface, reading string }{
		{"喔", "ㄛ"}, {"呣", "ㄇ"}, {"阿", "ㄜ"}, {"餓", "ㄜˋ"}, {"呃", "ㄜˋ"}, {"安", "ㄢ"}, {"唉", "ㄞ"}, {"欸", "ㄞ"}, {"欸", "ㄟ"}, {"哦", "ㄜˊ"}, {"哦", "ㄛˊ"}, {"啦", "ㄌㄚ˙"}, {"拉", "ㄌㄚ"}, {"東", "ㄉㄨㄥ"}, {"西", "ㄒㄧ"}, {"東西", "ㄉㄨㄥ ㄒㄧ˙"},
	} {
		lex.Add(lexicon.Entry{Surface: e.surface, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
	}
	sys.SetUni("東", 6e-4) // 常用字：2j/␣ 接空白組成罕用字才照字面（#249）
	data := mixedData(t, lex, sys, words)
	for _, tc := range []struct {
		keys, want string
		mixed      bool
	}{
		{"t i ", "吃喔", true}, {"t i7", "吃喔", true}, {"i ", "喔", true}, {"i7", "喔", true},
		{"i7", "喔", false}, {"i ", "喔", false},
		{"I am ", "I am ", true}, {"a ", "a ", true}, {"iphone ", "iphone ", true},
		{"i am ", "i am ", true}, {"i think ", "i think ", true}, {"i love you ", "i love you ", true}, {"i'm ", "i'm ", true},
		{"i ji3", "喔我", true}, {"t i ji3", "吃喔我", true}, {"t i7am ", "吃喔am ", true}, // 接中文或明確打輕聲時保留喔
		{"k7", "呃", false}, {"k7", "呃", true}, {"07", "安", false}, // 語氣詞優先；沒有語氣詞才退回一聲
		{"t k7", "吃呃", false}, {"97", "唉", false}, {"o7", "欸", false}, // 哦、欸只在主音節（ㄛ、ㄟ）補輕聲
		{"x87", "啦", true}, {"x87", "啦", false}, // 有輕聲字時不改讀一聲
		{"2j/ vu7", "東西", false}, {"2j/ vu7", "東西", true}, // 輕聲只在詞裡出現也算找得到
	} {
		t.Run(tc.keys, func(t *testing.T) {
			flags := 0
			if tc.mixed {
				flags = ipcMixedInput
			}
			s := mixedDataBox(t, data, flags, false, "")
			if snap := s.typeKeys(tc.keys); snap.Text() != tc.want {
				t.Errorf("%q mixed=%v composition: %q want %q", tc.keys, tc.mixed, snap.Text(), tc.want)
			}
			if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
				t.Errorf("%q mixed=%v commit: %+v want %q", tc.keys, tc.mixed, snap, tc.want)
			}
		})
	}
	// 英文詞還沒結束時畫面是「喔am」，Enter 具體化英文時同樣改判。
	s := mixedDataBox(t, data, ipcMixedInput, false, "")
	if snap := s.typeKeys("i am"); snap.Text() != "喔am" {
		t.Fatalf("pending English after i: %+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "i am" {
		t.Fatalf("Enter should revise i before English: %+v", snap)
	}
	// 待定的 i 顯示注音；要英文 i 時按 ↓ 選原始按鍵。
	s = mixedDataBox(t, data, ipcMixedInput, false, "")
	if snap := s.key("i"); snap.Text() != "ㄛ" {
		t.Fatalf("pending i should show ㄛ: %+v", snap)
	}
	s.key(proto.KeyDown)
	pickText(t, s, "i")
	if snap := s.key(" "); snap.Text() != "i " {
		t.Fatalf("explicit English i: %+v", snap)
	}
}
