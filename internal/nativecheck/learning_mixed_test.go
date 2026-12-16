//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"strings"
	"testing"
)

// k 指令帶入 session.h 的 action、開關、私人欄位、索引及按鍵。10 移動游標，9 選候選。
func (p *learningProbe) selectItem(at, index int) int {
	p.add(fmt.Sprintf("k\t10,0,0,%d\t", at))
	p.key("Down")
	return p.add(fmt.Sprintf("k\t9,0,0,%d\t", index))
}

func (p *learningProbe) committed(i int, want string) {
	p.t.Helper()
	if got := strings.Split(p.replies[i], "\t")[2]; got != want {
		p.t.Fatalf("第 %d 步提交 %q，應為 %q", i+1, got, want)
	}
}

// #208 在數字後按空白，只在使用者曾選擇注音且前字相同時套用。
func TestZhuyinHabitFirstTypeStaysLiteral(t *testing.T) {
	for keys, want := range map[string]string{
		"ji32 wu0 ": "我2 天", "ji31 ": "我1 ", "ji3, ": "我, ", "2 ": "2 ", "1 ": "1 ",
		"- ": "- ", ", ": ", ", "u.31 ek7": "有1 個", "2u42 ": "第2 ",
	} {
		p := newLearningProbe(t)
		first := p.mixed(keys)
		p.key("Enter")
		saved := p.add("w\t\t")
		p.run()
		p.preedit(first, want)
		if len(p.habits(saved)) != 0 {
			t.Fatalf("%q 沒選過卻留下紀錄", keys)
		}
	}
}

func TestZhuyinHabitBackPickDropsSpaceAndRestores(t *testing.T) {
	p := newLearningProbe(t)
	first := p.mixed("ji32 wu0 ")
	pick := p.selectItem(1, 1)
	back := p.selectItem(1, 1)
	second := p.selectItem(1, 1)
	end := p.key("Enter")
	p.run()
	p.preedit(first, "我2 天")
	p.preedit(pick, "我ㄉ天")
	if items := strings.Split(p.replies[back-1], "\t"); len(items) < 7 || items[5] != "ㄉ" || items[6] != "2 " {
		t.Fatalf("選回原按鍵的候選 %q", p.replies[back-1])
	}
	p.preedit(back, "我2 天")
	p.preedit(second, "我ㄉ天")
	p.committed(end, "我ㄉ天")
	for _, tc := range []struct {
		keys      string
		at, index int
		want      string
	}{
		{"ji31 wu0 ", 1, 1, "我ㄅ天"}, {"ji3, wu0 ", 1, 1, "我ㄝ天"},
		{"ji3a ", 1, 0, "我ㄇ"}, // a 接空白預設就顯示 ㄇ，原按鍵排在第二個。
		{"2 wu0 ", 0, 1, "ㄉ天"}, {"1 ", 0, 1, "ㄅ"}, {"- ", 0, 1, "ㄦ"}, {", ", 0, 1, "ㄝ"},
		{"ji32  ", 1, 1, "我ㄉ "}, {"ji32", 1, 1, "我ㄉ"},
	} {
		p := newLearningProbe(t)
		p.mixed(tc.keys)
		pick := p.selectItem(tc.at, tc.index)
		p.run()
		p.preedit(pick, tc.want)
	}
	p = newLearningProbe(t)
	p.add("s\t0\t2,1,1")
	for _, k := range "ji32 wu0 " {
		p.key(string(k))
	}
	pick = p.selectItem(2, 1)
	p.run()
	p.preedit(pick, "我ㄉ天")
}

func TestZhuyinHabitNarrowScope(t *testing.T) {
	p := newLearningProbe(t)
	unaffected := []string{"ji31 ", "ji3 2 ", "u.32 ", "5p 2k72 ", "2 ", "ji32wu0 ", "ji3 ", "ji3a ", "j3 2 "}
	var before, after []int
	for _, keys := range unaffected {
		before = append(before, p.mixed(keys))
	}
	p.pick("ji32 wu0 ", 1)
	short := p.mixed("ji32 ")
	full := p.mixed("ji32 wu0 ")
	two := p.mixed("2")
	for _, keys := range unaffected {
		after = append(after, p.mixed(keys))
	}
	p.pick("2 ", 0)
	head := p.mixed("2 ")
	space := p.mixed("ji3 2 ")
	other := p.mixed("u.32 ")
	p.pick("2k72 ", 1)
	same := p.mixed("5p 2k72 ")
	p.run()
	p.preedit(short, "我ㄉ")
	p.preedit(full, "我ㄉ天")
	p.preedit(two, "2")
	for j, i := range before {
		p.preedit(after[j], p.displayed(i))
	}
	p.preedit(head, "ㄉ")
	p.preedit(space, "我 2 ")
	p.preedit(other, "有2 ")
	p.preedit(same, "真的ㄉ")
}

