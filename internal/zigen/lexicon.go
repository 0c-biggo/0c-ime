// Package zigen 把注音詞庫改成以字根碼查詢的詞庫。格式與 lexicon.bin 相同，讀音欄放字根碼。
package zigen

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// maxReadings 限制一個詞的打法組合。字有多個碼時每一種都收，長詞才會碰到上限。
const maxReadings = 64

// Entries 產生速成的詞庫：codes 裡的每個字，以及 words 中每個字都有碼的詞。
func Entries(words []lexicon.Entry, codes map[rune][]string) []lexicon.Entry {
	rare := map[string]bool{}
	seen := map[string]bool{}
	var out []lexicon.Entry
	add := func(w string) {
		if seen[w] {
			return
		}
		seen[w] = true
		readings := [][]zhuyin.Syllable{nil}
		for _, r := range w {
			var next [][]zhuyin.Syllable
			for _, p := range readings {
				for _, c := range codes[r] {
					if len(next) == maxReadings {
						break
					}
					next = append(next, append(p[:len(p):len(p)], zhuyin.Syllable(c)))
				}
			}
			readings = next
		}
		for _, r := range readings {
			out = append(out, lexicon.Entry{Surface: w, Reading: r, PRW: 1, Rare: rare[w]})
		}
	}
	for _, e := range words {
		if e.Rare {
			rare[e.Surface] = true
		}
	}
	for r := range codes {
		add(string(r))
	}
	for _, e := range words {
		if !e.Correction {
			add(e.Surface)
		}
	}
	return out
}

// Chars 產生倉頡的詞庫，只有單字。PRW 放相對字頻，引擎用它排候選和猜測。
// 字頻是 words 裡所有含這個字的詞的機率總和，uni 是語言模型的詞機率。
// extra 是另外收的碼（倉頡五代）：同一個碼已有 codes 的字時，一律排在它們後面，原本的順序不變。
// 字頻都略低一點，引擎要在一個字的幾個碼裡選一個來提示時，選到 codes 的。
func Chars(words []lexicon.Entry, codes, extra map[rune][]string, uni func(string) float64) []lexicon.Entry {
	rare := map[string]bool{}
	seen := map[string]bool{}
	freq := map[rune]float64{}
	top := 0.0
	for _, e := range words {
		if e.Rare {
			rare[e.Surface] = true
		}
		if e.Correction || seen[e.Surface] {
			continue
		}
		seen[e.Surface] = true
		p := uni(e.Surface)
		for _, r := range e.Surface {
			freq[r] += p
			if len(codes[r]) > 0 {
				top = max(top, freq[r])
			}
		}
	}
	weight := func(r rune) float64 {
		if top == 0 {
			return 1e-12
		}
		return max(1e-12, freq[r]/top) // 詞庫沒有的字排最後
	}
	var out []lexicon.Entry
	last := map[string]float64{} // 每個碼排在最後的字
	add := func(r rune, code string, p float64) {
		w := string(r)
		out = append(out, lexicon.Entry{Surface: w, Reading: []zhuyin.Syllable{zhuyin.Syllable(code)}, PRW: p, Rare: rare[w]})
	}
	for r, list := range codes {
		p := weight(r)
		for _, c := range list {
			add(r, c, p)
			if q, ok := last[c]; !ok || p < q {
				last[c] = p
			}
		}
	}
	for r, list := range extra {
		for _, c := range list {
			p := weight(r) * (1 - 1e-6) // PRW 存成 float32
			if q, ok := last[c]; ok {
				p *= q / 2
			}
			add(r, c, p)
		}
	}
	return out
}
