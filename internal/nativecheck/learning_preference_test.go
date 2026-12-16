//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const habitReading = "ㄔㄥˊ ㄕˋ"
const habitLimit = 3.5

var habitContexts = []string{"的", "用", "寫", "看", "這個"}

func habitEntries() []lexicon.Entry {
	var entries []lexicon.Entry
	for _, x := range [][2]string{
		{"程式", habitReading}, {"城市", habitReading}, {"的", "ㄉㄜ˙"}, {"用", "ㄩㄥˋ"}, {"寫", "ㄒㄧㄝˇ"}, {"看", "ㄎㄢˋ"},
		{"這個", "ㄓㄜˋ ㄍㄜ˙"}, {"獨詞", "ㄉㄨˊ ㄘˊ"}, {"在", "ㄗㄞˋ"}, {"再", "ㄗㄞˋ"},
	} {
		entries = append(entries, lexicon.Entry{Surface: x[0], Reading: zhuyin.ParseReading(x[1]), PRW: 1})
	}
	return entries
}

func newHabitProbe(t *testing.T) *learningProbe {
	t.Helper()
	p := learningPack(t, habitEntries(), lm.NewMem())
	p.day(100)
	return p
}

func (p *learningProbe) establish(word string) {
	for day := 100; day < 103; day++ {
		p.submit("的", word, learnManual)
		p.submit("用", word, learnManual)
		p.day(day + 1)
	}
}

// lift 同時查詢該詞當下的習慣分與衰減後的手選證據。
func (p *learningProbe) lift(word string) int {
	p.t.Helper()
	return p.add(fmt.Sprintf("lift\t\t%d", p.entry(word)))
}

func (p *learningProbe) score(i int) float64 {
	p.t.Helper()
	n := p.numbers(i, 2)
	if n[0] < 0 || n[0] > habitLimit || n[1] < 0 {
		p.t.Fatalf("第 %d 步習慣分或手選證據超出範圍 %v", i+1, n)
	}
	return n[0]
}

func (p *learningProbe) confirmed(i int) map[string]any {
	p.t.Helper()
	return tableOf(p.store(i), "Confirmed")
}

func (p *learningProbe) confirmedLong(i int, word string) float64 {
	p.t.Helper()
	v, ok := tableOf(p.confirmed(i), word+"\t"+habitReading)["Long"].(float64)
	if !ok {
		p.t.Fatalf("沒有 %s 的手選證據 %s", word, p.replies[i])
	}
	return v
}

func TestHabitNeedsMoreThanOnePick(t *testing.T) {
	p := newHabitProbe(t)
	p.submit("的", "程式", learnManual)
	once := p.lift("程式")
	for range 40 {
		p.submit("", "程式", learnPassive)
	}
	many := p.lift("程式")
	p.run()
	if p.score(once) != 0 || p.score(many) != 0 {
		t.Fatal("一次手選加同一天大量使用不該有習慣分")
	}
}

// #218 同一天分散在多個語境，仍共用每日上限。
func TestHabitDailyCapAcrossContexts(t *testing.T) {
	p := newHabitProbe(t)
	for i := range 12 {
		p.submit(habitContexts[i%len(habitContexts)], "程式", learnManual)
	}
	saved := p.snapshot()
	first := p.lift("程式")
	p.day(101)
	p.submit("的", "程式", learnManual)
	second := p.lift("程式")
	p.day(102)
	p.submit("用", "程式", learnManual)
	third := p.lift("程式")
	p.run()
	if n := p.confirmedLong(saved, "程式"); n <= 0 || n > 1 {
		t.Fatalf("每日手選上限 %g", n)
	}
	if p.score(first) != 0 || p.score(second) != 0 || p.score(third) <= 0 {
		t.Fatalf("第三天才應加分 %s / %s / %s", p.replies[first], p.replies[second], p.replies[third])
	}
}