func TestZhuyinHabitPendingPick(t *testing.T) {
	for _, space := range []bool{true, false} {
		p := newLearningProbe(t)
		p.mixed("ji32")
		p.key("Down")
		p.add("k\t9,0,0,1\t")
		keys, first, want := " ", "我ㄉ", "我ㄉ"
		if !space {
			keys, first, want = "wu0 ", "我ㄉ天", "我2 "
		}
		var typed int
		for _, k := range keys {
			typed = p.key(string(k))
		}
		p.key("Enter")
		saved := p.add("w\t\t")
		again := p.mixed("ji32 ")
		p.run()
		p.preedit(typed, first)
		p.preedit(again, want)
		if len(p.habits(saved)) != btoi(space) {
			t.Fatalf("按鍵 %q 的紀錄 %v", keys, p.habits(saved))
		}
	}
}

func TestZhuyinHabitOnlyFinalChoiceCounts(t *testing.T) {
	p := newLearningProbe(t)
	first := p.mixed("ji3c ")
	p.key("Enter")
	var checks []int
	checks = append(checks, p.add("w\t\t"))
	p.mixed("ji32 ")
	p.choose(1)
	p.key("Escape")
	checks = append(checks, p.add("w\t\t"))
	p.mixed("ji32 ")
	p.choose(1)
	back := p.selectItem(1, 1)
	p.key("Enter")
	checks = append(checks, p.add("w\t\t"))
	p.mixed("ji32 ")
	p.choose(1)
	tone := p.selectItem(1, 2)
	p.key("Enter")
	checks = append(checks, p.add("w\t\t"))
	p.mixed("ji32 ")
	p.choose(1)
	changed := p.selectItem(0, 1)
	p.key("Enter")
	last := p.add("w\t\t")
	p.run()
	p.preedit(first, "我ㄏ")
	p.preedit(back, "我2 ")
	p.preedit(tone, "我ㄉˊ")
	for _, i := range checks {
		if len(p.habits(i)) != 0 {
			t.Fatalf("第 %d 步不應留下紀錄 %v", i, p.habits(i))
		}
	}
	p.preedit(changed, "窩ㄉ")
	if h := p.habits(last); h["窩\tㄉ"] == nil || len(h) != 1 {
		t.Fatalf("前字應是提交時的「窩」 %v", h)
	}
}

func TestZhuyinHabitBackOut(t *testing.T) {
	p := newLearningProbe(t)
	p.pick("ji32 ", 1)
	p.mixed("ji32 wu0 ")
	keep := p.selectItem(1, 0)
	back := p.selectItem(1, 1)
	p.key("Enter")
	saved := p.add("w\t\t")
	again := p.mixed("ji32 wu0 ")
	p.pick("ji32 ", 1)
	p.mixed("ji32")
	p.key("Down")
	p.add("k\t9,0,0,0\t")
	literal := p.key(" ")
	p.key("Enter")
	next := p.mixed("ji32 ")
	p.pick("ji32 ", 1)
	p.mixed("ji32 ")
	p.choose(1)
	p.key("Escape")
	cancel := p.mixed("ji32 ")
	p.pick("ji32 ji32 ", 3)
	last := p.mixed("ji32 ")
	p.run()
	p.preedit(keep, "我ㄉ天")
	p.preedit(back, "我2 天")
	if len(p.habits(saved)) != 0 {
		t.Fatal("選回數字後應刪除紀錄")
	}
	p.preedit(again, "我2 天")
	p.preedit(literal, "我2 ")
	p.preedit(next, "我2 ")
	p.preedit(cancel, "我ㄉ")
	p.preedit(last, "我2 ")
}

func TestZhuyinHabitPrivateAndPaused(t *testing.T) {
	for _, private := range []bool{true, false} {
		p := newLearningProbe(t)
		action := func(code, index int, key string) int {
			return p.add(fmt.Sprintf("k\t%d,0,%d,%d\t%s", code, btoi(private), index, key))
		}
		protected := func() int {
			p.add("s\t0\t2")
			if !private {
				p.add("k\t7,1,0,0\t")
			}
			var i int
			for _, k := range "ji32 " {
				i = action(0, 0, string(k))
			}
			return i
		}
		protected()
		action(10, 1, "")
		menu := action(0, 0, "Down")
		picked := action(9, 1, "")
		action(0, 0, "Enter")
		empty := p.add("w\t\t")
		p.pick("ji32 ", 1)
		before := p.add("w\t\t")
		literal := protected()
		action(0, 0, "Enter")
		after := p.add("w\t\t")
		normal := p.mixed("ji32 ")
		p.run()
		if !strings.HasSuffix(p.replies[menu], "\t2\tㄉ") {
			t.Fatalf("保護狀態仍可選 ㄉ %q", p.replies[menu])
		}
		p.preedit(picked, "我ㄉ")
		p.preedit(literal, "我2 ")
		if len(p.habits(empty)) != 0 || !compareValue(p.habits(before), p.habits(after)) {
			t.Fatalf("保護狀態不應改變習慣，私人欄位 %v", private)
		}
		p.preedit(normal, "我ㄉ")
	}
}

