package personal

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const habitReading = "ㄔㄥˊ ㄕˋ"

func habitModel() *Model {
	lex := lexicon.NewMem()
	for _, e := range []struct{ w, r string }{
		{"程式", habitReading}, {"城市", habitReading}, {"的", "ㄉㄜ˙"}, {"用", "ㄩㄥˋ"},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
	}
	m := NewModel(lex, lm.NewMem())
	m.AdvanceTime(100 * daySeconds)
	return m
}

func nextDay(m *Model) { m.AdvanceTime(m.Store.Time + daySeconds) }

// habitPick 在前詞 left（讀音 leftReading）之後手選 word。不同前文代表不同語境。
func habitPick(m *Model, left, leftReading, word string) {
	syls := zhuyin.ParseReading(leftReading + " " + habitReading)
	n := len(syls) - 2
	m.Learn(Commit{Syls: syls, Path: []Seg{{Word: left, End: n}, {Word: word, Start: n, End: n + 2, Manual: true}}})
}

func habitEstablish(m *Model, word string) {
	for range 3 {
		habitPick(m, "的", "ㄉㄜ˙", word)
		habitPick(m, "用", "ㄩㄥˋ", word)
		nextDay(m)
	}
}

// 參考引擎分別處理 Fuzzy 與 Partial，C 的提交介面將兩者合併為 ZC_SKIP。
func TestHabitIgnoresPartialAndFuzzySegments(t *testing.T) {
	m := habitModel()
	syls := zhuyin.ParseReading(habitReading)
	m.Learn(Commit{Syls: syls, Path: []Seg{{Word: "程式", End: 2, Manual: true, Fuzzy: true}}})
	m.Learn(Commit{Syls: syls, Path: []Seg{{Word: "程式", End: 2, Manual: true, Partial: true}}})
	if len(m.Store.Confirmed) != 0 {
		t.Fatalf("不該留下手選紀錄：%v", m.Store.Confirmed)
	}
}

// 空白個人資料沒有任何分數，也不會為它重建索引。
func TestEmptyStoreSkipsHabitIndex(t *testing.T) {
	m := habitModel()
	if got := m.ReadingLift("程式", zhuyin.ParseReading(habitReading)); got != 0 || m.habitIndex.store != nil {
		t.Fatalf("空白個人資料：%v %+v", got, m.habitIndex)
	}
}

// 重載另一份個人資料後，索引不沿用舊的。
func TestHabitIndexTracksStorePointer(t *testing.T) {
	m := habitModel()
	habitEstablish(m, "程式")
	if m.ReadingLift("程式", zhuyin.ParseReading(habitReading)) <= 0 {
		t.Fatal("測試前提")
	}
	other := NewStore()
	other.Confirmed[pair("城市", habitReading)] = UsageEvidence{Long: 2, Updated: m.Store.Time}
	other.EvidenceByWord["城市"] = UsageEvidence{Long: 2, Updated: m.Store.Time}
	other.Time, other.TimeSet = m.Store.Time, true
	m.Store = other
	if got := m.ReadingLift("程式", zhuyin.ParseReading(habitReading)); got != 0 {
		t.Fatalf("換個人資料後還留著舊分數：%v", got)
	}
	if got := m.ReadingLift("城市", zhuyin.ParseReading(habitReading)); got <= 0 || m.habitIndex.store != other {
		t.Fatalf("新個人資料的習慣沒有生效：%v", got)
	}
}

// 重建索引的成本：一份已知很大的手選紀錄（比實際個人檔大兩個數量級）。只在提交與每小時衰減後發生。
func BenchmarkBuildHabitIndex(b *testing.B) {
	m := habitModel()
	for i := range 20000 {
		w := fmt.Sprintf("詞%d", i)
		m.Store.Confirmed[pair(w, habitReading)] = UsageEvidence{Long: 3, Updated: m.Store.Time}
		m.Store.EvidenceByWord[w] = UsageEvidence{Long: 3, Updated: m.Store.Time}
	}
	for b.Loop() {
		m.buildHabitIndex()
	}
}

// 逐弧查分數：沒有紀錄的詞不組讀音鍵、不配置記憶體。
func BenchmarkReadingLiftMiss(b *testing.B) {
	m := habitModel()
	habitEstablish(m, "程式")
	reading := zhuyin.ParseReading(habitReading)
	b.ReportAllocs()
	for b.Loop() {
		if m.ReadingLift("城市", reading) != 0 {
			b.Fatal("不該有分數")
		}
	}
}
