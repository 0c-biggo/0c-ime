//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #462：候選的右側和整句解碼看同一組字，每個沒打聲調的音節最多 64 個（#305）。全部列舉時，整句解碼裁掉的罕用字會把候選
// 首選換成跟組字不同的字，學過詞之後還會把相鄰兩段的字數相乘，整句簡拼要算好幾秒。
func TestCandidatesLookRightThroughTheDecodersWords(t *testing.T) {
	const crowd = 192
	rare := string(rune(0x4e00 + crowd - 1)) // 機率最低，整句解碼裁掉
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for w, p := range map[string]float64{"在": .6, "再": .3} {
			lex.Add(lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading("ㄗㄞˋ"), PRW: 1})
			sys.SetUni(w, p)
		}
		tones := []string{"", "ˊ", "ˇ", "ˋ", "˙"}
		for k := range crowd {
			w := string(rune(0x4e00 + k))
			lex.Add(lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading("ㄧ" + tones[k%5]), PRW: 1})
			sys.SetUni(w, 1e-3/float64(k+1))
		}
		sys.SetBi("再", rare, .9)
		return lex, sys
	}
	s := openTouchProbe(t, words, touchFlags(true), false, touchOptions{})
	touchKeys(s, "ㄗㄞㄧ")
	s.key("'") // 切音節
	if got := s.last.Text(); got != "在一" {
		t.Fatalf("composition %q", got)
	}
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	v := s.send(proto.Request{Type: proto.Candidates})
	if v.Candidates == nil || len(v.Candidates.Items) < 2 || v.Candidates.Items[0].Text != "在" {
		t.Fatalf("the first candidate must be the word shown, got %+v", v.Candidates)
	}
}

// 沒有前後文的左詞共用同一份右側分數，但切開較長的詞時不能拿到右邊習慣詞的加分，要分開存（#462）。
func TestSharedRightScoreKeepsTheHabitRule(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, x := range []struct {
			word, reading string
			p             float64
		}{
			{"在", "ㄗㄞˋ", .2}, {"再", "ㄗㄞˋ", .15}, {"見面", "ㄐㄧㄢˋ ㄇㄧㄢˋ", 1e-3}, {"見麵", "ㄐㄧㄢˋ ㄇㄧㄢˋ", 1e-3},
			{"在見面", "ㄗㄞˋ ㄐㄧㄢˋ ㄇㄧㄢˋ", 1e-9}, // 只為了讓「在」「再」都切開較長的詞
			{"吧", "ㄅㄚ˙", .1},
		} {
			lex.Add(lexicon.Entry{Surface: x.word, Reading: zhuyin.ParseReading(x.reading), PRW: 1})
			sys.SetUni(x.word, x.p)
		}
		sys.SetBi("在", "吧", .1) // 「在」有前後文，「再」沒有
		return lex, sys
	}
	s := openTouchProbe(t, words, touchFlags(true), false, touchOptions{})
	for i := range 6 { // 同一個小時內重複選不累積，每次隔一天
		s.query(fmt.Sprintf("T\t%d\t", 1_800_000_000+i*86400))
		touchKeys(s, "ㄐㄧㄢˋㄇㄧㄢˋ")
		s.send(proto.Request{Type: proto.Fix, To: 0, Length: 2, Word: "見面"})
		s.send(proto.Request{Type: proto.Commit})
	}
	touchKeys(s, "ㄗㄞˋㄐㄧㄢˋㄇㄧㄢˋ")
	if got := s.last.Text(); got != "在見面" {
		t.Fatalf("composition %q", got)
	}
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	v := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if v.Candidates == nil || len(v.Candidates.Items) < 2 || v.Candidates.Items[0].Text != "在" {
		t.Fatalf("want 在 first, got %+v", v.Candidates)
	}
}
