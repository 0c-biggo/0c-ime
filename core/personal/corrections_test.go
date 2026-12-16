package personal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func evidenceModel() *Model {
	m := NewModel(lexicon.NewMem(), lm.NewMem())
	m.AdvanceTime(100 * daySeconds)
	return m
}

func BenchmarkCorrectionLookupsAtCapacity(b *testing.B) {
	m := evidenceModel()
	ys := []string{"ㄅㄚ", "ㄆㄚ", "ㄇㄚ", "ㄈㄚ", "ㄉㄚ", "ㄊㄚ", "ㄋㄚ", "ㄌㄚ"}
	for i := range maxCorrections {
		c := Correction{Reading: fmt.Sprintf("%s %s %s %s", ys[i%8], ys[i/8%8], ys[i/64%8], ys[i/512%8]), Word: "甲乙丙丁", Serial: uint64(i + 1), Updated: m.Store.Time}
		m.Store.Corrections[correctionKey(c.Reading, c.Left, c.Right)] = c
	}
	syls := zhuyin.ParseReading("ㄗㄞˋ ㄐㄧㄢˋ ㄧˊ ㄇㄧㄢˋ ㄗㄞˋ ㄏㄞˇ ㄧˋ ㄈㄤ ㄗㄞˋ ㄕㄨㄛ ㄧˊ ㄘˋ ㄗㄞˋ ㄓㄨㄛ ㄗ˙ ㄕㄤˋ")
	m.CorrectionUsage(syls) // 一次重建後的逐鍵查詢
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		m.CorrectionPenalty(syls, nil)
		m.CorrectionUsage(syls)
	}
}

// #150：讀音還帶「沒打聲調」記號（提交時沒能換回詞庫讀音）的手選與被推翻的自動修正，
// 就算呼叫端沒標 Fuzzy 也不把記號寫進個人資料；被推翻的範圍照樣不學，讀音完整的拒絕照常計次。
func TestUntonedMarkNeverReachesPersonalData(t *testing.T) {
	m := evidenceModel()
	syls := []zhuyin.Syllable{zhuyin.Untone("ㄨㄟ"), zhuyin.Untone("ㄕㄜ"), zhuyin.Untone("ㄇㄜ"), "ㄏㄠˇ"}
	m.Learn(Commit{Syls: syls,
		Path:     []Seg{{Word: "為什麼", End: 3, Fuzzy: true}, {Word: "好", Start: 3, End: 4}},
		Selected: []Seg{{Word: "什", Start: 1, End: 2, Manual: true}},
		Rejected: []RejectedSeg{{Word: "摸", Start: 2, End: 3, Correction: true}, {Word: "號", Start: 3, End: 4, Correction: true}}})
	for k := range m.Store.Readings {
		t.Errorf("個人讀音不能有記號：%q", k)
	}
	for k := range m.Store.Picked {
		t.Errorf("單字手選不能有記號：%q", k)
	}
	for k := range m.Store.Rejects {
		if strings.ContainsRune(k, zhuyin.UntonedMark) {
			t.Errorf("拒絕次數不能有記號：%q", k)
		}
	}
	if m.Store.Rejects["號\tㄏㄠˇ"] != 1 {
		t.Errorf("讀音完整的拒絕照常計次：%v", m.Store.Rejects)
	}
	if m.Store.Uni["好"] != 0 {
		t.Errorf("被推翻的範圍不學：%v", m.Store.Uni)
	}
}
