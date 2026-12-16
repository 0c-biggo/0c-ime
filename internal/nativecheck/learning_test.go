//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 讓 C 自行提交、管理學習及輸出完整存檔。詞條索引從同一份編譯結果取得。
// add 回傳步驟索引，run 一次送出整段測試。w 取得存檔、B 存檔再讀回、
// X 移除或停止學習、A 恢復學習，附加 + 會保留一份可由 Z 復原的紀錄。
type learningProbe struct {
	t                 *testing.T
	dir               string
	index             map[string]int
	commands, replies []string
}

func newLearningProbe(t *testing.T) *learningProbe {
	t.Helper()
	var entries []lexicon.Entry
	for _, x := range [][2]string{
		{"親子", "ㄑㄧㄣ ㄗˇ"}, {"丼", "ㄐㄧㄥˇ"}, {"井", "ㄐㄧㄥˇ"}, {"好", "ㄏㄠˇ"}, {"世界", "ㄕˋ ㄐㄧㄝˋ"},
		{"你", "ㄋㄧˇ"},
	} {
		entries = append(entries, lexicon.Entry{Surface: x[0], Reading: zhuyin.ParseReading(x[1]), PRW: 1})
	}
	habit, sys := sessiontest.ZhuyinHabit()
	habit.All(func(e lexicon.Entry) { entries = append(entries, e) })
	return learningPack(t, entries, sys)
}

// 多音詞須以「詞面\t讀音」指定詞條，單一讀音可只寫詞面。
func learningPack(t *testing.T, entries []lexicon.Entry, sys *lm.Mem) *learningProbe {
	t.Helper()
	dir, lex := engineTestPack(t, entries, sys)
	p := &learningProbe{t: t, dir: dir, index: make(map[string]int)}
	i := 0
	lex.All(func(e lexicon.Entry) {
		key := e.Surface + "\t" + zhuyin.Key(e.Reading)
		if _, exists := p.index[key]; exists {
			t.Fatalf("測試詞條重複 %q", key)
		}
		p.index[key] = i
		if _, exists := p.index[e.Surface]; exists {
			p.index[e.Surface] = -1
		} else {
			p.index[e.Surface] = i
		}
		i++
	})
	return p
}

func (p *learningProbe) entry(key string) int {
	p.t.Helper()
	i, ok := p.index[key]
	if !ok || i < 0 {
		p.t.Fatalf("測試詞條不存在或未指定讀音 %q", key)
	}
	return i
}

// 與 zc_source 的順序相同。
const (
	learnPassive = iota
	learnManual
	learnCompletion
	learnSkip
)

// 提交指定詞條。前詞一律被動，末詞的來源依 zc_source 指定。
func (p *learningProbe) submit(left, key string, source int) {
	p.t.Helper()
	path := fmt.Sprintf("%d:%d", source, p.entry(key))
	if left != "" {
		path = fmt.Sprintf("0:%d,%s", p.entry(left), path)
	}
	p.add("L\t" + path + "\t")
}

func (p *learningProbe) snapshot() int { return p.add("w\t\t") }

func (p *learningProbe) add(cmd string) int {
	p.commands = append(p.commands, cmd)
	return len(p.commands) - 1
}

func (p *learningProbe) run() {
	p.t.Helper()
	p.replies = decodeLines(p.t, []string{"--data", p.dir}, p.commands)[1:]
}

func (p *learningProbe) want(i int, expected string) {
	p.t.Helper()
	if got := p.replies[i]; got != expected {
		p.t.Fatalf("第 %d 步 %q 回覆 %q，預期 %q", i+1, p.commands[i], got, expected)
	}
}

func (p *learningProbe) numbers(i, count int) []float64 {
	p.t.Helper()
	fields := strings.Split(p.replies[i], "\t")
	if len(fields) != count {
		p.t.Fatalf("%q 回覆 %q，預期 %d 個值", p.commands[i], p.replies[i], count)
	}
	values := make([]float64, count)
	for j, f := range fields {
		n, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			p.t.Fatalf("%q 回覆無效數值 %q", p.commands[i], f)
		}
		values[j] = n
	}
	return values
}

func (p *learningProbe) store(i int) map[string]any {
	p.t.Helper()
	return fixedStore(p.t, p.replies[i])
}

func (p *learningProbe) learnOyakodon(n int) {
	for range n {
		p.submit("親子", "丼", learnManual)
	}
}

