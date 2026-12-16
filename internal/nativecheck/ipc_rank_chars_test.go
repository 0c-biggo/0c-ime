//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 讓模型字表有選擇地漏掉罕用字「𠄞」或首選「臉上」的「臉」。
func charsSession(t *testing.T, omit string) (string, [][]string) {
	s := modelBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			p    float64
		}{{"臉", "ㄌㄧㄢˇ", 1e-3}, {"斂", "ㄌㄧㄢˇ", 1e-4}, {"上", "ㄕㄤˋ", 1e-3}, {"尚", "ㄕㄤˋ", 3e-4}, {"𠄞", "ㄕㄤˋ", 2e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		return lex, sys
	}, 0, rankModel{Omit: omit})
	got := s.reading("ㄌㄧㄢˇ ㄕㄤˋ").Text()
	var sent [][]string
	for _, r := range rankPackets(s) {
		sent = append(sent, r.texts)
	}
	return got, sent
}

// 候選裡有評分器字表外的字時，只拿掉含那個字的候選，其餘照常評分（評分器不會整批拒絕 unknown_character）；
// 送出的候選與手動拿掉那些候選相同。顯示中的路徑本身有字表外的字時，整段照統計引擎，不送評分。
func TestRerankDropsCandidatesWithUnknownCharacters(t *testing.T) {
	_, all := charsSession(t, "")
	if len(all) == 0 {
		t.Fatal("字表齊全時應送評分")
	}
	full := all[len(all)-1]
	var want []string
	for _, text := range full {
		if !strings.ContainsRune(text, '𠄞') {
			want = append(want, text)
		}
	}
	if full[0] != "臉上" || len(want) < 2 || len(want) == len(full) {
		t.Fatalf("測試資料不適用：%q", full)
	}

	got, sent := charsSession(t, "𠄞")
	if got != "臉上" {
		t.Fatalf("畫面 %q", got)
	}
	if len(sent) == 0 || !slices.Equal(sent[len(sent)-1], want) {
		t.Fatalf("送出 %q，應為 %q", sent, want)
	}

	// 首選含字表外的字：不送評分。
	got, sent = charsSession(t, "𠄞 臉")
	if got != "臉上" {
		t.Fatalf("畫面 %q", got)
	}
	for _, texts := range sent {
		if len(texts) > 0 && texts[0] == "臉上" {
			t.Fatalf("首選含字表外的字時不該送評分：%q", sent)
		}
	}
}