func TestZhuyinHabitForgetAndAge(t *testing.T) {
	p := newLearningProbe(t)
	p.pick("ji32 ", 1)
	p.add("X\t我ㄉ\t1")
	blocked := p.mixed("ji32 ")
	p.pick("ji32 ", 1)
	still := p.mixed("ji32 ")
	list := p.add("forgotten\t\t")
	p.add("A\t我ㄉ\t")
	p.pick("ji32 ", 1)
	learned := p.mixed("ji32 ")
	p.add("X+\t我ㄉ\t0")
	removed := p.mixed("ji32 ")
	p.add("Z\t1\t")
	restored := p.mixed("ji32 ")
	p.run()
	p.preedit(blocked, "我2 ")
	p.preedit(still, "我2 ")
	p.want(list, "我ㄉ")
	p.preedit(learned, "我ㄉ")
	p.preedit(removed, "我2 ")
	p.preedit(restored, "我ㄉ")
	p = newLearningProbe(t)
	p.day(1000)
	p.pick("ji32 ", 1)
	var active []int
	for i := 1; i <= 8; i++ {
		p.day(1000 + 30*i)
		active = append(active, p.mixed("ji32 "))
		p.key("Enter")
	}
	p.day(1440)
	stale := p.mixed("ji32 ")
	stats := p.add("p\t\t0")
	after := p.add("w\t\t")
	p.run()
	for _, i := range active {
		p.preedit(i, "我ㄉ")
	}
	p.preedit(stale, "我2 ")
	if strings.Split(p.replies[stats], ",")[8] != "1" || len(p.habits(after)) != 0 {
		t.Fatal("未清理過期的我ㄉ")
	}
}

func TestZhuyinHabitLeavesOtherLiteralsAlone(t *testing.T) {
	p := newLearningProbe(t)
	keys := []string{"ji32026 ", "ji325 ", "ji32. ", "ji312 "}
	var before, after []int
	for _, k := range keys {
		before = append(before, p.mixed(k))
	}
	p.pick("ji32 ", 1)
	for _, k := range keys {
		after = append(after, p.mixed(k))
	}
	saved := p.add("w\t\t")
	p.run()
	for j, i := range before {
		p.preedit(after[j], p.displayed(i))
	}
	if len(p.habits(saved)) != 1 {
		t.Fatalf("應只有一筆習慣 %v", p.habits(saved))
	}
}

func TestZhuyinHabitPickOverChineseChar(t *testing.T) {
	for _, tc := range []struct{ keys, first, pick string }{{"ji3- ", "我兒", "我ㄦ"}, {"ji3t ", "我吃", "我ㄔ"}, {"ji3wu0 ", "我天", "我ㄊㄧㄢ"}} {
		p := newLearningProbe(t)
		first := p.mixed(tc.keys)
		picked := p.selectItem(1, 2)
		p.key("Enter")
		saved := p.add("w\t\t")
		again := p.mixed(tc.keys)
		p.run()
		p.preedit(first, tc.first)
		if p.displayed(picked) != tc.pick {
			t.Fatalf("選擇 %q，候選為 %q", tc.pick, p.replies[picked-1])
		}
		if tc.keys == "ji3wu0 " {
			if len(p.habits(saved)) != 0 {
				t.Fatal("整個音節的原樣注音不記")
			}
			p.preedit(again, tc.first)
		} else {
			p.preedit(again, tc.pick)
		}
	}
	p := newLearningProbe(t)
	p.mixed("ji3- ")
	p.selectItem(1, 2)
	p.key("Enter")
	other := p.mixed("u.3- ")
	learned := p.mixed("ji3- ")
	literal := p.selectItem(1, 1)
	p.key("Enter")
	again := p.mixed("ji3- ")
	p.run()
	p.preedit(other, "有兒")
	p.preedit(learned, "我ㄦ")
	p.preedit(literal, "我- ")
	p.preedit(again, "我兒")
}
