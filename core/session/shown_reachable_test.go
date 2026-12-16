package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newVariantReadingSession 是 #381 的測試詞庫，照 0.2.16 資料包的樣子：「突然」「突破」收了 ㄊㄨˊ 與 ㄊㄨ 兩個讀音
// （權重各半），單字的「突」只有 ㄊㄨˊ；讀 ㄊㄨ 的單字是「禿」「凸」。
func newVariantReadingSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
		prw  float64
	}{
		{"突", "ㄊㄨˊ", 2.5e-5, 1}, {"禿", "ㄊㄨ", 1.0e-6, 1}, {"凸", "ㄊㄨ", 2.0e-7, 1}, {"圖", "ㄊㄨˊ", 3.0e-4, 1},
		{"突然", "ㄊㄨˊ ㄖㄢˊ", 1.4e-4, 0.5}, {"突然", "ㄊㄨ ㄖㄢˊ", 1.4e-4, 0.5},
		{"突破", "ㄊㄨˊ ㄆㄛˋ", 1.2e-4, 0.5}, {"突破", "ㄊㄨ ㄆㄛˋ", 1.2e-4, 0.5},
		{"然", "ㄖㄢˊ", 1e-4, 1}, {"破", "ㄆㄛˋ", 1e-4, 1}, {"我", "ㄨㄛˇ", 5.4e-3, 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, e.uni)
	}
	return New(personal.NewModel(lex, sys))
}

// 組字條上的字已經在近音候選裡（開了模糊音）：移到第一個，連同它的讀音，不重複列。
func TestShownReachableMovesANearCandidateToTheFront(t *testing.T) {
	s := newVariantReadingSession()
	typeBare(s, "ㄊㄨ ")
	items := []decode.Candidate{{Entry: lexicon.Entry{Surface: "禿"}}, {Entry: lexicon.Entry{Surface: "凸"}}, {Entry: lexicon.Entry{Surface: "突"}}}
	items, matched := s.shownReachable(items, []string{"", "", "ㄊㄨˊ"}, 0)
	var got []string
	for _, c := range items {
		got = append(got, c.Entry.Surface)
	}
	if !slices.Equal(got, []string{"突", "禿", "凸"}) || !slices.Equal(matched, []string{"ㄊㄨˊ", "", ""}) {
		t.Errorf("候選 %v、讀音 %q，應為突（ㄊㄨˊ）、禿、凸", got, matched)
	}
	// 只打聲母的簡拼整列照舊。
	s = newVariantReadingSession()
	s.Toneless, s.Abbreviation = true, true
	typeBare(s, "ㄊ")
	before := []decode.Candidate{{Entry: lexicon.Entry{Surface: "禿"}}}
	if after, m := s.shownReachable(before, nil, 0); len(after) != 1 || m != nil {
		t.Errorf("只打聲母的簡拼不該動候選：%v %v", after, m)
	}
}
