//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
)

func (p *learningProbe) day(n int) { p.add(fmt.Sprintf("T\t%d\t", n*86400)) }
func (p *learningProbe) dictionary(d *english.Dictionary) int {
	dir := p.t.TempDir()
	dataWrite(p.t, dir, "words", d.Encode())
	return p.add("words\t" + filepath.Join(dir, "words") + "\t")
}

// e 指令的旗標依序為輔助輸入、明確手選、疑似拼錯。每一行代表一次提交。
func (p *learningProbe) suggestions(i int, correction bool, want ...string) {
	p.t.Helper()
	parts := strings.Split(p.replies[i], "|")
	if len(parts) != 3 {
		p.t.Fatalf("英文候選回覆格式錯誤 %q", p.replies[i])
	}
	var got []string
	for _, item := range strings.Fields(parts[1+btoi(correction)]) {
		w, _, _ := strings.Cut(item, ",")
		got = append(got, w)
	}
	if !slices.Equal(got, want) {
		p.t.Fatalf("%q 候選 %v，預期 %v", p.commands[i], got, want)
	}
}

func TestEnglishIndependentConfirmationsDailyCapAndDecay(t *testing.T) {
	p := newLearningProbe(t)
	dict := p.dictionary(english.New(nil))
	p.day(100)
	first := p.add("e\t0LingxiCorn,0LingxiCorn\tlingxicorn")
	one := p.add("w\t\t")
	for i := 1; i < 100; i++ {
		p.add("e\t0LingxiCorn,0LingxiCorn\tlingxicorn")
	}
	many := p.add("w\t\t")
	p.day(101)
	known := p.add("e\t0LingxiCorn\tlingxicorn")
	prefix := p.add("query\t0,1,3\tLingxi")
	correction := p.add("query\t0,1,3\tlingxicorm")
	p.day(301)
	stale := p.add("e\t\tlingxicorn")
	late := p.add("query\t0,1,3\tLingxi")
	p.run()
	p.want(dict, "1")
	p.want(first, "1,0,LingxiCorn")
	for _, x := range []struct {
		i    int
		want float64
	}{{one, 1}, {many, 2}} {
		e := tableOf(p.store(x.i), "English")["lingxicorn"].(map[string]any)
		if e["Confirmed"] != x.want || e["Days"] != 1.0 {
			t.Fatalf("重複提交或每日上限 %v", e)
		}
	}
	p.want(known, "1,1,LingxiCorn")
	p.suggestions(prefix, false, "LingxiCorn")
	p.suggestions(correction, true, "LingxiCorn")
	p.want(stale, "1,0,LingxiCorn")
	p.suggestions(late, false)
}

func TestEnglishLikelyTypoNeedsMoreIndependentDays(t *testing.T) {
	p := newLearningProbe(t)
	var early []int
	for day := 100; day < 103; day++ {
		p.day(day)
		for range 20 {
			early = append(early, p.add("e\t4recieve\trecieve"))
		}
	}
	p.day(103)
	p.add("e\t4recieve\trecieve")
	known := p.add("e\t4recieve\trecieve")
	before := p.add("w\t\t")
	for range 100 {
		p.add("e\t1recieve\trecieve")
	}
	after := p.add("w\t\t")
	p.run()
	for _, i := range early {
		p.want(i, "1,0,recieve")
	}
	p.want(known, "1,1,recieve")
	confirmed := func(i int) any { return tableOf(p.store(i), "English")["recieve"].(map[string]any)["Confirmed"] }
	if confirmed(before) != confirmed(after) {
		t.Fatal("系統建議不能自己增加確認次數")
	}
}