// 定時清理後把時鐘撥回期限內，排除下一次操作才移除複本的可能。
func TestVocabLearnedUndoExpiresWithoutAnotherOp(t *testing.T) {
	for _, elapsed := range []int{600, 601, 660, 661, 720, 721} {
		t.Run(fmt.Sprint(elapsed), func(t *testing.T) {
			p := newLearningProbe(t)
			p.add("engine\t0\t")
			var ids []int
			for i := range 3 {
				p.add(fmt.Sprintf("T\t%d\t", 1000000+i*60))
				p.submit("", "世界", learnManual)
				ids = append(ids, p.add("history\tunlearn\t世界"))
			}
			p.add(fmt.Sprintf("T\t%d\t", 1000000+elapsed))
			p.add("expire\t\t")
			p.add("T\t1000120\t")
			var restored []int
			for i := range ids {
				restored = append(restored, p.add(fmt.Sprintf("restore\t%d\t", i+1)))
			}
			p.run()
			for i, id := range ids {
				p.want(id, fmt.Sprint(i+1))
				p.want(restored[i], fmt.Sprint(btoi(elapsed-i*60 <= 600)))
			}
		})
	}
	// 沒提供時鐘時保留最近二十批，之後補上時鐘也不能把時間 0 當成 Unix 紀元。
	p := newLearningProbe(t)
	p.add("engine\t0\t")
	for i := range 21 {
		p.add(fmt.Sprintf("history\tforget\t詞%d", i))
	}
	p.add("T\t1000000\t")
	p.add("expire\t\t")
	dropped := p.add("restore\t1\t")
	kept := p.add("restore\t2\t")
	last := p.add("restore\t21\t")
	p.run()
	p.want(dropped, "0")
	p.want(kept, "1")
	p.want(last, "1")
}

func tableOf(m map[string]any, name string) map[string]any {
	v, _ := m[name].(map[string]any)
	return v
}

func TestUnlearnLetsWordComeBack(t *testing.T) {
	p := newLearningProbe(t)
	p.learnOyakodon(2)
	before := p.add("w\t\t")
	p.add("X\t親子丼\t0")
	gone := p.add("w\t\t")
	p.learnOyakodon(2)
	back := p.add("w\t\t")
	p.add("X\t親子丼\t1")
	p.learnOyakodon(3)
	blocked := p.add("w\t\t")
	p.run()
	for _, i := range []int{before, back} {
		if tableOf(p.store(i), "Phrases")["親子丼"] != "ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ" {
			t.Fatalf("兩次提交後沒有晉升片語 %s", p.replies[i])
		}
	}
	s := p.store(gone)
	for _, name := range []string{"Phrases", "Tombstones", "PhraseSeen", "Uni"} {
		if _, ok := tableOf(s, name)["親子丼"]; ok {
			t.Errorf("移除後 %s 仍有親子丼", name)
		}
	}
	s = p.store(blocked)
	if tableOf(s, "Phrases")["親子丼"] != nil || tableOf(s, "Tombstones")["親子丼"] != true {
		t.Fatal("不再學後仍學回片語")
	}
}

func TestUnlearnEnglish(t *testing.T) {
	p := newLearningProbe(t)
	p.add("T\t8640000\t")
	p.add("e\t0Kubectl\tkubectl")
	p.add("e\t0Kubectl\tkubectl")
	p.add("T\t8726400\t")
	ok := p.add("e\t0Kubectl\tkubectl")
	p.add("X\tKubectl\t0")
	gone := p.add("w\t\t")
	p.add("X\tKubectl\t1")
	blocked := p.add("w\t\t")
	list := p.add("forgotten\t\t")
	p.add("A\tKubectl\t")
	back := p.add("w\t\t")
	p.run()
	p.want(ok, "1,1,Kubectl")
	s := p.store(gone)
	if len(tableOf(s, "English")) != 0 || len(tableOf(s, "Tombstones")) != 0 {
		t.Fatalf("移除英文詞後仍有紀錄 %v", s)
	}
	m := tableOf(p.store(blocked), "Tombstones")
	if m["kubectl"] != true || m["Kubectl"] != true {
		t.Fatalf("缺少原拼法或小寫鍵 %v", m)
	}
	p.want(list, "Kubectl")
	if len(tableOf(p.store(back), "Tombstones")) != 0 {
		t.Fatal("恢復學習後仍有封鎖紀錄")
	}
}

