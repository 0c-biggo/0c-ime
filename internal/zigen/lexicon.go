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
func Chars(words []lexicon.Entry, codes map[rune][]string, uni func(string) float64) []lexicon.Entry {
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
	var out []lexicon.Entry
	for r, list := range codes {
		p := 1e-12 // 詞庫沒有的字排最後
		if top > 0 {
			p = max(p, freq[r]/top)
		}
		for _, c := range list {
			w := string(r)
			out = append(out, lexicon.Entry{Surface: w, Reading: []zhuyin.Syllable{zhuyin.Syllable(c)}, PRW: p, Rare: rare[w]})
		}
	}
	return out
}
