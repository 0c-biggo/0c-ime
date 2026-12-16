//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 讓兩邊從空白個人資料開始，交錯提交、查詢、跨日衰減與重設。
// 詞條位置只在同一份 Compact 有效，不是存檔格式。
func exerciseLearning(t *testing.T, lex *lexicon.Compact, m *personal.Model,
	sentence func([]zhuyin.Syllable, string, int), emit func(string, ...float64)) {
	type item struct {
		lexicon.Entry
		index int
	}
	rng := rand.New(rand.NewSource(416))
	var sample []item
	named := map[string]item{}
	index := 0
	lex.All(func(e lexicon.Entry) {
		x := item{e, index}
		index++
		if len(sample) < 512 {
			sample = append(sample, x)
		} else if j := rng.Intn(index); j < len(sample) {
			sample[j] = x
		}
		switch e.Surface {
		case "台北行", "景", "警", "風", "因", "該", "應該", "桐", "恩", "都是", "再", "空", "都市", "喔", "星空下", "麻婆豆腐":
			named[e.Surface+" "+zhuyin.Key(e.Reading)] = x
		}
	})
	const (
		passive = iota
		manual
		completion
		skip
	)
	usage := func(left, w string) {
		s := m.Store
		emit("U\t"+left+"\t"+w, s.Uni[w], s.Bi[left+"\t"+w], s.Ctx[left], s.Total, m.Evidence(left, w), m.WordEvidence(w))
	}
	commits := 0
	learn := func(sources []int, xs ...item) {
		var c personal.Commit
		var parts []string
		for i, x := range xs {
			action := sources[i]
			start := len(c.Syls)
			c.Syls = append(c.Syls, x.Reading...)
			c.Path = append(c.Path, personal.Seg{Word: x.Surface, Start: start, End: len(c.Syls),
				Manual: action == manual || action == completion, Completion: action == completion,
				Fuzzy: action == skip && commits%2 == 0, Partial: action == skip && commits%2 != 0})
			parts = append(parts, fmt.Sprintf("%d:%d", action, x.index))
		}
		m.Learn(c)
		emit("L\t" + strings.Join(parts, ",") + "\t")
		commits++
		usage(lm.BOS, xs[0].Surface)
		for i := 1; i < len(xs); i++ {
			usage(xs[i-1].Surface, xs[i].Surface)
		}
	}
	advance := func(now int64) {
		m.AdvanceTime(now)
		emit(fmt.Sprintf("T\t%d\t", now))
	}
	follow := func(left, w string) {
		m.LearnFollow(left, w)
		emit("F\t" + left + "\t" + w)
		usage(left, w)
	}
	query := func(r string) { sentence(zhuyin.ParseReading(r), "", 8) }
	advance(123)
	for _, name := range []string{"都市 ㄉㄨ ㄕˋ", "喔 ㄛ", "桐 ㄊㄨㄥˊ", "再 ㄗㄞˋ", "空 ㄎㄨㄥ", "星空下 ㄒㄧㄥ ㄎㄨㄥ ㄒㄧㄚˋ", "麻婆豆腐 ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ"} {
		x, ok := named[name]
		if !ok {
			continue
		}
		for i := range 40 {
			source := passive
			if i == 0 {
				source = manual
			}
			if len(x.Reading) > 2 {
				source = completion
			}
			learn([]int{source}, x)
		}
		sentence(x.Reading, "", 8)
		if len(x.Reading) > 2 {
			sentence(x.Reading[:2], "", 8)
		}
	}
	for _, r := range []string{"ㄉㄡ ㄕˋ", "ㄨㄛˋ", "ㄎㄨㄥ ㄑㄧˋ", "ㄣ ㄣ"} {
		query(r)
	}
	for _, key := range []string{"都市 ㄉㄡ ㄕˋ", "喔 ㄨㄛˋ", "恩 ㄣ"} {
		if x, ok := named[key]; ok {
			learn([]int{passive, passive}, x, x)
			sentence(x.Reading, "", 8)
			learn([]int{manual}, x)
			sentence(x.Reading, "", 8)
		}
	}
	query("ㄣ ㄣ")
	for _, left := range []string{"看", "沒有收錄的前詞甲", "沒有收錄的前詞乙"} {
		follow(left, "桐")
		sentence(zhuyin.ParseReading("ㄊㄨㄥˊ"), left, 8)
	}
	// 同一前詞的後接詞種類超過四種，觸發多樣性先驗。跳過的區段切斷前詞。
	for i, x := range sample {
		y := sample[(i+1)%len(sample)]
		z := sample[(i+2)%len(sample)]
		mode := passive
		if i%5 == 0 {
			mode = skip
		}
		learn([]int{i % 3, mode, passive}, x, y, z)
		if mode == skip {
			usage(lm.BOS, z.Surface)
			usage(x.Surface, z.Surface)
		}
		if i%7 == 0 {
			follow("看", y.Surface)
		}
		if i%3 == 0 {
			seq := append(append([]zhuyin.Syllable{}, x.Reading...), y.Reading...)
			sentence(seq, "", 8)
			sentence(y.Reading, x.Surface, 1)
		}
	}
	for _, now := range []int64{3599, 3600, 1, 86400, 86400 * 3, 86400 * 30, 86400 * 90} {
		advance(now)
		follow("看", "桐")
		usage(lm.BOS, "桐")
		usage("沒見過", "桐")
		for _, r := range []string{"ㄊㄨㄥˊ", "ㄎㄨㄥ ㄑㄧˋ", "ㄉㄡ ㄕˋ", "ㄨㄛˋ", "ㄒㄧㄥ ㄎㄨㄥ", "ㄇㄚˊ ㄆㄛˊ"} {
			query(r)
		}
	}
	m.ResetStore()
	emit("R\t\t")
	usage(lm.BOS, "桐")
	query("ㄊㄨㄥˊ")
	query("ㄉㄡ ㄕˋ")
	// 同一讀音有兩個強度相近的詞，使用者連續三天親手選較低階的讀音。
	// 比較全新的前詞，以隔離原本已學過的句首詞對。
	x, ok := named["都市 ㄉㄡ ㄕˋ"]
	y, other := named["都是 ㄉㄡ ㄕˋ"]
	if ok && other {
		for day := range 3 {
			advance(int64(day) * 86400)
			for range 8 {
				learn([]int{manual}, x)
			}
			sentence(x.Reading, "新前文", 8)
			sentence(x.Reading, "", 8)
			if day == 0 && m.ReadingLift(x.Surface, x.Reading) != 0 {
				t.Fatal("單日重複不應建立跨日偏好")
			}
		}
		if m.ReadingLift(x.Surface, x.Reading) <= 0 {
			t.Fatal("沒有測到跨日偏好")
		}
		advance(5 * 86400)
		learn([]int{passive}, x)
		sentence(x.Reading, "新前文", 8)
		learn([]int{manual}, y)
		sentence(y.Reading, "新前文", 8)
		advance(120 * 86400)
		sentence(x.Reading, "新前文", 8)
	}
	// 先手選「警」，下次「風警」被動提交即晉升；重載後要能切成一詞，也能補全。
	m.ResetStore()
	emit("R\t\t")
	if a, b := named["風 ㄈㄥ"], named["警 ㄐㄧㄥˇ"]; a.Surface != "" && b.Surface != "" && !lex.Has("風警") {
		learn([]int{passive, manual}, a, b)
		query("ㄈㄥ ㄐㄧㄥˇ")
		learn([]int{passive, passive}, a, b)
		if m.Store.Phrases["風警"] == "" {
			t.Fatal("片語未晉升")
		}
		emit("B\t\t")
		query("ㄈㄥ")
		query("ㄈㄥ ㄐㄧㄥˇ")
		learn([]int{passive, manual}, a, b)
		query("ㄎㄢˋ ㄈㄥ ㄐㄧㄥˇ")
	}
	if x, ok := named["應該 ㄧㄣ ㄍㄞ"]; ok && x.Correction {
		a, b := named["因 ㄧㄣ"], named["該 ㄍㄞ"]
		if a.Surface != "" && b.Surface != "" {
			for range 2 {
				m.Learn(personal.Commit{Syls: x.Reading, Path: []personal.Seg{{Word: a.Surface, Start: 0, End: 1, Manual: true}, {Word: b.Surface, Start: 1, End: 2}}, Rejected: []personal.RejectedSeg{{Word: x.Surface, Start: 0, End: 2, Correction: true}}})
				emit(fmt.Sprintf("L\t1:%d,0:%d\tR0:%d", a.index, b.index, x.index))
				commits++
				usage(lm.BOS, a.Surface)
				emit("B\t\t")
				query("ㄧㄣ ㄍㄞ")
				query("ㄧㄣ")
				query("ㄧㄥ ㄍㄞ")
			}
		}
	}
	// 兩種讀音共用前兩個音節。查延伸詞時按詞面取最強的更正證據，
	// 不能只看排序第一筆的讀音，也不能把兩筆加起來。
	a, b := named["台北行 ㄊㄞˊ ㄅㄟˇ ㄒㄧㄥˊ"], named["台北行 ㄊㄞˊ ㄅㄟˇ ㄏㄤˊ"]
	if a.Surface != "" && b.Surface != "" {
		m.ResetStore()
		emit("R\t\t")
		for _, picked := range []item{a, b, b} {
			learn([]int{manual}, picked)
			query("ㄊㄞˊ ㄅㄟˇ")
			query("ㄎㄢˋ ㄊㄞˊ ㄅㄟˇ")
		}
	}
	t.Logf("重播 %d 次提交", commits)
}
