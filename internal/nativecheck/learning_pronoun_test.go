//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const pronounCueLimit = 256

func newPronounProbe(t *testing.T, extraCues int) *learningProbe {
	t.Helper()
	var entries []lexicon.Entry
	add := func(w, r string) {
		entries = append(entries, lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: 1})
	}
	for _, x := range [][2]string{
		{"他", "ㄊㄚ"}, {"她", "ㄊㄚ"}, {"你", "ㄋㄧˇ"}, {"妳", "ㄋㄧˇ"},
		{"他們", "ㄊㄚ ㄇㄣ˙"}, {"她們", "ㄊㄚ ㄇㄣ˙"}, {"吉他", "ㄐㄧˊ ㄊㄚ"}, {"崇她社", "ㄔㄨㄥˊ ㄊㄚ ㄕㄜˋ"},
		{"男朋友", "ㄋㄢˊ ㄆㄥˊ ㄧㄡˇ"}, {"朋友們", "ㄆㄥˊ ㄧㄡˇ ㄇㄣ˙"}, {"很好", "ㄏㄣˇ ㄏㄠˇ"},
		{"甲甲", "ㄐㄧㄚˇ ㄐㄧㄚˇ"}, {"乙乙", "ㄧˇ ㄧˇ"}, {"丙丙", "ㄅㄧㄥˇ ㄅㄧㄥˇ"},
		{"丁丁", "ㄉㄧㄥ ㄉㄧㄥ"}, {"戊戊", "ㄨˋ ㄨˋ"}, {"啊啊", "ㄚ ㄚ"},
	} {
		add(x[0], x[1])
	}
	for i := range extraCues {
		add("線索"+string(rune('一'+i)), "ㄒㄧㄢˋ ㄙㄨㄛˇ ㄧ")
	}
	return learningPack(t, entries, lm.NewMem())
}

func (p *learningProbe) pronoun(word string, source int, cue string) {
	p.t.Helper()
	p.add(fmt.Sprintf("L\t%d:%d,0:%d\t", source, p.entry(word), p.entry(cue)))
}

func (p *learningProbe) pronounRecord(i int, key string) map[string]any {
	p.t.Helper()
	r := tableOf(tableOf(p.store(i), "Pronouns"), key)
	if r == nil {
		p.t.Fatalf("沒有 %s 的代名詞紀錄", key)
	}
	return r
}

func TestPronounSites(t *testing.T) {
	p := newPronounProbe(t, 0)
	// 已有變體習慣，讓末尾手選「他」建立否決線索，直接核對被記下的鄰詞。
	p.load(`{"Format":8,"Pronouns":{"他":{"All":{"Variant":5,"ManualVariant":5}}}}`, 0)
	p.add(fmt.Sprintf("L\t0:%d,1:%d,0:%d,1:%d\t", p.entry("吉他"), p.entry("她們"), p.entry("男朋友"), p.entry("他")))
	i := p.snapshot()
	p.run()
	h := p.pronounRecord(i, "他")
	all, cues := tableOf(h, "All"), tableOf(h, "Cues")
	if h["Serial"] != 2.0 || all["ManualVariant"] != 6.0 || all["ManualNeutral"] != 1.0 || len(cues) != 3 {
		t.Fatalf("只有她們和他是代名詞 %v", h)
	}
	for _, cue := range []string{"吉他", "他們", "男朋友"} {
		if tableOf(cues, cue)["ManualNeutral"] != 1.0 {
			t.Fatalf("未將 %s 記為中性字線索 %v", cue, cues)
		}
	}
	if tableOf(cues, "他們")["ManualVariant"] != 0.0 {
		t.Fatalf("不能把自己當成線索 %v", cues)
	}
}