func TestRelearnAndForgotten(t *testing.T) {
	p := newLearningProbe(t)
	p.learnOyakodon(2)
	p.add("X\t親子丼\t1")
	p.add("X\t井\t1")
	list := p.add("forgotten\t\t")
	missed := p.add("edit+\trelearn\t沒有忘記")
	before := p.add("revision\t\t")
	changed := p.add("edit+\trelearn\t親子丼")
	after := p.add("revision\t\t")
	remaining := p.add("forgotten\t\t")
	p.learnOyakodon(2)
	back := p.add("w\t\t")
	p.run()
	p.want(list, "井\t親子丼")
	p.want(missed, "0")
	p.want(changed, "1")
	p.want(remaining, "井")
	if p.replies[before] == p.replies[after] || tableOf(p.store(back), "Phrases")["親子丼"] == nil {
		t.Fatal("恢復學習應讓解碼快取過期並能學回片語")
	}
}

// 沿用 Go journalStore 五組合成詞單。先批次恢復，再復原、逐筆恢復，
// 逐次核對整份存檔。英文重複、大小寫不同和不在清單的詞不應影響其他紀錄。
func TestRelearnAllMatchesOneByOne(t *testing.T) {
	for seed, extra := range []string{
		"觀她 親 很們 的界子 不 我 觀氣 丼她 他 他好 天 她井他 子 井 了 井我好 子天 好界 丼氣很 天了 氣 好 我天不 的 氣們子 的很我 是世 天我天 氣不 她井的 他很她 很世 們天 了不他 界親",
		"的天界 們 氣親氣 界丼觀 的 了世親 子氣 他天他 她我子 界 井的 不 親 是們 井觀好 井 井親 我 他氣 天子我 觀不 是 親天他 很她她 觀 很氣他 子 天的 親界 好 天他不 我觀子 的好界 他 天界",
		"丼是丼 不界 觀井 我們 天 好 界他她 了界 的 們親 他觀觀 的了 觀的子 的氣 我 很 不她是 丼我我 丼好丼 不們天 不 井她 很是 她丼 親觀世 不丼 丼井 觀她 丼觀 子 不井不 我觀 是不 觀 井親",
		"很世的 他觀 天 他了 觀 丼們觀 我我 是天我 了 好是 界我 親了氣 我 他他好 他我 觀他 們他的 觀井 我們 不氣了 們她 子了不 觀好 井子 子 天的 好 她丼親 天很親 們子我 界界 很 是親 很世是 子很",
		"很觀親 界我 很的 觀觀 氣 了親 世 不氣他 親 好 井 他 子 我井 界天 界井 氣好 氣她世 不好 天觀好 們 他親 不的 了天丼 她不他 們好 世氣 界親 是界的 界 不井 很 她了氣 井們 的天",
	} {
		words := strings.Fields("世界 她 Hello 丼 Git " + extra)
		batch := append(slices.Clone(words), "Git", "GIT", "不在")
		for _, n := range []int{1, 2, len(batch)} {
			t.Run(fmt.Sprintf("%d/%d", seed, n), func(t *testing.T) {
				p := newLearningProbe(t)
				p.submit("", "你", learnManual)
				p.add("edit+\tforget\t很好," + strings.Join(words, ","))
				before := p.snapshot()
				changed := p.add("edit+\trelearn\t" + strings.Join(batch[:n], ","))
				after := p.snapshot()
				list := p.add("forgotten\t\t")
				p.add("Z\t1\t")
				restored := p.snapshot()
				for _, w := range batch[:n] {
					p.add("edit+\trelearn\t" + w)
				}
				individual := p.snapshot()
				p.run()
				p.want(changed, "1")
				remaining := append([]string{"很好"}, words[min(n, len(words)):]...)
				slices.Sort(remaining)
				p.want(list, strings.Join(remaining, "\t"))
				if !compareValue(p.store(before), p.store(restored)) {
					t.Fatal("復原沒有還原整份個人資料")
				}
				if !compareValue(p.store(after), p.store(individual)) {
					t.Fatal("批次與逐筆恢復結果不同")
				}
			})
		}
	}
}

