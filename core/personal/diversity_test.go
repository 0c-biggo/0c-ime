package personal

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func diversityModel() *Model {
	sys := lm.NewMem()
	sys.SetUni("沒有", 0.002)
	sys.SetBi("在", "沒有", 0.002)
	sys.SetUni("丼", 0.0001)
	m := NewModel(lexicon.NewMem(), sys)
	m.AdvanceTime(100 * daySeconds)
	return m
}

// 直接改動 Go 參考引擎的 map 也要讓索引失效。衰減與機率另由 C 回歸。
func TestDiversityFollowsDirectEdits(t *testing.T) {
	m := diversityModel()
	m.observe("在", "這裡", m.P.WPassive)
	m.diversity("在")
	m.Store.Bi[pair("在", "新詞")] = 0.25
	m.Store.Ctx["在"] += 0.25
	want := m.diversity("在")
	m.diversityIndex = diversityIndex{}
	if got := m.diversity("在"); got != want {
		t.Fatalf("直接新增計數後應重算多樣性：%v，重算 %v", want, got)
	}
}

// 提交後增量更新，與整份重算完全相同，且不觸發重算（撤銷學習會改總量，下次查詢整份重算）。
func TestDiversityIncrementalMatchesRebuild(t *testing.T) {
	m := diversityModel()
	m.observe("在", "這裡", m.P.WPassive)
	m.diversity("在")
	built := reflect.ValueOf(m.diversityIndex.byLeft).UnsafePointer()
	for i := range 50 {
		m.Learn(Commit{Syls: zhuyin.ParseReading("ㄗㄞˋ ㄓㄜˋ ㄌㄧˇ"), Path: []Seg{{Word: "在", End: 1}, {Word: fmt.Sprintf("這%d", i%7), Start: 1, End: 3}}})
	}
	if !m.diversityValid() || reflect.ValueOf(m.diversityIndex.byLeft).UnsafePointer() != built {
		t.Fatal("提交後應增量更新，不整份重算")
	}
	same := func() {
		t.Helper()
		incremental := maps.Clone(m.diversityIndex.byLeft)
		m.diversityIndex = diversityIndex{}
		m.diversity("在")
		if !maps.Equal(incremental, m.diversityIndex.byLeft) {
			t.Fatalf("增量 %v，重算 %v", incremental, m.diversityIndex.byLeft)
		}
	}
	same()
	m.Forget("這3")
	m.diversity("在")
	m.Learn(Commit{Syls: zhuyin.ParseReading("ㄗㄞˋ ㄓㄜˋ ㄌㄧˇ"), Path: []Seg{{Word: "在", End: 1}, {Word: "這8", Start: 1, End: 3}}})
	same()
}