func TestHabitSeparatesPicksFromPassiveUse(t *testing.T) {
	passive, manual, never := newHabitProbe(t), newHabitProbe(t), newHabitProbe(t)
	passive.submit("的", "程式", learnManual)
	manual.submit("的", "程式", learnManual)
	for day := 101; day < 115; day++ {
		for _, p := range []*learningProbe{passive, manual, never} {
			p.day(day)
		}
		passive.submit("", "程式", learnPassive)
		manual.submit("的", "程式", learnManual)
		for range 4 {
			never.submit("", "程式", learnPassive)
		}
	}
	a, b, c := passive.snapshot(), manual.snapshot(), never.snapshot()
	full, none := manual.lift("程式"), never.lift("程式")
	passive.run()
	manual.run()
	never.run()
	if passive.confirmedLong(a, "程式") >= manual.confirmedLong(b, "程式") || manual.score(full) != habitLimit {
		t.Fatal("反覆手選應有較多證據並拿到全部分數")
	}
	if len(never.confirmed(c)) != 0 || never.score(none) != 0 {
		t.Fatal("純被動使用不能自行建立習慣")
	}
}

func TestHabitOnePickPlusUseAcrossDays(t *testing.T) {
	p := newHabitProbe(t)
	p.submit("的", "程式", learnManual)
	for day := 101; day <= 104; day++ {
		p.day(day)
		for range 4 {
			p.submit("", "程式", learnPassive)
		}
	}
	i := p.lift("程式")
	p.run()
	if p.score(i) <= 0 {
		t.Fatal("一次手選後跨日使用應生效")
	}
}

func TestHabitNeedsToDominateTheReading(t *testing.T) {
	p := newHabitProbe(t)
	p.establish("程式")
	full := p.lift("程式")
	for day := 104; day < 110; day++ {
		p.day(day)
		for range 4 {
			p.submit("", "城市", learnPassive)
		}
	}
	reduced := p.lift("程式")
	p.run()
	if p.score(reduced) >= p.score(full) {
		t.Fatalf("另一個詞常用之後分數應下降 %s → %s", p.replies[full], p.replies[reduced])
	}
}

func TestHabitContestedByRivalPicks(t *testing.T) {
	p := newHabitProbe(t)
	p.establish("程式")
	before := p.lift("程式")
	p.submit("這個", "城市", learnManual)
	after := p.lift("程式")
	// 變換前文，避免反覆選同一組詞後晉升個人片語。
	for i := range 8 {
		p.day(104 + i)
		p.submit(habitContexts[i%len(habitContexts)], "城市", learnManual)
	}
	old, newWord := p.lift("程式"), p.lift("城市")
	saved := p.snapshot()
	p.run()
	a, b := p.numbers(before, 2)[1], p.numbers(after, 2)[1]
	if b >= a || b <= 0 || p.score(after) <= 0 {
		t.Fatalf("一次反向選取應扣減但保留習慣 %g → %g", a, b)
	}
	if p.score(old) != 0 || p.score(newWord) <= 0 {
		t.Fatalf("反向選取追上後應改為城市 %s", p.replies[saved])
	}
	if rec := tableOf(p.confirmed(saved), "程式\t"+habitReading); rec != nil && rec["Long"].(float64) < 0 {
		t.Fatal("手選紀錄不可為負")
	}
}

func TestHabitDecaysUnlessKeptInUse(t *testing.T) {
	idle, used := newHabitProbe(t), newHabitProbe(t)
	idle.establish("程式")
	used.establish("程式")
	for i := 1; i <= 12; i++ {
		idle.day(103 + 15*i)
		used.day(103 + 15*i)
		for range 4 {
			used.submit("", "程式", learnPassive)
		}
	}
	off, on := idle.lift("程式"), used.lift("程式")
	saved := used.snapshot()
	idle.run()
	used.run()
	if idle.score(off) != 0 || used.score(on) <= 0 || used.confirmedLong(saved, "程式") > 3 {
		t.Fatal("半年不用應衰退，持續使用應保留習慣但不增加手選證據")
	}
}