func TestEnglishAssistanceForgetAndIdentifierProtection(t *testing.T) {
	p := newLearningProbe(t)
	for day := 100; day < 110; day++ {
		p.day(day)
		p.add("e\t1newWidget\tnewWidget")
	}
	empty := p.add("w\t\t")
	for _, s := range []string{"newWidget_52", "https://example.com", "C:\\Users\\kevin", "52", "Kelvin", "foo.bar", "中文"} {
		p.add("e\t0" + s + "\t" + s)
	}
	filtered := p.add("w\t\t")
	p.day(111)
	p.add("e\t0newWidget_52\tnewWidget_52")
	p.day(112)
	known := p.add("e\t0newWidget_52\tnewWidget_52")
	prefix := p.add("query\t0,1,2\tnewW")
	p.add("X\tNewWidget_52\t1")
	for day := 120; day < 140; day++ {
		p.day(day)
		p.add("e\t0newWidget_52,1newWidget_52\tnewWidget_52")
	}
	blocked := p.add("w\t\t")
	p.add("e\t2newWidget_52\tnewWidget_52")
	p.day(140)
	p.add("e\t0newWidget_52\tnewWidget_52")
	again := p.add("e\t0newWidget_52\tnewWidget_52")
	p.run()
	for _, i := range []int{empty, blocked} {
		if len(tableOf(p.store(i), "English")) != 0 {
			t.Fatalf("不應留下英文學習紀錄 %s", p.replies[i])
		}
	}
	if v := tableOf(p.store(filtered), "English"); len(v) != 1 || v["newwidget_52"] == nil {
		t.Fatalf("只應保留識別字 %v", v)
	}
	p.want(known, "1,1,newWidget_52")
	p.suggestions(prefix, false, "newWidget_52")
	p.want(again, "1,1,newWidget_52")
}

func TestEnglishNoSuggestCannotBeBypassedByPersonalization(t *testing.T) {
	p := newLearningProbe(t)
	dict := p.dictionary(english.NewFiltered([]english.Word{{Text: "forbidden", Weight: 10}}, []string{"forbidden"}))
	for day := 100; day < 103; day++ {
		p.day(day)
		p.add("e\t0forbidden\tforbidden")
	}
	known := p.add("e\t\tforbidden")
	system := p.add("query\t0,0,3\tforbidden")
	prefix := p.add("query\t0,1,3\tforb")
	correction := p.add("query\t0,1,3\tforbiden")
	p.run()
	p.want(dict, "1")
	p.want(known, "1,1,forbidden")
	if !strings.HasPrefix(p.replies[system], "1,") {
		t.Fatalf("系統詞典缺少測試詞 %q", p.replies[system])
	}
	p.suggestions(prefix, false)
	p.suggestions(correction, true)
}

func TestEnglishStoreBoundRoundTripAndLegacyMigration(t *testing.T) {
	p := newLearningProbe(t)
	p.day(100)
	for i := range 1024 + 20 {
		p.add(fmt.Sprintf("e\t0new_word_%04d\t", i))
	}
	before := p.add("w\t\t")
	p.add("B\t\t")
	after := p.add("w\t\t")
	var migrated []int
	for format := range 4 {
		p.load(fmt.Sprintf(`{"Format":%d,"Uni":{"人工":2},"Pronouns":{},"Total":2}`, format), 0)
		migrated = append(migrated, p.add("w\t\t"))
	}
	p.load(`{"Format":3,"English":{"invalid/url":{"Text":"invalid/url","Confirmed":10},"valid":{"Text":"valid","Confirmed":100000},"bad":{"Text":"bad","Days":20}}}`, 0)
	cleaned := p.add("w\t\t")
	// 新格式須拒絕讀取及寫回。J 也驗證寫回被擋下。
	p.load(`{"Format":9,"English":{"newWidget":{"Text":"newWidget"}}}`, 2)
	p.run()
	a, b := p.store(before), p.store(after)
	if len(tableOf(a, "English")) != 1024 || !compareValue(a, b) {
		t.Fatal("英文學習容量或存檔來回不符")
	}
	for format, i := range migrated {
		s := p.store(i)
		if s["Format"] != 8.0 || tableOf(s, "Uni")["人工"] != 2.0 || len(tableOf(s, "English")) != 0 {
			t.Fatalf("舊格式 %d 遷移錯誤 %v", format, s)
		}
	}
	if len(tableOf(p.store(cleaned), "English")) != 0 {
		t.Fatal("無效紀錄未清除")
	}
}
