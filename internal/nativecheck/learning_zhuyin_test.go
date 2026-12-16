//go:build nativecheck || nativegolden

package nativecheck

import (
	"strconv"
	"strings"
	"testing"
)

// 使用實際混打按鍵，從提交結果追蹤「前一字＋按鍵＋空白」的習慣。
func (p *learningProbe) mixed(keys string) int {
	i := p.add("s\t0\t2")
	for _, k := range keys {
		i = p.key(string(k))
	}
	return i
}

func (p *learningProbe) key(key string) int { return p.add("k\t0,0,0,0\t" + key) }

// 數字鍵 2 選第二項，與直接傳送候選索引分開驗證。
func (p *learningProbe) choose(at int) int {
	p.add("k\t10,0,0," + strconv.Itoa(at) + "\t")
	p.key("Down")
	return p.key("2")
}

func (p *learningProbe) pick(keys string, at int) {
	p.mixed(keys)
	p.choose(at)
	p.key("Enter")
}

func (p *learningProbe) displayed(i int) string {
	p.t.Helper()
	fields := strings.Split(p.replies[i], "\t")
	if len(fields) < 3 {
		p.t.Fatalf("第 %d 步缺少組字結果 %q", i+1, p.replies[i])
	}
	return fields[1]
}

func (p *learningProbe) preedit(i int, want string) {
	p.t.Helper()
	if got := p.displayed(i); got != want {
		p.t.Fatalf("第 %d 步 %q，應為 %q", i+1, got, want)
	}
}

func (p *learningProbe) habits(i int) map[string]any {
	return tableOf(p.store(i), "ZhuyinKeys")
}

func TestZhuyinKeysPickKeepDrop(t *testing.T) {
	p := newLearningProbe(t)
	p.day(1000)
	empty := p.mixed("ji32 ")
	unused := p.add("w\t\t")
	rev := p.add("revision\t\t")
	p.pick("ji32 ", 1)
	changed := p.add("revision\t\t")
	p.pick("1 ", 0)
	wo := p.mixed("ji32 ")
	head := p.mixed("1 ")
	other := p.mixed("ji31 ")
	two := p.mixed("2 ")
	ni := p.mixed("su32 ")
	for range 10 {
		p.mixed("su32")
		p.key("Down")
		p.key("2")
		p.key(" ")
		p.key("Enter")
	}
	repeated := p.add("w\t\t")
	p.day(1130)
	stale := p.mixed("ji32 ")
	p.run()
	p.preedit(empty, "我2 ")
	if len(p.habits(unused)) != 0 || p.replies[rev] == p.replies[changed] {
		t.Fatal("尚未選擇就有紀錄或選擇後沒有更新版本")
	}
	p.preedit(wo, "我ㄉ")
	p.preedit(head, "ㄅ")
	p.preedit(other, "我1 ")
	p.preedit(two, "2 ")
	p.preedit(ni, "你2 ")
	e, ok := p.habits(repeated)["你\tㄉ"].(map[string]any)
	if !ok || e["Long"].(float64) > 1 {
		t.Fatalf("每日上限 %v", p.habits(repeated))
	}
	p.preedit(stale, "我2 ")

	p = newLearningProbe(t)
	p.day(1000)
	p.pick("ji32 ", 1)
	before := p.add("w\t\t")
	var kept []int
	for i := 1; i <= 10; i++ {
		p.day(1000 + 60*i)
		kept = append(kept, p.mixed("ji32 "))
		p.key("Enter")
	}
	after := p.add("w\t\t")
	p.pick("ji32 ", 1)
	dropped := p.add("w\t\t")
	p.run()
	for _, i := range kept {
		p.preedit(i, "我ㄉ")
	}
	strength := func(i int) any { return p.habits(i)["我\tㄉ"].(map[string]any)["Long"] }
	if strength(before) != strength(after) || len(p.habits(dropped)) != 0 {
		t.Fatal("照常使用只延長有效期，選回數字應清除紀錄")
	}

	// 一次提交包含兩個相同前字和按鍵，選回數字與選注音以最後的位置為準。
	for _, lastPick := range []bool{true, false} {
		p := newLearningProbe(t)
		p.mixed("ji32 ji32 ")
		p.choose(4)
		p.choose(1)
		if lastPick {
			p.choose(1)
		} else {
			p.choose(3)
		}
		final := p.key("Enter")
		again := p.mixed("ji32 ")
		p.run()
		want, commit := "我2 ", "我ㄉ我2 "
		if lastPick {
			want, commit = "我ㄉ", "我2 我ㄉ"
		}
		if strings.Split(p.replies[final], "\t")[2] != commit {
			t.Fatalf("同次提交沒有選到兩組 %q", p.replies[final])
		}
		p.preedit(again, want)
	}
}

