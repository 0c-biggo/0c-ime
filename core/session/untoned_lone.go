package session

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 單獨一個不打聲調的音節（#360）。
//
// 沒有前文時，解碼與候選都從句首算：P(w | 句首) 是系統的句首配對與詞頻的內插。系統的句首配對其實是語料的
// 「片段開頭」（語料在非漢字處切開），接在阿拉伯數字後面的字（年、月、日、號、億、萬）在那裡特別多：0.2.13 的資料包
// 「號」的句首配對是它詞頻的 3.4 倍，「好」只有 0.43 倍。打了聲調時是同一個聲調的字互相比，差距通常夠大、看不出來；
// 不打聲調時五個聲調最常用的字放在一起比，ㄏㄠ 就成了「號」在「好」前面、ㄧ 是「以」在「一」前面。
//
// 一段組字（標點、英數隔開的一段）只有一個音節、那個音節沒打聲調、又沒有任何前文時，這個字沒有別的線索：
// 句首不看系統的句首配對，只照詞頻（loneScorer）；單字再改用含詞內的字頻（#374）。解碼、候選、補全與神經評分的
// N-best 都經 configureDocumentContext 設定評分器，用的是同一套分數。組字條顯示的字還會看「以它開頭、學過的更長的詞」
// （尾端前綴，學過「號碼」的人單打 ㄏㄠ 是「號」加上補全），候選只列剛好一個字的詞；兩者不同時候選把組字條上
// 那個字排第一個（shownFirst，#377）。以下情形照舊，由語言模型決定：
//
//   - 這一段有兩個以上的音節（前後文在組字裡）。
//   - 有已確認的文件前文、接在字面數字或字面英文詞後面（configureDocumentContext 前面幾項）。
//   - 游標前是阿拉伯數字（#337）：句首配對偏向的正是這種位置，「3」後面的 ㄏㄠ 照舊是「號」。
//   - 打了聲調的音節不使用省調字頻。#380 只在孤立單音節的單字與詞頭分數接近時複核（toned_lone.go）。
//     有前後文的片段仍照原模型選字，例如「第2季」「漲3.21」。候選第一個跟隨組字條（#379，純聲母除外）。
//   - 注音九宮格「自動切字」（nine_segment.go）：位置是鍵、不是音節，一個音節的鍵可以重切成兩個字，不算單獨一個音節。
//
// 沒打聲調的簡拼（ㄏ、ㄧ）、九宮格按聲調鍵完成而聲調未指定的音節、漢語拼音沒打聲調的音節都算。

// loneScorer 在句首不看系統語言模型的句首配對（personal.Model.UnigramProb）；其他前詞照原模型。
// 個人在句首的觀察照算：單獨打 ㄏㄠ 選過「號」的人，下次照樣是「號」。
//
// 句首的單字另外用含詞內的字頻（chars，personal.Model.CharUnigrams，#374）代替單字詞頻：單字詞頻是這個字
// 「不在任何已收的詞裡」的次數，不成詞的字（卅、人名用字）反而排在常用字（薩、民）前面。多字詞照原來的詞頻。
type loneScorer struct {
	*personal.Model
	chars personal.CharUnigrams
}

func (m *loneScorer) Prob(left, w string) float64 {
	if left != lm.BOS {
		return m.Model.Prob(left, w)
	}
	if u, ok := m.chars.Of(w); ok {
		return m.Model.UnigramProbOf(left, w, u)
	}
	return m.Model.UnigramProb(left, w)
}

func (m *loneScorer) SystemProb(left, w string) float64 {
	if left != lm.BOS {
		return m.Model.SystemProb(left, w)
	}
	if u, ok := m.chars.Of(w); ok {
		return m.Model.UnigramSystemProbOf(u)
	}
	return m.Model.UnigramSystemProb(w)
}

func (m *loneScorer) PriorMass(left, w string) float64 {
	if left != lm.BOS {
		return m.Model.PriorMass(left, w)
	}
	if u, ok := m.chars.Of(w); ok {
		return m.Model.UnigramPriorMassOf(left, u)
	}
	return m.Model.UnigramPriorMass(left, w)
}

func (m *loneScorer) HasContext(left string) bool {
	return left == lm.BOS || m.Model.HasContext(left)
}

