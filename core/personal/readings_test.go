package personal

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Go 參考引擎可直接收到未還原的無聲調記號。聯想詞的計數另由 C 測試。
func TestUnknownReadingIsLoose(t *testing.T) {
	lex := lexicon.NewMem()
	entries := []lexicon.Entry{
		{Surface: "還", Reading: zhuyin.ParseReading("ㄏㄞˊ"), PRW: 1},
		{Surface: "還", Reading: zhuyin.ParseReading("ㄏㄨㄢˊ"), PRW: 0.5},
	}
	for _, e := range entries {
		lex.Add(e)
	}
	m := NewModel(lex, lm.NewMem())
	m.Learn(Commit{Syls: []zhuyin.Syllable{zhuyin.Untone("ㄏㄞ")}, Path: []Seg{{Word: "還", Start: 0, End: 1}}})

	if len(m.Store.BiReadings) != 0 || len(m.Store.UniReadings) != 0 {
		t.Fatalf("不該記讀音：%v %v", m.Store.BiReadings, m.Store.UniReadings)
	}
	for _, e := range entries {
		if got, want := m.ReadingProb(lm.BOS, e), m.Prob(lm.BOS, "還"); got != want {
			t.Errorf("不分讀音的計數應算在 %s 上：%g，Prob %g", zhuyin.Key(e.Reading), got, want)
		}
	}
}

// 詞庫不能依詞面查讀音（沒有 Lookup）：分不出級，照實記讀音鍵，弧只算自己讀音的那一筆。
type noLookup struct{ lexicon.Source }

func TestReadingsWithoutSurfaceLookup(t *testing.T) {
	lex := lexicon.NewMem()
	e := lexicon.Entry{Surface: "不會", Reading: zhuyin.ParseReading("ㄅㄨˊ ㄏㄨㄟˋ"), PRW: 1}
	lex.Add(e)
	m := NewModel(noLookup{lex}, lm.NewMem())
	for range 2 {
		m.Learn(Commit{Syls: e.Reading, Path: []Seg{{Word: e.Surface, End: len(e.Reading)}}})
	}
	if got := m.Store.UniReadings["不會"]; len(got) != 1 || got[0].Reading != "ㄅㄨˊ ㄏㄨㄟˋ" {
		t.Fatalf("UniReadings[不會] = %v", got)
	}
	if got, want := m.ReadingProb(lm.BOS, e), m.Prob(lm.BOS, "不會"); got != want {
		t.Errorf("打的那個讀音 %g，應是全部的計數 %g", got, want)
	}
}

func TestSameReading(t *testing.T) {
	for _, c := range []struct {
		key, reading string
		want         bool
	}{
		{"ㄏㄞˊ", "ㄏㄞˊ", true}, {"ㄏㄞˊ", "ㄏㄞ", false}, {"ㄏㄞ", "ㄏㄞˊ", false},
		{"ㄔㄨㄥˊ ㄒㄧㄣ", "ㄔㄨㄥˊ ㄒㄧㄣ", true}, {"ㄔㄨㄥˊ ㄒㄧㄣ", "ㄔㄨㄥˊ", false}, {"ㄔㄨㄥˊ", "ㄔㄨㄥˊ ㄒㄧㄣ", false},
		{"ㄔㄨㄥˊㄒㄧㄣ", "ㄔㄨㄥˊ ㄒㄧㄣ", false}, {"", "", false}, {TopReading, "ㄏㄞˊ", false},
	} {
		if got := sameReading(c.key, zhuyin.ParseReading(c.reading)); got != c.want {
			t.Errorf("sameReading(%q, %q) = %v", c.key, c.reading, got)
		}
	}
}
