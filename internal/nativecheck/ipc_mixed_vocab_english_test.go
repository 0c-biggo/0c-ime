//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func englishVocabData(t *testing.T, completion bool) string {
	t.Helper()
	lex, sys, dict := sessiontest.EnglishVocab()
	if completion {
		dict = []english.Word{{Text: "lsblk", Weight: 65}}
	}
	return mixedData(t, lex, sys, dict)
}

func englishVocabSession(t *testing.T, flags int, words ...string) *sessionBox {
	t.Helper()
	s := mixedDataBox(t, englishVocabData(t, false), flags, false, "")
	if len(words) > 0 {
		var entries []vocab.Entry
		for _, w := range words {
			entries = append(entries, vocab.Entry{Text: w})
		}
		if r := s.engine.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: entries}); !r.OK || !r.Changed {
			t.Fatalf("加入英文詞失敗 %+v", r)
		}
	}
	return s
}

func TestMixedVocabEnglishCommitsLiterally(t *testing.T) {
	for _, tc := range []struct{ keys, shown, commit string }{
		{"ls", "ls", "ls"},
		{"ls ", "ls ", "ls "},
		{"rm", "rm", "rm"},
		{"rm ", "rm ", "rm "},
		{"ls -la", "ls -la", "ls -la"},
		{"kubectl ", "kubectl ", "kubectl "},
		{"git-lfs ", "git-lfs ", "git-lfs "},
		{"ipv6 ", "ipv6 ", "ipv6 "}, // 英文詞裡的聲調鍵打到一半不當聲調
		{"ji3ls ", "我ls ", "我ls "},
		// 有打聲調照舊組中文
		{"ls3", "腦", "腦"},
		{"rm4", "句", "句"},
	} {
		s := englishVocabSession(t, ipcMixedInput, "ls", "rm", "kubectl", "git-lfs", "ipv6")
		if got := s.typeKeys(tc.keys).Text(); got != tc.shown {
			t.Errorf("%q 顯示 %q，要 %q", tc.keys, got, tc.shown)
		}
		if got := s.key(proto.KeyEnter).Commit; got != tc.commit {
			t.Errorf("%q 送出 %q，要 %q", tc.keys, got, tc.commit)
		}
	}
}

// 沒加英文詞、只加了大小寫不同的詞（LS）：行為和原本相同。
func TestMixedVocabEnglishUnchangedWithoutWord(t *testing.T) {
	for _, tc := range []struct {
		name  string
		words []string
	}{
		{"沒有自訂詞", nil},
		{"大小寫不同", []string{"LS", "RM", "lsx"}},
	} {
		for _, c := range []struct{ keys, shown, commit string }{
			{"ls", "ㄋㄠ", "ㄋㄠ"},
			{"ls ", "孬", "孬"},
			{"rm ", "居", "居"},
			{"ls3", "腦", "腦"},
		} {
			s := englishVocabSession(t, ipcMixedInput, tc.words...)
			if got := s.typeKeys(c.keys).Text(); got != c.shown {
				t.Errorf("%s：%q 顯示 %q，要 %q", tc.name, c.keys, got, c.shown)
			}
			if got := s.key(proto.KeyEnter).Commit; got != c.commit {
				t.Errorf("%s：%q 送出 %q，要 %q", tc.name, c.keys, got, c.commit)
			}
		}
	}
}

// ↓ 仍可選注音解釋：選了 ㄋㄠ 之後空白照舊完成一聲。
func TestMixedVocabEnglishDownPicksPhonetic(t *testing.T) {
	s := englishVocabSession(t, ipcMixedInput, "ls")
	s.typeKeys("ls")
	s.key(proto.KeyDown)
	if s.last.Candidates == nil || len(s.last.Candidates.Items) < 2 || s.last.Candidates.Items[0].Text != "ls" {
		t.Fatalf("↓ 第一個是原按鍵：%+v", s.last.Candidates)
	}
	if snap := pickText(t, s, "ㄋㄠ"); snap.Text() != "ㄋㄠ" {
		t.Fatalf("選注音解釋：%q", snap.Text())
	}
	if snap := s.key(" "); snap.Text() != "孬" {
		t.Fatalf("選了注音後空白完成一聲：%q", snap.Text())
	}
}

// 英文詞照字面時不提示英文補全或更正（ls → lsd）。
func TestMixedVocabEnglishNoSuggestion(t *testing.T) {
	s := mixedDataBox(t, englishVocabData(t, true), ipcMixedInput, false, "")
	if r := s.engine.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "ls"}}}); !r.OK || !r.Changed {
		t.Fatal(r)
	}
	if snap := s.typeKeys("ls"); snap.Suggestion != "" || snap.Text() != "ls" {
		t.Fatalf("%+v", snap)
	}
}

// 英文模式與非混打模式不受影響。
func TestMixedVocabEnglishOtherModes(t *testing.T) {
	for _, words := range [][]string{nil, {"ls"}} {
		s := englishVocabSession(t, ipcMixedInput, words...)
		s.send(proto.Request{Type: proto.Toggle})
		for _, k := range "ls " {
			if snap := s.key(string(k)); snap.Handled {
				t.Errorf("%v 英文模式：%q 要直接交給應用程式：%+v", words, k, snap)
			}
		}
		s = englishVocabSession(t, 0, words...)
		snap := s.typeKeys("ls ")
		if snap.Text() != "孬" {
			t.Errorf("%v 非混打：%q", words, snap.Text())
		}
	}
}