func TestHabitOnlyForContestedMultiSyllableWords(t *testing.T) {
	p := newHabitProbe(t)
	for day := 101; day <= 105; day++ {
		p.submit("", "再", learnManual)
		p.submit("", "獨詞", learnManual)
		p.day(day)
	}
	saved := p.snapshot()
	single, alone := p.lift("再"), p.lift("獨詞")
	p.run()
	if len(p.confirmed(saved)) != 1 || p.confirmed(saved)["獨詞\tㄉㄨˊ ㄘˊ"] == nil || p.score(single) != 0 || p.score(alone) != 0 {
		t.Fatalf("單字不記錄，沒有同音詞不加分 %s", p.replies[saved])
	}
}

func TestHabitSkipsTheSystemLeader(t *testing.T) {
	sys := lm.NewMem()
	sys.SetUni("程式", 1e-3)
	sys.SetUni("城市", 1e-5)
	for _, word := range []string{"程式", "城市"} {
		p := learningPack(t, habitEntries(), sys)
		p.day(100)
		p.establish(word)
		i := p.lift(word)
		p.run()
		if (p.score(i) > 0) != (word == "城市") {
			t.Fatalf("只該給系統次選加分 %s %s", word, p.replies[i])
		}
	}
}

func TestHabitIgnoresCompletionAndFuzzy(t *testing.T) {
	p := newHabitProbe(t)
	p.submit("", "程式", learnCompletion)
	p.submit("", "程式", learnSkip) // 模糊音與未完成輸入都以 ZC_SKIP 提交。
	saved := p.snapshot()
	p.run()
	if len(p.confirmed(saved)) != 0 {
		t.Fatalf("補全和跳過的片段不應留下手選紀錄 %s", p.replies[saved])
	}
}

func TestHabitIgnoresRejectedCorrectionRange(t *testing.T) {
	entries := habitEntries()
	for i, e := range entries {
		if e.Surface == "城市" {
			entries[i].Correction = true
		}
	}
	p := learningPack(t, entries, lm.NewMem())
	p.day(100)
	p.add(fmt.Sprintf("L\t1:%d\tR0:%d", p.entry("程式"), p.entry("城市")))
	saved := p.snapshot()
	p.run()
	if len(p.confirmed(saved)) != 0 || tableOf(p.store(saved), "Rejects")["城市\t"+habitReading] != 1.0 {
		t.Fatalf("推翻自動修正應記拒絕，不留手選紀錄 %s", p.replies[saved])
	}
}

func TestHabitFollowsUnlearnForgetRestore(t *testing.T) {
	for i, name := range []string{"unlearn", "forget"} {
		t.Run(name, func(t *testing.T) {
			p := newHabitProbe(t)
			p.establish("程式")
			p.submit("這個", "城市", learnManual)
			before, saved := p.lift("程式"), p.snapshot()
			p.add(fmt.Sprintf("X+\t程式\t%d", i))
			removed, dropped := p.lift("程式"), p.snapshot()
			p.add("Z\t1\t")
			after, restored := p.lift("程式"), p.snapshot()
			p.run()
			rival := "城市\t" + habitReading
			if p.score(before) <= 0 || p.score(removed) != 0 || p.score(after) != p.score(before) {
				t.Fatalf("復原前後分數不符 %s → %s → %s", p.replies[before], p.replies[removed], p.replies[after])
			}
			if p.confirmed(saved)[rival] == nil || !compareValue(p.confirmed(dropped), map[string]any{rival: p.confirmed(saved)[rival]}) || !compareValue(p.confirmed(saved), p.confirmed(restored)) {
				t.Fatalf("手選紀錄移除或復原不完整 %v → %v → %v", p.confirmed(saved), p.confirmed(dropped), p.confirmed(restored))
			}
		})
	}
}

func TestHabitPrunedAfterDecay(t *testing.T) {
	p := newHabitProbe(t)
	p.establish("程式")
	p.day(503)
	stats := p.add("p\t\t0")
	saved := p.snapshot()
	p.run()
	if fields := strings.Split(p.replies[stats], ","); len(fields) != 10 || fields[7] != "1" || len(p.confirmed(saved)) != 0 {
		t.Fatalf("衰減殆盡應清掉手選紀錄 %s %v", p.replies[stats], p.confirmed(saved))
	}
}

