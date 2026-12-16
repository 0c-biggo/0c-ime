package personal

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func charFreqModel() *Model {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	lex.Add(lexicon.Entry{Surface: "灑", Reading: zhuyin.ParseReading("ㄙㄚˇ"), PRW: 1})
	lex.Add(lexicon.Entry{Surface: "薩", Reading: zhuyin.ParseReading("ㄙㄚˋ"), PRW: 1})
	lex.Add(lexicon.Entry{Surface: "披薩", Reading: zhuyin.ParseReading("ㄆㄧ ㄙㄚˋ"), PRW: 1})
	sys.SetUni("薩", 3e-5)
	sys.SetUni("披薩", 2e-5)
	return NewModel(lex, sys)
}

// Go 查詢介面以 ok 區分未命中；C 的 zc_char_uni 在未命中時直接回傳詞頻。
func TestCharUnigramsLookup(t *testing.T) {
	m := charFreqModel()
	chars := m.CharUnigrams([]zhuyin.Syllable{"ㄙㄚ"})
	if got, ok := chars.Of("薩"); !ok || got <= m.LM.Uni("薩") {
		t.Errorf("薩的字頻 %g（%v）應計入披薩", got, ok)
	}
	for _, w := range []string{"披薩", "撤", "沒有"} {
		if got, ok := chars.Of(w); ok {
			t.Errorf("%s 不是讀 ㄙㄚ 的單字，卻查到 %g", w, got)
		}
	}
	if _, ok := m.CharUnigrams(nil).Of("薩"); ok {
		t.Error("沒有音節時不該查到字頻")
	}
}

// 詞庫不能依音節走訪時查不到字頻，呼叫端照原來的詞頻。
func TestCharUnigramsNeedAScannableLexicon(t *testing.T) {
	m := charFreqModel()
	m.Lex = &struct{ lexicon.Source }{m.Lex}
	if _, ok := m.CharUnigrams([]zhuyin.Syllable{"ㄙㄚ"}).Of("薩"); ok {
		t.Error("不能走訪的詞庫不該有字頻")
	}
}

// 自訂詞只調整查詢結果，保留第一次查詢的字頻表。換詞庫時需重建。
func TestCharFrequencyCache(t *testing.T) {
	m := charFreqModel()
	bases := []zhuyin.Syllable{"ㄙㄚ"}
	plain, _ := m.CharUnigrams(bases).Of("灑")
	first := m.charFreq
	if _, err := m.VocabAdd([]vocab.Entry{{Text: "灑", Readings: []string{"ㄙㄚˇ"}}}, "test"); err != nil {
		t.Fatal(err)
	}
	floored, _ := m.CharUnigrams(bases).Of("灑")
	if m.charFreq != first || plain != lm.Unseen || floored <= plain {
		t.Fatalf("灑：原本 %g，加詞後 %g", plain, floored)
	}
	m.Lex = lexicon.NewMem()
	if _, ok := m.CharUnigrams(bases).Of("薩"); ok {
		t.Fatal("換詞庫後還查到舊的字頻")
	}
}
