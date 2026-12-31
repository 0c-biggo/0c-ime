//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #380：「加油」「希望」的詞頭都勝過單字，但「家」「西」本身是單字首選，
// 加上「大家」「東西」裡的次數也明顯較多。
func tonedPrefixWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := tonedLoneWords()
	for _, e := range []struct {
		word, reading string
		uni, bos      float64
	}{
		{"加", "ㄐㄧㄚ", 1e-4, 1e-4}, {"油", "ㄧㄡˊ", 1e-4, 1e-4},
		{"加油", "ㄐㄧㄚ ㄧㄡˊ", 9e-4, 9e-4},
		{"希", "ㄒㄧ", 4e-5, 3e-5}, {"西", "ㄒㄧ", 1e-4, 1.3e-4},
		{"希望", "ㄒㄧ ㄨㄤˋ", 8e-4, 5e-4}, {"東西", "ㄉㄨㄥ ㄒㄧ", 15e-4, 1e-4},
		{"第", "ㄉㄧˋ", 5e-4, 1e-3}, {"第一", "ㄉㄧˋ ㄧ", 2e-3, 2e-3},
		{"各地", "ㄍㄜˋ ㄉㄧˋ", 5e-3, 5e-4},
		{"企", "ㄑㄧˋ", 1e-5, 1e-5}, {"氣", "ㄑㄧˋ", 3e-5, 2e-5},
		{"企業", "ㄑㄧˋ ㄧㄝˋ", 6e-4, 2e-4}, {"天氣", "ㄊㄧㄢ ㄑㄧˋ", 2e-3, 1e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
		sys.SetUni(e.word, e.uni)
		sys.SetBi(lm.BOS, e.word, e.bos)
	}
	return lex, sys
}

func TestLoneTonedPrefix(t *testing.T) {
	for _, c := range []struct{ reading, want string }{
		{"ㄐㄧㄚ", "家"}, {"ㄒㄧ", "西"},
		{"ㄉㄧˋ", "第"}, // 「地」含詞內字頻較高，但單字與詞頭都選「第」。
		{"ㄑㄧˋ", "企"}, // 「氣」是常見的單字，但「企業」的詞頭分數領先很多。
		{"ㄧˋ", "一"},  // 單字「億」在句首較常見，但詞內字頻比不過「一」。
	} {
		t.Run(c.reading, func(t *testing.T) {
			s := openBox(t, tonedPrefixWords, 0)
			if got := s.reading(c.reading).Text(); got != c.want {
				t.Errorf("組字條 %q，應為 %q", got, c.want)
			}
			if got := itemTexts(s.key(proto.KeyDown)); len(got) == 0 || got[0] != c.want {
				t.Errorf("候選 %v，第一個應為 %q", got, c.want)
			}
			s.key(proto.KeyEscape)
			if got := s.key(proto.KeyEnter).Commit; got != c.want {
				t.Errorf("送出 %q，應為 %q", got, c.want)
			}
		})
	}
}

func TestLoneTonedPrefixKeepsContextAndLearning(t *testing.T) {
	s := openBox(t, tonedPrefixWords, 0)
	s.reading("ㄐㄧㄚ")
	if got := s.reading("ㄧㄡˊ").Text(); got != "加油" {
		t.Fatalf("接著打第二個音節得到 %q", got)
	}
	s.key(proto.KeyEnter)
	if got := s.reading("ㄐㄧㄚ").Text(); got != "加" {
		t.Errorf("學過加油後顯示 %q", got)
	}

	s = openBox(t, tonedPrefixWords, 0)
	s.reading("ㄐㄧㄚ")
	s.key(proto.KeyDown)
	pickText(t, s, "加")
	s.key(proto.KeyEnter)
	if got := s.reading("ㄐㄧㄚ").Text(); got != "加" {
		t.Errorf("手選加後顯示 %q", got)
	}

	for _, suffix := range []string{"2", "A"} {
		s = openBox(t, tonedPrefixWords, 0)
		s.reading("ㄐㄧㄚ")
		toggle(s)
		s.key(suffix)
		if got := s.key(proto.KeyEnter).Commit; got != "加"+suffix {
			t.Errorf("切英文後接 %s 送出 %q", suffix, got)
		}
	}
}

func TestLoneTonedPrefixPendingLatin(t *testing.T) {
	for _, suffix := range []string{"2", "chill"} {
		s := openBox(t, tonedPrefixWords, ipcMixedInput)
		if got := s.reading("ㄐㄧㄚ").Text(); got != "家" {
			t.Fatalf("單獨打完顯示 %q", got)
		}
		if got := s.typeKeys(suffix).Text(); got != "加"+suffix {
			t.Errorf("英數還在暫存時顯示 %q，應為 %q", got, "加"+suffix)
		}
		for range suffix {
			s.key(proto.KeyBackspace)
		}
		if got := s.last.Text(); got != "家" {
			t.Errorf("刪除英數後顯示 %q", got)
		}
		s.typeKeys(suffix)
		if got := s.key(proto.KeyEnter).Commit; got != "加"+suffix {
			t.Errorf("送出 %q，應為 %q", got, "加"+suffix)
		}
	}
}
