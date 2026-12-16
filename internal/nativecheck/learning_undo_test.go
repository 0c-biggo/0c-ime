//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

var undoWords = []string{"他", "她", "老師", "世界", "親子", "丼", "很好", "是", "事", "我們"}

func newUndoProbe(t *testing.T, n int, seed uint64) *learningProbe {
	t.Helper()
	// 刻意使用同音詞，讓同一個更正鍵在多輪提交之間被不同選擇覆蓋。
	var entries []lexicon.Entry
	for _, w := range undoWords {
		r := strings.TrimSpace(strings.Repeat("ㄕˋ ", utf8.RuneCountInString(w)))
		entries = append(entries, lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: 1})
	}
	entries = append(entries, lexicon.Entry{Surface: "試", Reading: zhuyin.ParseReading("ㄕˋ"), PRW: 1, Correction: true})
	p := learningPack(t, entries, lm.NewMem())
	p.load(`{"Format":8,"Tombstones":{"很好":true,"Git":true,"git":true},
 "Pronouns":{"他":{"All":{},"Cues":{"老師":{}},"Serial":3}},
 "English":{"hello":{"Text":"Hello","Confirmed":2,"Days":1,"Usage":2},"kubectl":{"Text":"kubectl","Confirmed":1,"Days":1,"Usage":1}},
 "ZhuyinKeys":{"世界\tㄉ":{"Short":0.5,"Long":0.75},"丼\tㄅ":{"Short":0.5,"Long":0.75},"\tㄉ":{"Short":0.5,"Long":0.75}}}`, 0)
	r := rand.New(rand.NewPCG(seed, 1))
	alphabet := []rune("世界觀親子丼井好她們他天氣很是的不了我")
	word := func() string {
		var s strings.Builder
		for range 1 + r.IntN(3) {
			s.WriteRune(alphabet[r.IntN(len(alphabet))])
		}
		return s.String()
	}
	for range n {
		p.add("F\t" + word() + "\t" + word())
	}
	return p
}

// 觸控鍵盤送出後立刻退格。大多數提交保留學習，讓片語晉升、
// 更正和代名詞習慣在已有資料上變動。其餘立即復原，逐欄比對整份存檔。
func TestUndoableLearnRestoresEverything(t *testing.T) {
	p := newUndoProbe(t, 400, 7)
	r := rand.New(rand.NewPCG(9, 1))
	var pairs [][2]int
	for range 300 {
		var path []string
		for range 1 + r.IntN(4) {
			word := undoWords[r.IntN(len(undoWords))]
			manual, completion := r.IntN(2) == 0, r.IntN(5) == 0
			source := learnPassive
			if manual {
				source = learnManual
				if completion {
					source = learnCompletion
				}
			}
			path = append(path, fmt.Sprintf("%d:%d", source, p.entry(word)))
		}
		rejected := ""
		if r.IntN(6) == 0 {
			rejected = fmt.Sprintf("R0:%d", p.entry("試"))
		}
		cmd := "\t" + strings.Join(path, ",") + "\t" + rejected
		if r.IntN(3) != 0 {
			p.add("L" + cmd)
			continue
		}
		before := p.snapshot()
		p.add("L+" + cmd)
		p.add("Z\t1\t")
		pairs = append(pairs, [2]int{before, p.snapshot()})
	}
	end := p.snapshot()
	p.run()
	for _, pair := range pairs {
		a, b := p.store(pair[0]), p.store(pair[1])
		// 流水號只用來排序，撤銷後可以繼續遞增。
		delete(a, "CorrectionSerial")
		delete(b, "CorrectionSerial")
		if !compareValue(a, b) {
			for k, v := range a {
				if !compareValue(v, b[k]) {
					t.Fatalf("第 %d 步復原後 %s 不符", pair[1]+1, k)
				}
			}
			t.Fatalf("第 %d 步復原後多出欄位", pair[1]+1)
		}
	}
	s := p.store(end)
	for _, field := range []string{"Readings", "Corrections", "Rejects", "Pronouns", "Phrases"} {
		if len(tableOf(s, field)) == 0 {
			t.Fatalf("隨機提交未涵蓋 %s", field)
		}
	}
}

func TestUndoableLearnFollowRestores(t *testing.T) {
	p := newUndoProbe(t, 200, 3)
	before := p.snapshot()
	p.add("F+\t你好\t朋友")
	learned := p.snapshot()
	p.add("Z\t1\t")
	restored := p.snapshot()
	p.run()
	if tableOf(p.store(learned), "Bi")["你好\t朋友"] != 0.25 || !compareValue(p.store(before), p.store(restored)) {
		t.Fatal("聯想詞學習或復原後的存檔不符")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	p := newLearningProbe(t)
	p.learnOyakodon(2)
	end := p.roundtrip()
	p.run()
	if tableOf(p.checkedStore(end), "Phrases")["親子丼"] != "ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ" {
		t.Fatal("晉升後的片語存檔讀回不符")
	}
	p.want(end, p.replies[end-2])
}

// 同一個模型中的其他輸入框可在復原之前移除詞頻。清理也會造成相同情形。
// 「海」和「在」共享句首，撤銷「在」不該再扣「海」的分母。
func TestUndoAfterRemovedCountsPreservesOtherWords(t *testing.T) {
	p := newCorrectionProbe(t)
	p.submit("", "海", learnPassive)
	p.add(fmt.Sprintf("L+\t0:%d\t", p.entry("在")))
	p.add("X\t在\t0")
	before := p.snapshot()
	p.add("Z\t1\t")
	after := p.snapshot()
	p.run()
	for _, i := range []int{before, after} {
		s := p.store(i)
		checkPrunedCounts(t, s)
		if tableOf(s, "Uni")["海"] != 0.25 || tableOf(s, "Bi")["<s>\t海"] != 0.25 || s["Total"] != 0.25 {
			t.Fatalf("應保留「海」的計數 %s", p.replies[i])
		}
	}
}