func TestPronounGlobalHabit(t *testing.T) {
	p := newPronounProbe(t, 0)
	for range 20 {
		p.pronoun("妳", learnPassive, "朋友們")
	}
	passive := p.add("v\t你\t朋友們")
	saved := p.snapshot()
	p.add("R\t\t")
	var picks []int
	for _, cue := range []string{"甲甲", "乙乙", "丙丙", "丁丁", "戊戊"} {
		p.pronoun("妳", learnManual, cue)
		picks = append(picks, p.add("v\t你\t"))
	}
	unrelated := p.add("v\t他\t")
	for range 8 {
		p.submit("", "你", learnPassive)
	}
	neutral := p.add("v\t你\t")
	p.run()
	p.want(passive, "0")
	if len(tableOf(p.pronounRecord(saved, "你"), "Cues")) != 0 {
		t.Fatal("被動接受不應建立線索")
	}
	for i, step := range picks {
		p.want(step, fmt.Sprint(btoi(i == 4)))
	}
	p.want(unrelated, "0")
	p.want(neutral, "0")
}

func TestPronounFixedWordsAreNotSites(t *testing.T) {
	p := newPronounProbe(t, 0)
	p.submit("", "崇她社", learnManual)
	fixed := p.snapshot()
	p.submit("崇她社", "她", learnManual)
	single := p.snapshot()
	p.run()
	if len(tableOf(p.store(fixed), "Pronouns")) != 0 || p.pronounRecord(single, "他")["Serial"] != 1.0 {
		t.Fatal("崇她社是固定詞，只有單字她能建立習慣")
	}
}

func TestPronounCueCreationAndEviction(t *testing.T) {
	const count = pronounCueLimit + 20
	p := newPronounProbe(t, count)
	p.pronoun("他", learnManual, "男朋友")
	initial := p.snapshot()
	for i := range count {
		p.pronoun("她", learnManual, "線索"+string(rune('一'+i)))
	}
	p.pronoun("她", learnManual, "啊啊")
	full := p.snapshot()
	global := p.add("v\t他\t")
	p.pronoun("他", learnManual, "男朋友")
	blocked := p.add("v\t他\t男朋友")
	end := p.roundtrip()
	p.run()
	if len(tableOf(p.pronounRecord(initial, "他"), "Cues")) != 0 {
		t.Fatal("沒有變體習慣時不應建立否決線索")
	}
	cues := tableOf(p.pronounRecord(full, "他"), "Cues")
	if len(cues) != pronounCueLimit || cues["啊啊"] == nil || cues["線索一"] != nil {
		t.Fatalf("應淘汰最舊線索並保留啊啊，現有 %d 筆", len(cues))
	}
	p.want(global, "1")
	p.want(blocked, "0")
	p.checkedStore(end)
	cues = tableOf(p.pronounRecord(end, "他"), "Cues")
	if tableOf(cues, "男朋友")["LastManual"] != -1.0 || len(cues) != pronounCueLimit {
		t.Fatal("推翻變體習慣後應保留否決線索")
	}
}

func TestPronounForgetOnlyPronounWords(t *testing.T) {
	p := newPronounProbe(t, 0)
	p.pronoun("她", learnManual, "男朋友")
	before := p.snapshot()
	p.add("X\t崇她社\t1")
	fixed := p.snapshot()
	p.add("X\t她們\t1")
	removed := p.snapshot()
	p.run()
	if !compareValue(p.pronounRecord(before, "他"), p.pronounRecord(fixed, "他")) || tableOf(p.store(removed), "Pronouns")["他"] != nil {
		t.Fatal("撤銷崇她社應保留習慣，撤銷她們才清掉")
	}
}

func TestPronounSuggestedIsNotExplicit(t *testing.T) {
	p := newPronounProbe(t, 0)
	p.add(fmt.Sprintf("L\t4:%d,4:%d\t", p.entry("她"), p.entry("很好"))) // ZC_SUGGESTED
	i := p.snapshot()
	p.run()
	h := p.pronounRecord(i, "他")
	all := tableOf(h, "All")
	if all["ManualVariant"] != 0.0 || all["Variant"] != 0.25 || len(tableOf(h, "Cues")) != 0 {
		t.Fatalf("接受提示應只算被動使用 %v", h)
	}
}
