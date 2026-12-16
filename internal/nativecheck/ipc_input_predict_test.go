//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func predictionBox(t *testing.T, flags int, seed string) *sessionBox {
	t.Helper()
	s := mixedDataBox(t, sessionData(t, sessiontest.Predict), flags, false, seed)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}

// commitConfirmed types a reading, sends it and confirms it landed before the caret.
func commitConfirmed(t *testing.T, s *sessionBox, keys string) {
	t.Helper()
	symbolType(s, keys)
	v := s.send(proto.Request{Type: proto.Commit})
	if v.Commit == "" || v.ContextID == 0 {
		t.Fatalf("no commit to confirm: %+v", v)
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: v.ContextID})
}

func TestPredictAfterConfirmedCommit(t *testing.T) {
	s := predictionBox(t, 0, "")
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	v := s.send(proto.Request{Type: proto.Predict})
	if got := itemTexts(v); !slices.Equal(got, []string{"嗎", "啊", "朋友"}) {
		t.Fatalf("predictions %v", got)
	}
	// Picking sends the word, which is the context for the next predictions once confirmed.
	v = s.send(proto.Request{Type: proto.Select, Index: 2})
	if v.Commit != "朋友" || v.ContextID == 0 || v.Text() != "" {
		t.Fatalf("pick: %+v", v)
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: v.ContextID})
	if got := itemTexts(s.send(proto.Request{Type: proto.Predict})); !slices.Equal(got, []string{"們"}) {
		t.Fatalf("chained predictions %v", got)
	}
}

// Without a confirmed word before the caret the strip offers words to start with instead.
func TestStartWordsWithoutConfirmedContext(t *testing.T) {
	cases := map[string]func(s *sessionBox){
		"nothing sent yet": func(s *sessionBox) {},
		"sent, not confirmed": func(s *sessionBox) {
			symbolType(s, "ㄋㄧˇㄏㄠˇ")
			s.send(proto.Request{Type: proto.Commit})
		},
		"confirmed, then cleared": func(s *sessionBox) {
			commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
			s.send(proto.Request{Type: proto.Context, On: false})
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			s := predictionBox(t, 0, "")
			setup(s)
			v := s.send(proto.Request{Type: proto.Predict})
			if got := itemTexts(v); !slices.Equal(got, []string{"我", "你", "好", "謝謝", "對", "那", "這", "可以"}) || v.Candidates.Kind != "start" {
				t.Fatalf("start words %v (kind %q)", got, v.Candidates.Kind)
			}
		})
	}
	s := predictionBox(t, 0, "")
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	if v := s.send(proto.Request{Type: proto.Predict}); v.Candidates.Kind != "" {
		t.Fatalf("predictions after a word marked %q", v.Candidates.Kind)
	}
}

func TestNoPredictionWhileComposingOrPrivate(t *testing.T) {
	cases := map[string]func(s *sessionBox){
		"composing": func(s *sessionBox) { symbolType(s, "ㄋ") },
		"confirmed, then composing": func(s *sessionBox) {
			commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
			symbolType(s, "ㄋ")
		},
		"confirmed, then private": func(s *sessionBox) {
			commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
			s.send(proto.Request{Type: proto.Close, Private: true})
		},
		"private": func(s *sessionBox) {},
		"paused":  func(s *sessionBox) { s.send(proto.Request{Type: proto.Pause, On: true}) },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			s := predictionBox(t, 0, "")
			setup(s)
			s.send(proto.Request{Type: proto.Predict, Private: strings.Contains(name, "private")})
			if s.last.Candidates != nil {
				t.Fatalf("predictions %v", s.last.Candidates)
			}
		})
	}
}

// The words the user often sends first come before the default ones; a word sent first only once does not.
func TestStartWordsFollowPersonalUse(t *testing.T) {
	// 句首用過一次、非漢字、長片語及不再推薦的詞都不列入常用開頭詞。
	s := predictionBox(t, 0, `{"Format":8,"Bi":{"<s>\t朋友":1.25,"<s>\t你好":0.75,"<s>\t們":0.25,"<s>\tㄅ":2.25,"<s>\t今天晚上吃什麼":2.25,"<s>\t謝謝":1},"Tombstones":{"我":true}}`)
	got := itemTexts(s.send(proto.Request{Type: proto.Predict}))
	want := []string{"朋友", "謝謝", "你好", "你", "好", "對", "那", "這"}
	if !slices.Equal(got, want) {
		t.Fatalf("start words %v, want %v", got, want)
	}
}

