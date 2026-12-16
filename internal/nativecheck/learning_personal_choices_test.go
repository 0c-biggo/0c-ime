//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"testing"
)

func (p *learningProbe) personalChoice(word, reading string) int {
	p.t.Helper()
	return p.add(fmt.Sprintf("personal_probe\tchoice\t%d\t%s", p.entry(word), reading))
}

func TestCorrectionPenaltyPreviewDoesNotChangeStore(t *testing.T) {
	p := newCorrectionProbe(t)
	p.submit("", "再見", learnManual)
	before := p.snapshot()
	preview := p.personalChoice("在見", zaiJian+"\t在")
	persisted := p.personalChoice("在", zaiJian)
	after := p.snapshot()
	p.run()
	if p.numbers(preview, 2)[0] != 0 || p.numbers(persisted, 2)[0] <= 0 {
		t.Fatalf("當次手選應優先，取消後仍以先前紀錄為準：%s %s", p.replies[preview], p.replies[persisted])
	}
	p.want(after, p.replies[before])
}

// 更正存的是詞庫讀音，之後省調只比對音節本身，包含左右鄰音。
func TestUntonedSyllablesMatchStoredCorrections(t *testing.T) {
	p := newCorrectionProbe(t)
	p.pickBefore("在", "海")
	cases := []struct {
		reading string
		match   bool
	}{
		{"?ㄗㄞ ?ㄏㄞ", true}, {"?ㄗㄞ ㄏㄞˇ", true}, {"ㄗㄞˋ ?ㄏㄞ", true},
		{"?ㄗㄞ ㄏㄞˋ", false}, {"ㄗㄞˇ ?ㄏㄞ", false}, {"?ㄗㄞ", false}, {"?ㄗㄠ ?ㄏㄞ", false},
	}
	var other, selected []int
	for _, c := range cases {
		other = append(other, p.personalChoice("再", c.reading))
		selected = append(selected, p.personalChoice("在", c.reading))
	}
	p.run()
	for i, c := range cases {
		a, b := p.numbers(other[i], 2), p.numbers(selected[i], 2)
		if (a[0] > 0) != c.match || b[0] != 0 || (b[1] > 0) != c.match {
			t.Errorf("%s 更正適用 %v，「再」扣分 %g，「在」扣分 %g，證據 %g", c.reading, c.match, a[0], b[0], b[1])
		}
	}
}
