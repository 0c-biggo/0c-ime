//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func personalFixture(t *testing.T, fields map[string]any) string {
	t.Helper()
	fields["Format"] = 8
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// #182：詞與詞之間大量互相包含，移除會連帶影響詞對、片語、左右鄰詞的更正和證據。
func batchLearningStore(t *testing.T, seed uint64) (string, []string) {
	r := rand.New(rand.NewPCG(seed, 1))
	chars := []rune("世界觀親子丼井好她們他天氣很是的不了我")
	word := func() string {
		var b strings.Builder
		for range 1 + r.IntN(3) {
			b.WriteRune(chars[r.IntN(len(chars))])
		}
		return b.String()
	}
	bi, ctx, uni := map[string]float64{}, map[string]float64{}, map[string]float64{}
	var total float64
	for i := range 3000 {
		l, x := word(), word()
		if i == 0 {
			l, x = "世界觀", "她"
		}
		c := float64(1+r.IntN(12)) / 4
		bi[l+"\t"+x] += c
		ctx[l] += c
		uni[x] += c
		total += c
	}
	pairs, words := map[string]any{}, map[string]any{}
	ev := map[string]any{"Short": 0.5, "Long": 0.75, "Updated": 100, "Day": 1, "DayWeight": 0.5}
	for range 1000 {
		l, x := word(), word()
		pairs[l+"\t"+x] = ev
		words[x], words[word()] = ev, ev
	}
	corrections, readings, confirmed := map[string]any{}, map[string]bool{}, map[string]any{}
	phrases, seen, picked := map[string]string{}, map[string]int{}, map[string][]string{}
	var order []string
	syl := strings.Fields("ㄅㄚ ㄆㄚ ㄇㄚ ㄈㄚ ㄉㄚ ㄊㄚ ㄋㄚ ㄌㄚ ㄍㄚ ㄎㄚ ㄏㄚ ㄓㄚ ㄔㄚ")
	for i := range 150 {
		w := word()
		left, right := syl[i/len(syl)], syl[i%len(syl)]
		corrections["ㄕˋ\t"+left+"\t"+right] = map[string]any{"Reading": "ㄕˋ", "Left": left, "Right": right, "Word": w, "LeftWord": word(), "RightWord": word(), "Serial": i}
		key := w + "\tㄕˋ ㄐㄧㄝˋ"
		readings[key], confirmed[key] = true, ev
		picked[left] = append(picked[left], w)
		if i%4 == 0 {
			ph := word() + word()
			if _, ok := phrases[ph]; !ok {
				phrases[ph] = "ㄕˋ"
				order = append(order, ph)
				uni[ph] += 2
				total += 2
			}
			seen[ph], seen[word()+word()] = 2, 1
		}
	}
	ws := strings.Fields("世界 她 Hello 丼 Git")
	for len(ws) < 40 {
		if w := word(); !slices.Contains(ws, w) {
			ws = append(ws, w)
		}
	}
	return personalFixture(t, map[string]any{
		"Bi": bi, "Ctx": ctx, "Uni": uni, "Uses": uni, "Total": total, "EvidenceByContext": pairs, "EvidenceByWord": words,
		"Corrections": corrections, "CorrectionSerial": 150, "Readings": readings, "Confirmed": confirmed, "Picked": picked,
		"Phrases": phrases, "PhraseOrder": order, "PhraseSeen": seen,
		"Pronouns":   map[string]any{"他": map[string]any{"Cues": map[string]any{"老師": map[string]any{}}, "Serial": 3}},
		"English":    map[string]any{"hello": map[string]any{"Text": "Hello", "Confirmed": 2, "Days": 1, "Usage": 2}},
		"Tombstones": map[string]bool{"很好": true, "Git": true, "git": true},
		"ZhuyinKeys": map[string]any{"世界\tㄉ": ev, "丼\tㄅ": ev, "\tㄉ": ev},
	}), ws
}

func TestUnlearnAllMatchesOneByOne(t *testing.T) {
	for seed := range uint64(5) {
		raw, words := batchLearningStore(t, seed)
		for _, n := range []int{1, 3, 4, 5, len(words)} {
			for _, op := range []string{"forget", "unlearn"} {
				t.Run(fmt.Sprintf("%d/%d/%s", seed, n, op), func(t *testing.T) {
					p := newLearningProbe(t)
					p.load(raw, 0)
					before := p.snapshot()
					edit := "edit+\t" + op + "\t"
					changed := p.add(edit + strings.Join(words[:n], ","))
					after := p.snapshot()
					p.add("Z\t1\t")
					restored := p.snapshot()
					for _, w := range words[:n] {
						p.add(edit + w)
					}
					individual := p.snapshot()
					p.run()
					p.want(changed, "1")
					base, got := p.store(before), p.store(after)
					if tableOf(base, "Bi")["世界觀\t她"] == nil || tableOf(got, "Bi")["世界觀\t她"] != nil ||
						(tableOf(got, "Tombstones")["世界"] == true) != (op == "forget") {
						t.Fatal("移除包含「世界」的詞對或停止學習標記錯誤")
					}
					if !compareValue(base, p.store(restored)) {
						t.Fatal("復原沒有還原整份個人資料")
					}
					if !compareValue(got, p.store(individual)) {
						t.Fatal("批次與逐筆移除結果不同")
					}
				})
			}
		}
	}
}

// 以片語觀察批次比對結果，和逐一 strings.Contains 對照，包含基本平面以外的字。
func TestContainsAny(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	chars := []rune("世界觀親子丼abc她𠮷😀")
	word := func(max int) string {
		var b strings.Builder
		for range 1 + r.IntN(max) {
			b.WriteRune(chars[r.IntN(len(chars))])
		}
		return b.String()
	}
	p := newLearningProbe(t)
	type check struct {
		id   int
		want map[string]any
	}
	var checks []check
	for range 10 {
		seen := map[string]int{}
		for len(seen) < 50 {
			seen[word(12)] = 1
		}
		p.load(personalFixture(t, map[string]any{"PhraseSeen": seen}), 0)
		for range 30 {
			var ws []string
			for range 1 + r.IntN(20) {
				ws = append(ws, word(3))
			}
			want := map[string]any{}
			for s := range seen {
				if !slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(s, w) }) {
					want[s] = float64(1)
				}
			}
			p.add("edit+\tunlearn\t" + strings.Join(ws, ","))
			checks = append(checks, check{p.snapshot(), want})
			// 同一份片語重複測不同詞組，僅在有移除片語時復原。
			if len(want) < len(seen) {
				p.add("Z\t1\t")
			}
		}
	}
	p.run()
	for i, c := range checks {
		if got := tableOf(p.store(c.id), "PhraseSeen"); !compareValue(got, c.want) {
			t.Fatalf("第 %d 批 %q 保留 %v，預期 %v", i, p.commands[c.id-1], got, c.want)
		}
	}
}
