package session

import (
	"slices"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// shownReachable 讓單獨一個音節的候選裡找得到組字條上的字（#381），接在 shownFirst 之後。
//
// 組字條（解碼）在尾端會顯示「更長的詞的開頭」（尾端前綴）。有些字只在詞裡才有某個讀音：詞庫的「突然」收了
// ㄊㄨ ㄖㄢˊ（兩岸讀音不同，權重各半），單字的「突」卻只有 ㄊㄨˊ。單打 ㄊㄨ 時組字條顯示「突」（突然的開頭）、
// Enter 也送得出去，候選卻只列讀 ㄊㄨ 的單字詞條，裡面沒有它：畫面上的字按 ↓ 找不到。0.2.16 的資料包有 5 個這樣的
// 音節（ㄊㄨ 突、ㄉㄧㄝ 跌、ㄈㄥˇ 諷、ㄋㄧㄢ 拈、ㄍㄚˇ 嘎）。該補的是資料（單字詞條缺這個讀音），這 5 個字已補進
// data/lexicon/chars.tsv，換了資料包就不再走到這裡；這條規則留著，給舊資料包與之後同類的缺漏用：
// 候選把這個字照它在別的聲調的單字詞條排第一個，當成跨音候選（附註是詞庫的讀音，選了之後照那個讀音鎖定、學習），
// 畫面與候選一致，↓ 再 Enter 送出的仍是畫面上的字。
//
// 只看同一個音節的其他聲調：這 5 個都是聲調不同。找不到（自訂詞、個人片語的開頭是完全不同的讀音）時不動。
// 只打聲母的簡拼整列照舊（同 shownFirst）；兩個以上的音節不套用。
func (s *Session) shownReachable(items []decode.Candidate, matched []string, pos int) ([]decode.Candidate, []string) {
	if !s.loneSyllable(pos) || s.loneInitial(pos) {
		return items, matched
	}
	shown := ""
	for _, g := range s.path {
		if g.Start == pos && g.End == pos+1 {
			shown = g.Word
		}
	}
	if utf8.RuneCountInString(shown) != 1 {
		return items, matched
	}
	front := func(c decode.Candidate, reading string) {
		items = slices.Insert(items, 0, c)
		if matched == nil {
			matched = make([]string, len(items))
		} else {
			matched = slices.Insert(matched, 0, "")
		}
		matched[0] = reading
	}
	switch at := slices.IndexFunc(items, func(c decode.Candidate) bool { return c.Entry.Surface == shown }); {
	case at == 0:
		return items, matched
	case at > 0: // 已經在近音候選裡：移到第一個
		c, reading := items[at], ""
		if at < len(matched) {
			reading = matched[at]
			matched = slices.Delete(matched, at, at+1)
		}
		items = slices.Delete(items, at, at+1)
		front(c, reading)
		return items, matched
	}
	typed := s.syls[pos]
	var best lexicon.Entry
	for tone := 1; tone <= 5; tone++ {
		y := typed.Base().WithTone(tone)
		if y == typed {
			continue
		}
		for _, e := range s.model.Source().Exact([]zhuyin.Syllable{y}) {
			if e.Surface == shown && !e.Correction && e.PRW > best.PRW {
				best = e
			}
		}
	}
	if best.Surface == "" {
		return items, matched
	}
	front(decode.Candidate{Entry: best}, zhuyin.Key(best.Reading))
	return items, matched
}