// 格式 5 的舊檔照讀：手選紀錄由留下的更正推回，同一天的多筆更正只算每日上限，
// 不用一般計數補造歷史；存回去是新格式，再讀回來結果相同。
func TestStoreFormat5SeedsConfirmedFromCorrections(t *testing.T) {
	const day1, day2 = 100 * 86400, 101 * 86400
	old := fmt.Sprintf(`{"Format":5,
		"Corrections":{
			"%[1]s\tㄉㄜ˙\t":{"Reading":"%[1]s","Left":"ㄉㄜ˙","Word":"程式","Updated":%[2]d,"Serial":1},
			"%[1]s\tㄩㄥˋ\t":{"Reading":"%[1]s","Left":"ㄩㄥˋ","Word":"程式","Updated":%[2]d,"Serial":2},
			"%[1]s\tㄒㄧㄝˇ\t":{"Reading":"%[1]s","Left":"ㄒㄧㄝˇ","Word":"程式","Updated":%[3]d,"Serial":3},
			"ㄗㄞˋ\t\t":{"Reading":"ㄗㄞˋ","Word":"再","Updated":%[3]d,"Serial":4}},
		"Uni":{"程式":99,"城市":3},"Uses":{"程式":400},"Total":102,"Readings":{"城市\t%[1]s":true},
		"Time":%[3]d,"TimeSet":true}`, habitReading, day1, day2)
	p := newHabitProbe(t)
	p.load(old, 0)
	end := p.roundtrip()
	p.run()
	s := p.checkedStore(end)
	if n := p.confirmedLong(end, "程式"); n <= 0.75 || n > 1.75 || len(p.confirmed(end)) != 1 || tableOf(s, "Uni")["程式"] != 99.0 {
		t.Fatalf("格式 5 應只從多字更正推回手選證據，並套用每日上限 %s", p.replies[end])
	}
}

func TestStoreFormat6KeepsConfirmedAsSaved(t *testing.T) {
	p := newHabitProbe(t)
	p.load(fmt.Sprintf(`{"Format":6,"Confirmed":null,"Corrections":{"%[1]s\t\t":{"Reading":"%[1]s","Word":"程式","Updated":100}}}`, habitReading), 0)
	saved := p.snapshot()
	p.submit("用", "程式", learnManual)
	after := p.snapshot()
	p.run()
	if len(p.confirmed(saved)) != 0 || p.confirmedLong(after, "程式") != 0.75 {
		t.Fatalf("格式 6 空白紀錄不得從更正推回，仍須可寫 %v → %v", p.confirmed(saved), p.confirmed(after))
	}
}

func TestHabitEmptyStore(t *testing.T) {
	p := newHabitProbe(t)
	i := p.lift("程式")
	saved := p.snapshot()
	p.run()
	if p.score(i) != 0 || len(p.confirmed(saved)) != 0 {
		t.Fatal("空白個人資料不應有分數或手選紀錄")
	}
}

func TestHabitIndexFollowsStoreSwap(t *testing.T) {
	p := newHabitProbe(t)
	p.establish("程式")
	before := p.lift("程式")
	p.load(fmt.Sprintf(`{"Format":8,"Time":%[1]d,"TimeSet":true,"Confirmed":{"城市\t%[2]s":{"Long":2,"Updated":%[1]d}},"EvidenceByWord":{"城市":{"Long":2,"Updated":%[1]d}}}`, 103*86400, habitReading), 0)
	old, newWord := p.lift("程式"), p.lift("城市")
	p.run()
	if p.score(before) <= 0 || p.score(old) != 0 || p.score(newWord) <= 0 {
		t.Fatalf("重載後應只保留新資料的習慣 %s → %s / %s", p.replies[before], p.replies[old], p.replies[newWord])
	}
}
