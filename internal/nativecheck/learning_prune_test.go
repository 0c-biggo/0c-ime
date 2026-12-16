//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #129 沿用原 pruneFixture 的第 60 天存檔。每天五次「我想吃」與二十組
// 只出現一次的詞對，每十天手選「親子丼」。冷門詞對不在系統詞庫裡。
const pruneLastDay = 20059

func newPruneProbe(t *testing.T) (*learningProbe, []string) {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
	}{
		{"我", "ㄨㄛˇ", 0.02}, {"想", "ㄒㄧㄤˇ", 0.005}, {"吃", "ㄔ", 0.003}, {"親子", "ㄑㄧㄣ ㄗˇ", 1e-5},
		{"景", "ㄐㄧㄥˇ", 1e-4}, {"警", "ㄐㄧㄥˇ", 5e-5}, {"丼", "ㄐㄧㄥˇ", 1e-7},
	} {
		entries = append(entries, lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.uni)
	}
	sys.SetBi("我", "想", 0.05)
	sys.SetBi("想", "吃", 0.02)
	p := learningPack(t, entries, sys)
	var raw json.RawMessage
	if err := loadRecorded("prune_user", &raw); err != nil {
		t.Fatal(err)
	}
	state := fixedStore(t, string(raw))
	pairs := tableOf(state, "Bi")
	if len(pairs) != 2407 || len(tableOf(state, "EvidenceByContext")) != len(pairs) || state["Time"] != float64(pruneLastDay*86400) {
		t.Fatal("清理測資不完整")
	}
	for k := range tableOf(state, "EvidenceByContext") {
		if _, ok := pairs[k]; !ok {
			t.Fatalf("補全證據缺少詞對 %q", k)
		}
	}
	p.load(string(raw), 0)
	return p, slices.Sorted(maps.Keys(pairs))
}

// 每個前文的分母是它全部詞對的總和。所有詞頻的總和也要等於 Total。
func checkPrunedCounts(t *testing.T, s map[string]any) {
	t.Helper()
	sum := map[string]float64{}
	for k, v := range tableOf(s, "Bi") {
		left, _, ok := strings.Cut(k, "\t")
		if !ok {
			t.Fatalf("詞對格式錯誤 %q", k)
		}
		sum[left] += v.(float64)
	}
	ctx := tableOf(s, "Ctx")
	if len(ctx) != len(sum) {
		t.Fatalf("前文有 %d 筆，詞對涵蓋 %d 種前文", len(ctx), len(sum))
	}
	for left, n := range sum {
		if v, ok := ctx[left].(float64); !ok || math.Abs(v-n) > 1e-9*max(1, n) {
			t.Fatalf("Ctx[%s]=%v，Σ Bi=%g", left, ctx[left], n)
		}
	}
	total := 0.
	for _, v := range tableOf(s, "Uni") {
		total += v.(float64)
	}
	if math.Abs(total-s["Total"].(float64)) > 1e-9*max(1, total) {
		t.Fatalf("Total=%v，Σ Uni=%g", s["Total"], total)
	}
	for _, field := range []string{"Bi", "Uni"} {
		for k := range tableOf(s, field+"Readings") {
			if _, ok := tableOf(s, field)[k]; !ok {
				t.Fatalf("清理後殘留 %sReadings[%q]", field, k)
			}
		}
	}
}