func TestUndoRestoresForgetAndUnlearn(t *testing.T) {
	for _, op := range []string{"forget\t親子丼,丼", "unlearn\t親子丼,丼", "relearn\t好"} {
		t.Run(strings.Split(op, "\t")[0], func(t *testing.T) {
			p := newLearningProbe(t)
			p.learnOyakodon(3)
			p.submit("", "井", learnManual)
			p.add("X\t好\t1")
			before := p.add("w\t\t")
			prob := p.add("prob\t親子\t丼")
			changed := p.add("edit+\t" + op)
			middle := p.add("w\t\t")
			rev := p.add("revision\t\t")
			p.add("Z\t1\t") // 驅動程式也會確認同一份複本不能用兩次
			restored := p.add("revision\t\t")
			after := p.add("w\t\t")
			again := p.add("prob\t親子\t丼")
			p.run()
			p.want(changed, "1")
			if compareValue(p.store(before), p.store(middle)) || p.replies[rev] == p.replies[restored] {
				t.Fatal("操作沒有改動資料或復原沒有使快取過期")
			}
			if !compareValue(p.store(before), p.store(after)) {
				t.Fatalf("復原前後不一致\n%s\n%s", p.replies[before], p.replies[after])
			}
			p.want(again, p.replies[prob])
		})
	}
}

func TestUndoKeepsLaterLearning(t *testing.T) {
	p := newLearningProbe(t)
	p.learnOyakodon(3)
	before := p.add("w\t\t")
	p.add("X+\t丼\t1")
	p.submit("", "好", learnManual)
	p.add("Z\t1\t")
	after := p.add("w\t\t")
	p.run()
	a, b := p.store(before), p.store(after)
	bi := tableOf(b, "Bi")
	order, _ := b["PhraseOrder"].([]any)
	learned, _ := tableOf(b, "Uni")["好"].(float64)
	if tableOf(b, "Phrases")["親子丼"] == nil || tableOf(b, "Tombstones")["丼"] != nil ||
		bi["親子\t丼"] == nil || bi["親子\t丼"] != tableOf(a, "Bi")["親子\t丼"] || !slices.Contains(order, any("親子丼")) {
		t.Fatalf("片語、順序或詞對未還原 %v", b)
	}
	if learned <= 0 || tableOf(b, "Readings")["好\tㄏㄠˇ"] != true || math.Abs(b["Total"].(float64)-a["Total"].(float64)-0.25) > 1e-9 {
		t.Fatalf("復原蓋掉後來的學習 %v", b)
	}
	for left, v := range tableOf(b, "Ctx") {
		var sum float64
		for key, n := range bi {
			if strings.HasPrefix(key, left+"\t") {
				sum += n.(float64)
			}
		}
		if math.Abs(sum-v.(float64)) > 1e-9 {
			t.Errorf("%s 上下文 %v 與詞對合計 %g 不符", left, v, sum)
		}
	}
}

func TestUndoRefusesOtherStore(t *testing.T) {
	p := newLearningProbe(t)
	p.add("Z\t0\t")
	p.learnOyakodon(2)
	p.add("X+\t丼\t1")
	p.add("B\t\t")
	p.add("Z\t0\t")
	p.add("X+\t好\t1")
	p.add("R\t\t")
	p.add("Z\t0\t")
	empty := p.add("w\t\t")
	p.run()
	if len(tableOf(p.store(empty), "Phrases")) != 0 {
		t.Fatal("舊的復原紀錄寫入新詞庫")
	}
}

func TestUndoableNoChange(t *testing.T) {
	p := newLearningProbe(t)
	noop := p.add("edit+\tunlearn\t沒學過")
	p.add("Z\t0\t")
	p.run()
	p.want(noop, "0")
}

// J 讀取實際的 user.json。0 為成功，2 為較新格式，驅動程式也會確認無法寫回。
func (p *learningProbe) load(raw string, status int) {
	dir := p.t.TempDir()
	dataWrite(p.t, dir, "user.json", []byte(raw))
	p.add(fmt.Sprintf("J\t%s\t%d", filepath.Join(dir, "user.json"), status))
}

func (p *learningProbe) roundtrip() int {
	p.add("w\t\t")
	p.add("B\t\t")
	return p.add("w\t\t")
}

func (p *learningProbe) checkedStore(i int) map[string]any {
	p.t.Helper()
	a, b := p.store(i-2), p.store(i)
	if b["Format"] != 8.0 || !compareValue(a, b) {
		p.t.Fatalf("存檔重讀不符\n%s\n%s", p.replies[i-2], p.replies[i])
	}
	return b
}
