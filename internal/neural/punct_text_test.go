package neural

import (
	"errors"
	"strings"
	"unicode"

	"github.com/0c-biggo/0c-ime/core/punct"
)

// 提交時補標點的規則（以前在 punct_runtime.py，與訓練、評測的 punctuation_data 逐字相同）：只插入標點、
// 不改原字；可插入位置由 eligibleBoundaries 決定，段尾不補；各位置取機率最高的標點，≥ 套件門檻才插入；開頭單個
// 數字後不補頓號。長於一個窗口時依 manifest 的窗口與步長滑動，每個位置取離窗口邊緣最遠的那一窗。模型輸入是
// 雙向 encoder 的 [BOS][任務] 原文（punct-encoder-20260930）。

// PunctLabels 是模型的類別：不補、，。？！、；
var PunctLabels = []string{"", "，", "。", "？", "！", "、", "；"}

const punctMaxText = 256

// 訓練語料的「一、」「二、」條列標題讓模型在開頭數字後補頓號（「一本正經」→「一、本正經」）；輸入法提交的是片段，不補。
var enumerators = func() map[rune]bool {
	m := map[rune]bool{}
	for _, r := range "一二三四五六七八九十壹貳參肆伍陸柒捌玖拾甲乙丙丁戊己庚辛壬癸" {
		m[r] = true
	}
	return m
}()

func isHan(r rune) bool { return r >= 0x3400 && r <= 0x9fff || r >= 0x20000 && r <= 0x323af }

// isSpace 是 Python 的 str.isspace：Unicode 空白再加 U+001C–U+001F。
func isSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// urlStop 是網址之後不算網址的字元（以前的 (?:https?://|www\.)[^\s，。！？、；「」『』（）【】]+）。
func urlStop(r rune) bool {
	return isSpace(r) || strings.ContainsRune("，。！？、；「」『』（）【】", r)
}

// urlPrefix 回傳 text[i:] 開頭的網址前綴長度（不分大小寫的 https://、http://、www.），沒有時為 0。
func urlPrefix(text []rune, i int) int {
	for _, p := range []string{"https://", "http://", "www."} {
		pr := []rune(p)
		if i+len(pr) <= len(text) && strings.EqualFold(string(text[i:i+len(pr)]), p) {
			return len(pr)
		}
	}
	return 0
}

// eligibleBoundaries 回報每個字之後可不可以插入標點。
func eligibleBoundaries(text []rune) []bool {
	protected := make([]bool, len(text))
	for i := 0; i < len(text); {
		n := urlPrefix(text, i)
		end := i + n
		for n > 0 && end < len(text) && !urlStop(text[end]) {
			end++
		}
		if n == 0 || end == i+n { // 前綴之後至少要有一個字才算網址
			i++
			continue
		}
		for k := i; k < end; k++ {
			protected[k] = true
		}
		i = end
	}
	allowed := make([]bool, len(text))
	for i, r := range text {
		var next, visible rune
		if i+1 < len(text) {
			next = text[i+1]
		}
		for _, c := range text[i+1:] {
			if !isSpace(c) {
				visible = c
				break
			}
		}
		allowed[i] = isHan(r) && !protected[i] &&
			(next == 0 || isHan(next) || isSpace(next)) &&
			(visible == 0 || isHan(visible) || visible < 0x80 && (unicode.IsLetter(visible) || unicode.IsDigit(visible)))
	}
	return allowed
}

// punctWindows 是窗口的起點：短文一窗；長文每 stride 一窗，最後一窗貼齊結尾。
func punctWindows(n, window, stride int) []int {
	if n <= window {
		return []int{0}
	}
	var starts []int
	for s := 0; s < n-window; s += stride {
		starts = append(starts, s)
	}
	return append(starts, n-window)
}

var errPunctText = errors.New("unsupported_text")

// punctEdits 依每個位置的機率（probs[i] 是第 i 個字之後的類別分布）決定插入的標點。
func punctEdits(text []rune, allowed []bool, probs [][]float32, threshold float64) []punct.Edit {
	var out []punct.Edit
	for i := 0; i+1 < len(text); i++ { // 段尾不補
		p := probs[i]
		k := 1
		for j := 2; j < len(p); j++ {
			if p[j] > p[k] {
				k = j
			}
		}
		if i == 0 && PunctLabels[k] == "、" && enumerators[text[0]] {
			continue
		}
		if allowed[i] && float64(p[k]) >= threshold {
			out = append(out, punct.Edit{Offset: i + 1, Text: PunctLabels[k]})
		}
	}
	return out
}