// A start word picked is sent, learned as a first word, and predictions follow it once confirmed.
func TestPickedStartWord(t *testing.T) {
	s := predictionBox(t, 0, "")
	got := itemTexts(s.send(proto.Request{Type: proto.Predict}))
	id := slices.Index(got, "你")
	v := s.send(proto.Request{Type: proto.Select, Index: id})
	if v.Commit != "你" || v.ContextID == 0 {
		t.Fatalf("pick: %+v", v)
	}
	if c := s.learning().Bi["<s>\t你"]; c != 0.25 {
		t.Fatalf("learned %v as a first word", c)
	}
	for range 2 {
		s.send(proto.Request{Type: proto.Context, On: false})
		got := itemTexts(s.send(proto.Request{Type: proto.Predict}))
		s.send(proto.Request{Type: proto.Select, Index: slices.Index(got, "你")})
	}
	s.send(proto.Request{Type: proto.Context, On: false})
	if got := itemTexts(s.send(proto.Request{Type: proto.Predict})); got[0] != "你" {
		t.Fatalf("after picking 你 three times: %v", got)
	}
	if c := s.learning().Bi["<s>\t你"]; c != 3*0.25 {
		t.Fatalf("learned %v after three picks", c)
	}
	// Undo takes back what the pick learned.
	if v := s.send(proto.Request{Type: proto.UndoLearn}); !v.Handled {
		t.Fatal("nothing to undo")
	}
}

// What the user wrote after the word comes before what the dictionary expects.
func TestPredictionsFollowPersonalUse(t *testing.T) {
	s := predictionBox(t, 0, `{"Format":8,"Bi":{"你好\t呢":50},"Ctx":{"你好":50}}`)
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	if got := itemTexts(s.send(proto.Request{Type: proto.Predict})); len(got) == 0 || got[0] != "呢" {
		t.Fatalf("predictions %v", got)
	}
}

// Predictions are good for the next request only: a select after anything else
// is an ordinary selection, and sends nothing with no composition.
func TestPredictionsLastOneRequest(t *testing.T) {
	s := predictionBox(t, 0, "")
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	s.send(proto.Request{Type: proto.Predict})
	s.send(proto.Request{Type: proto.Close})
	if v := s.send(proto.Request{Type: proto.Select, Index: 0}); v.Commit != "" || !slices.Contains(v.Notices, "沒有這個候選") {
		t.Fatalf("stale prediction sent: %+v", v)
	}
	s.send(proto.Request{Type: proto.Predict})
	if v := s.send(proto.Request{Type: proto.Select, Index: 9}); v.Commit != "" || !slices.Contains(v.Notices, "沒有這個候選") {
		t.Fatalf("out of range: %+v", v)
	}
}

// A word typed without tones is context like any other: the commit offers it, and
// predictions follow it once confirmed.
func TestTonelessCommitIsContext(t *testing.T) {
	for _, keys := range []string{"ㄋㄧㄏㄠ", "ㄋㄏ"} {
		s := predictionBox(t, ipcToneOptional|ipcCoexist, "")
		symbolType(s, keys)
		v := s.send(proto.Request{Type: proto.Commit})
		if v.Commit != "你好" || v.ContextID == 0 {
			t.Fatalf("%s: sent %q with context %d", keys, v.Commit, v.ContextID)
		}
		s.send(proto.Request{Type: proto.Context, On: true, ContextID: v.ContextID})
		if got := itemTexts(s.send(proto.Request{Type: proto.Predict})); len(got) == 0 {
			t.Fatalf("%s: no predictions", keys)
		}
	}
}

// What the user picks after a word comes first next time, and keeps its place.
func TestPickedPredictionMovesUp(t *testing.T) {
	s := predictionBox(t, 0, "")
	pick := func() []string {
		commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
		v := s.send(proto.Request{Type: proto.Predict})
		got := itemTexts(v)
		id := slices.Index(got, "朋友")
		if id < 0 {
			t.Fatalf("朋友 not offered: %v", got)
		}
		s.send(proto.Request{Type: proto.Select, Index: id})
		return got
	}
	if first := pick(); first[0] == "朋友" {
		t.Fatalf("fixture: 朋友 should not start first: %v", first)
	}
	for range 3 {
		pick()
	}
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	if got := itemTexts(s.send(proto.Request{Type: proto.Predict})); got[0] != "朋友" {
		t.Fatalf("after picking 朋友: %v", got)
	}
}

// 「不再推薦」（Forget）的詞不列成聯想詞：開頭詞本來就排除，接在前詞後面的聯想詞也要（系統與個人詞對都是）。
func TestForgottenWordIsNotPredicted(t *testing.T) {
	s := predictionBox(t, 0, "")
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	s.send(proto.Request{Type: proto.Forget, Word: "嗎"})
	commitConfirmed(t, s, "ㄋㄧˇㄏㄠˇ")
	if got := itemTexts(s.send(proto.Request{Type: proto.Predict})); len(got) == 0 || slices.Contains(got, "嗎") {
		t.Fatalf("predictions after forgetting 嗎: %v", got)
	}
}