func TestZhuyinKeysUnlearnForgetUndo(t *testing.T) {
	seed := func() *learningProbe {
		p := newLearningProbe(t)
		p.day(1000)
		p.pick("ji32 ", 1)
		p.pick("su32 ", 1)
		p.pick("2 ", 0)
		return p
	}
	for w, n := range map[string]int{"我ㄉ": 2, "我": 2, "ㄉ": 0, "天": 3} {
		p := seed()
		before := p.add("w\t\t")
		change := p.add("edit+\tunlearn\t" + w)
		middle := p.add("w\t\t")
		p.add("Z\t" + strconv.Itoa(btoi(n != 3)) + "\t")
		after := p.add("w\t\t")
		p.run()
		p.want(change, strconv.Itoa(btoi(n != 3)))
		if len(p.habits(before)) != 3 || len(p.habits(middle)) != n || !compareValue(p.store(before), p.store(after)) {
			t.Fatalf("移除 %q 或復原後的紀錄不符 %v", w, p.habits(middle))
		}
	}
	p := seed()
	before := p.add("w\t\t")
	p.add("X+\t我ㄉ\t1")
	blocked := p.mixed("ji32 ")
	other := p.mixed("su32 ")
	p.pick("ji32 ", 1)
	stillBlocked := p.mixed("ji32 ")
	p.add("Z\t1\t")
	restored := p.add("w\t\t")
	p.add("X\t我ㄉ\t1")
	p.add("A\t我ㄉ\t")
	p.pick("ji32 ", 1)
	relearned := p.mixed("ji32 ")
	p.run()
	p.preedit(blocked, "我2 ")
	p.preedit(other, "你ㄉ")
	p.preedit(stillBlocked, "我2 ")
	a, b := p.store(before), p.store(restored)
	// 測試經過整次提交，其他漢字的正常學習會增加。
	for _, k := range []string{"ZhuyinKeys", "Tombstones"} {
		if !compareValue(a[k], b[k]) {
			t.Fatalf("復原後 %s 不符 %v %v", k, a[k], b[k])
		}
	}
	p.preedit(relearned, "我ㄉ")
}

func TestZhuyinKeysPrune(t *testing.T) {
	for _, days := range []int{0, 100, 110, 116, 118, 125} {
		p := newLearningProbe(t)
		p.day(1000)
		p.pick("ji32 ", 1)
		p.day(1000 + days)
		visible := p.mixed("ji32 ")
		pruned := p.add("p\t\t0")
		retained := p.add("w\t\t")
		p.run()
		live := p.displayed(visible) == "我ㄉ"
		removed := strings.Split(p.replies[pruned], ",")[8]
		if days == 0 && !live || (len(p.habits(retained)) == 1) != live || removed != strconv.Itoa(btoi(!live)) {
			t.Fatalf("%d 天，顯示 %q、清理 %s、留下 %v", days, p.displayed(visible), removed, p.habits(retained))
		}
	}
	p := newLearningProbe(t)
	p.day(1000)
	p.pick("ji32 ", 1)
	p.day(1030)
	p.pick("su32 ", 1)
	pruned := p.add("p\t1\t0")
	after := p.add("w\t\t")
	p.run()
	if strings.Split(p.replies[pruned], ",")[8] != "1" || len(p.habits(after)) != 1 || p.habits(after)["你\tㄉ"] == nil {
		t.Fatalf("應先清理較舊紀錄 %v", p.habits(after))
	}
}

func TestZhuyinKeysStoreFormat(t *testing.T) {
	p := newLearningProbe(t)
	var olds []int
	for _, raw := range []string{`{"Format":5}`, `{"Format":6}`, `{"Format":6,"ZhuyinKeys":null}`, `{}`} {
		p.load(raw, 0)
		olds = append(olds, p.add("w\t\t"))
	}
	p.day(1000)
	p.pick("ji32 ", 1)
	p.pick("1 ", 0)
	before := p.add("w\t\t")
	p.add("B\t\t")
	after := p.add("w\t\t")
	used := p.mixed("ji32 ")
	p.run()
	for _, i := range olds {
		if len(p.habits(i)) != 0 || p.store(i)["Format"].(float64) < 6 {
			t.Fatal("舊檔未正確初始化")
		}
	}
	if len(p.habits(before)) != 2 || !compareValue(p.habits(before), p.habits(after)) {
		t.Fatal("注音文習慣存檔前後不符")
	}
	p.preedit(used, "我ㄉ")
}
