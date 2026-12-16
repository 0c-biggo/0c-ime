//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestIgnoredSuggestionEqualsTypingWithoutSuggestions(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		sys.SetUni("麻煩", .01)
		return lex, sys
	}
	evidence := func(disabled bool) float64 {
		t.Helper()
		s := openProbe(t, words, "s\t0\t0")
		if disabled {
			s.fixture("disable_suggestions", "")
		}
		snap := s.reading("ㄇㄚˊ")
		if disabled && snap.Suggestion != "" || !disabled && snap.Suggestion != "煩" {
			t.Fatalf("停用建議 %t，收到 %q", disabled, snap.Suggestion)
		}
		s.reading("ㄈㄢˊ")
		if snap := s.key(proto.KeyEnter); snap.Commit != "麻煩" {
			t.Fatalf("送出 %q", snap.Commit)
		}
		usage := strings.Fields(s.query("U\t\t麻煩"))
		if len(usage) != 6 {
			t.Fatal(usage)
		}
		value, err := strconv.ParseFloat(usage[4], 64)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	if x, y := evidence(false), evidence(true); x != y || x <= 0 {
		t.Fatalf("忽略建議不應被當成拒絕或接受：%g vs %g", x, y)
	}
}

func TestLocalEvidenceRebuiltFromRequestsAndCompletionIsNotManual(t *testing.T) {
	data := evidencePack(t, false)
	s := openDataProbe(t, data, "s\t0\t0")
	var requests []proto.Request
	do := func(r proto.Request) proto.Snapshot { requests = append(requests, r); return s.send(r) }
	for _, y := range zhuyin.ParseReading("ㄒㄧㄣ ㄊㄨˊ ㄅㄧㄥˋ ㄒㄧㄣ ㄊㄨˊ") {
		for _, k := range layout.Standard.Keys(y) {
			do(proto.Request{Type: proto.Key, Key: string(k)})
		}
	}
	do(proto.Request{Type: proto.Cursor, To: 0})
	c := do(proto.Request{Type: proto.Candidates, Length: 1}).Candidates
	if c == nil {
		t.Fatal("缺少重播候選")
	}
	picked := false
	for _, v := range c.Items {
		if v.Text == "新" {
			do(proto.Request{Type: proto.Select, Index: v.ID})
			picked = true
			break
		}
	}
	if !picked {
		t.Fatal("候選沒有新")
	}
	want := s.last
	for range 2 {
		reconnected := openDataProbe(t, data, "s\t0\t0")
		for _, r := range requests {
			reconnected.send(r)
		}
		if !reflect.DeepEqual(want, reconnected.last) || reconnected.store().Total != 0 {
			t.Fatal("重播須重建相同暫時證據，不累加永久學習")
		}
	}
	s.fixture("completion", "")
	if got := s.observedSnapshot(t, "view").Text(); got != "新圖並心圖" {
		t.Fatal("Tab 來源不得當成手選擴散", got)
	}
}