func TestPruneKeepsExplicitChoicesAndScores(t *testing.T) {
	p, pairs := newPruneProbe(t)
	// 保留清理前的全部查詢鍵，即使 C 已刪除計數也要再查機率與補全證據。
	measure := func() int {
		saved := p.snapshot()
		for _, k := range pairs {
			p.add("prob\t" + k)
			p.add("U\t" + k)
		}
		return saved
	}
	type checkpoint struct{ day, before, after int }
	var checks []checkpoint
	for _, day := range []int{0, 365, 4 * 365} {
		p.day(pruneLastDay + day)
		before := measure()
		p.add("p\t\t0")
		checks = append(checks, checkpoint{day, before, measure()})
	}
	p.run()
	for _, c := range checks {
		a, b := p.store(c.before), p.store(c.after)
		for _, field := range []string{"Corrections", "CorrectionSerial", "Readings", "Picked", "Phrases", "PhraseOrder", "Tombstones", "Rejects", "Pronouns", "English", "EmojiRecent", "EmojiStats", "PaletteTab", "SymbolRecent", "SymbolStats"} {
			if a[field] == nil || !compareValue(a[field], b[field]) {
				t.Fatalf("第 %d 天明確選擇 %s 被清理改動或遺失", c.day, field)
			}
		}
		if tableOf(b, "Uni")["親子丼"] == nil {
			t.Fatalf("第 %d 天遺失個人片語的計數", c.day)
		}
		for j, k := range pairs {
			i := c.before + 1 + 2*j
			h := c.after + 1 + 2*j
			old, now := p.numbers(i, 1)[0], p.numbers(h, 1)[0]
			if old <= 0 || now <= 0 || math.Abs(math.Log(now/old)) > 0.01 {
				t.Fatalf("第 %d 天詞對 %q 機率 %g → %g", c.day, k, old, now)
			}
			if x, y := p.evidence(i+1), p.evidence(h+1); math.Abs(x-y) > 1.25*0.05 {
				t.Fatalf("第 %d 天詞對 %q 補全證據 %g → %g", c.day, k, x, y)
			}
		}
		checkPrunedCounts(t, b)
	}
	end := p.store(checks[len(checks)-1].after)
	for k, n := range map[string]int{"Bi": 1, "Uni": 3, "EvidenceByContext": 1, "EvidenceByWord": 3} {
		if got := len(tableOf(end, k)); got != n {
			t.Fatalf("四年後 %s 應只剩 %d 筆，實際 %d", k, n, got)
		}
	}
}

func TestPruneCapsKeepStrongest(t *testing.T) {
	p, _ := newPruneProbe(t)
	p.add("p\t100,80,60\t0") // 詞對、前文證據、各詞資料分別設定上限，停用衰減門檻。
	end := p.roundtrip()
	p.run()
	s := p.checkedStore(end)
	for field, n := range map[string]int{"Bi": 100, "EvidenceByContext": 80, "Uni": 60, "EvidenceByWord": 60} {
		if got := len(tableOf(s, field)); got != n {
			t.Fatalf("%s 清理後有 %d 筆，預期 %d", field, got, n)
		}
	}
	for _, k := range []string{"我\t想", "想\t吃"} {
		if tableOf(s, "Bi")[k] == nil || tableOf(s, "EvidenceByContext")[k] == nil {
			t.Fatalf("每天用的 %q 計數或證據消失", k)
		}
	}
	for _, w := range []string{"親子丼", "丼", "警"} {
		if tableOf(s, "Uni")[w] == nil {
			t.Fatalf("明確選過的 %q 被淘汰", w)
		}
	}
	checkPrunedCounts(t, s)
}

func TestPruneIfDueOncePerDay(t *testing.T) {
	p, _ := newPruneProbe(t)
	p.day(pruneLastDay + 400)
	first := p.add("p\t\t1")
	saved := p.snapshot()
	same := p.add("p\t\t1")
	forced := p.add("p\t\t0")
	again := p.snapshot()
	p.day(pruneLastDay + 401)
	next := p.add("p\t\t1")
	p.run()
	p.want(first, "1,0,0,4,4,2406,2404,0,0,0")
	p.want(same, "0,0,0,0,0,0,0,0,0,0")
	p.want(forced, "1,0,0,0,0,0,0,0,0,0")
	p.want(again, p.replies[saved])
	if !strings.HasPrefix(p.replies[next], "1,") {
		t.Fatalf("隔天未再清理 %s", p.replies[next])
	}
}

func TestPrunedStoreKeepsFormat(t *testing.T) {
	p, _ := newPruneProbe(t)
	p.day(pruneLastDay + 400)
	p.add("p\t\t0")
	end := p.roundtrip()
	p.run()
	checkPrunedCounts(t, p.checkedStore(end))
	p.want(end, p.replies[end-2])
}