// loneBases 是 start 那個單獨、沒打聲調的音節裡，單字要照字頻查的讀音（不帶聲調）：一般只有打的那一個；注音九宮格、
// 鍵位有歧義的排列是那串鍵的每個讀音。近音、觸控修正換出來的音不是打的音，不算。
//
// 簡拼分兩種：
//
//   - 打的注音本身就是完整音節（ㄨ*、ㄓ*、ㄧ*）：展開出來的音節（ㄨㄛ、ㄨㄟ……）用字頻，打的那個音節（ㄨ）照原來的
//     單字詞頻。展開成其他音節要付成本（input.AbbreviationCost），那個成本是照單字詞頻校準的；打的音節的字也換成
//     字頻（普遍高好幾倍）的話，整組會排到展開出來的常用字前面，ㄨ 的「我」「為」、ㄓ 的「這」、ㄧ 的「有」「要」
//     掉出手機候選列的前幾格。這樣展開的字只會被別的展開的字超過，不會被打的音節的字超過。
//   - 只打聲母（ㄉ*，loneInitial）：解碼照原來的單字詞頻，選字時另用 rankInitial 補詞首。單打一個聲母要的多半是虛詞（跟、但、都、被），
//     它們幾乎都是單獨成詞，字頻會把常出現在詞裡的實詞（國、台、公）排到前面；手機用語料開頭的字數過，三種算法
//     前八格都變差。
func (s *Session) loneBases(start int) []zhuyin.Syllable {
	if s.loneInitial(start) {
		return nil
	}
	typed := zhuyin.Syllable(s.syls[start].Text())
	var out []zhuyin.Syllable
	for _, h := range s.expand(s.syls)[start] {
		if !h.Untoned || h.Corrected || h.Width() != 1 {
			continue
		}
		b := h.Syl.Base()
		if h.Abbreviated && b == typed || slices.Contains(out, b) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// loneInitial 回報 start 是不是只打聲母的簡拼音節（ㄉ*）：打的注音本身不是完整音節。
func (s *Session) loneInitial(start int) bool {
	y := s.syls[start]
	return y.Abbreviated() && !y.Base().Legal()
}

// toneOpen 回報音節 y 的聲調是不是完全沒打：沒打聲調的音節，或沒打聲調的簡拼（ㄏ*；ㄏ*ˋ 打了聲調，不算）。
func toneOpen(y zhuyin.Syllable) bool {
	return y.Untoned() && (!y.Abbreviated() || strings.HasSuffix(string(y), string(zhuyin.AbbrevMark)))
}

// loneSyllable 回報從 start 開始的那一段組字（到下一個字面文字為止）是不是只有一個音節，打沒打聲調都算。
// start 不是一段的開頭時回報 false。
func (s *Session) loneSyllable(start int) bool {
	if start < 0 || start >= len(s.syls) || s.literals[start] || len(s.nineSeg) > 0 {
		return false
	}
	return !(start > 0 && !s.literals[start-1] || start+1 < len(s.syls) && !s.literals[start+1])
}

// loneUntoned 回報從 start 開始的那一段組字是不是只有一個音節、而且沒打聲調。
func (s *Session) loneUntoned(start int) bool {
	return s.loneSyllable(start) && toneOpen(s.syls[start])
}

// shownFirst 把組字條上 pos 那個字排到單字候選的第一個（#377、#379）。只用在單獨一個音節，打沒打聲調都算：
// 組字條（解碼）除了剛好一個字的詞，還看「以這個字開頭、更長的詞」的總量（尾端前綴），所以會顯示詞的開頭——
// 學過「號碼」的人單打 ㄏㄠ 顯示「號」，沒有學習紀錄時 ㄧˋ 顯示「一」；候選只比剛好一個字的詞（ㄏㄠ「好」第一、
// ㄧˋ「億」第一）。候選視窗是用來改組字條上那個字的，第一個要是它，不然按 ↓ 再按 Enter 會把畫面上的字換掉；
// 其餘的順序不變。那個字不在候選裡（近音、自動修正、只在詞裡才有的讀音）時不動，
// 由 shownReachable 接手（#381）。
// 兩個以上的音節不套用，照原來的排法。
func (s *Session) shownFirst(items []decode.Candidate, pos int) {
	if !s.loneSyllable(pos) {
		return
	}
	if s.loneInitial(pos) {
		if _, ok := s.dec.Score.(*loneScorer); ok && utf8.RuneCountInString(string(s.syls[pos].Base())) == 1 {
			s.rankInitial(items)
		}
		return
	}
	shown := ""
	for _, g := range s.path {
		if g.Start == pos && g.End == pos+1 {
			shown = g.Word
		}
	}
	at := slices.IndexFunc(items, func(c decode.Candidate) bool { return c.Entry.Surface == shown })
	if shown == "" || at <= 0 {
		return
	}
	c := items[at]
	copy(items[1:at+1], items[:at])
	items[0] = c
}

// #382 對應 C 的 rank_initial。純聲母保留第一格，只在詞首用量足以把後五格
// 的字推到第二格時，重排前八格。候選翻頁設定不影響這份順序。
func (s *Session) rankInitial(items []decode.Candidate) {
	src, ok := s.model.LM.(interface{ WordStartMass(string) float64 })
	if !ok || len(items) <= 5 {
		return
	}
	var scores [10]float64
	best, n := 1, 1
	for ; n < len(items) && n < len(scores) && !items[n].Entry.Rare; n++ {
		e := items[n].Entry
		scores[n] = items[n].Score
		if mass := src.WordStartMass(e.Surface); mass > 0 {
			// 用比值替換原有的單字機率，保留簡拼成本與讀音權重。
			p := s.model.UnigramReadingProb(lm.BOS, e)
			if q := s.model.UnigramReadingProbOf(lm.BOS, e, mass); q > p && p > 0 {
				scores[n] += math.Log(q / p)
			}
		}
		if scores[n] > scores[best] {
			best = n
		}
	}
	if best < 5 {
		return
	}
	for i := 2; i < min(n, 8); i++ {
		from := i
		if i == 7 && best >= 8 {
			from = best
		}
		c, score := items[from], scores[from]
		j := i
		for j > 1 && score > scores[j-1] {
			scores[j] = scores[j-1]
			j--
		}
		scores[j] = score
		copy(items[j+1:from+1], items[j:from])
		items[j] = c
	}
}
