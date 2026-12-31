//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #382：好、還、台的單字詞頻不包含以它們開頭的常用詞。後綴「化」則不該因此往前排。
func initialWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		word, reading string
		freq          float64
	}{
		{"和", "ㄏㄢˋ", 2759}, {"會", "ㄏㄨㄟˋ", 1944}, {"後", "ㄏㄡˋ", 1666}, {"很", "ㄏㄣˇ", 1665},
		{"或", "ㄏㄨㄛˋ", 1601}, {"還", "ㄏㄞˊ", 1361}, {"好", "ㄏㄠˇ", 823}, {"黃", "ㄏㄨㄤˊ", 457}, {"化", "ㄏㄨㄚˋ", 211},
		{"還是", "ㄏㄞˊ ㄕˋ", 1400}, {"還有", "ㄏㄞˊ ㄧㄡˇ", 987}, {"好像", "ㄏㄠˇ ㄒㄧㄤˋ", 1200}, {"好看", "ㄏㄠˇ ㄎㄢˋ", 585},
		{"文化", "ㄨㄣˊ ㄏㄨㄚˋ", 3200},
		{"他", "ㄊㄚ", 3684}, {"她", "ㄊㄚ", 1365}, {"它", "ㄊㄚ", 747}, {"圖", "ㄊㄨˊ", 593},
		{"天", "ㄊㄧㄢ", 538}, {"太", "ㄊㄞˋ", 464}, {"推", "ㄊㄨㄟ", 322}, {"聽", "ㄊㄧㄥ", 271},
		{"台", "ㄊㄞˊ", 257}, {"同", "ㄊㄨㄥˊ", 118}, {"台灣", "ㄊㄞˊ ㄨㄢ", 5400}, {"同時", "ㄊㄨㄥˊ ㄕˊ", 1800},
		{"去", "ㄑㄩˋ", 1265}, {"前", "ㄑㄧㄢˊ", 997}, {"其", "ㄑㄧˊ", 840}, {"卻", "ㄑㄩㄝˋ", 825},
		{"請", "ㄑㄧㄥˇ", 487}, {"全", "ㄑㄩㄢˊ", 485}, {"其實", "ㄑㄧˊ ㄕˊ", 1854}, {"全部", "ㄑㄩㄢˊ ㄅㄨˋ", 1851},
	} {
		lex.Add(lexicon.Entry{Surface: e.word, Reading: zhuyin.ParseReading(e.reading), PRW: 1})
		sys.SetUni(e.word, e.freq/1e6)
	}
	return lex, sys
}

func TestLoneInitialOffersWordStarts(t *testing.T) {
	const flags = ipcToneOptional | ipcAbbreviation
	for _, c := range []struct {
		initial, first, pick string
		front                []string
	}{
		{"ㄏ", "和", "好", []string{"還", "好"}},
		{"ㄊ", "他", "台", []string{"台"}},
	} {
		t.Run(c.initial, func(t *testing.T) {
			s := openBox(t, initialWords, flags)
			s.bare(c.initial)
			menu := s.key(proto.KeyDown)
			if menu.Candidates == nil || len(menu.Candidates.Items) < 9 {
				t.Fatalf("候選不足 %+v", menu.Candidates)
			}
			got := itemTexts(menu)
			if got[0] != c.first || menu.Text() != c.first {
				t.Errorf("首選應保留 %s，組字 %s，候選 %v", c.first, menu.Text(), got)
			}
			for _, w := range c.front {
				if !slices.Contains(got[:5], w) {
					t.Errorf("%s 未進前五格 %v", w, got)
				}
			}
			if slices.Contains(got[:8], "化") || slices.Contains(got[:8], "同") {
				t.Errorf("原本的常用字被擠掉 %v", got)
			}
			const preview = 4 | 1<<27
			if words := previewPending(t, s.engine.data, preview, bareKeys(c.initial)); !slices.Equal(words, got) {
				t.Errorf("預覽 %v 和選單 %v 不一致", words, got)
			}
			pickText(t, s, c.pick)
			if snap := s.key(proto.KeyEnter); snap.Commit != c.pick {
				t.Errorf("選 %s 後送出 %q", c.pick, snap.Commit)
			}
			if next := loneCandidates(t, s, c.initial); next[0] != c.pick {
				t.Errorf("選過 %s 後的首選 %v", c.pick, next)
			}
		})
	}
}

func TestLoneInitialPreservesVisibleWordStarts(t *testing.T) {
	// 「其」已在前五格。「全」也常用在詞首，仍要讓「請」留在前五格。
	s := openBox(t, initialWords, ipcToneOptional|ipcAbbreviation)
	if got := loneCandidates(t, s, "ㄑ"); !slices.Equal(got, []string{"去", "前", "其", "卻", "請", "全"}) {
		t.Errorf("ㄑ 的候選 %v", got)
	}
}

func TestLoneInitialAcrossPages(t *testing.T) {
	for _, size := range []int{8, 9, 10} {
		p := basicStyle()
		p.Rules.CandidatePageSize = size
		s := openStyledBox(t, initialWords, ipcToneOptional|ipcAbbreviation, p)
		s.bare("ㄊ")
		got := itemTexts(s.key(proto.KeyDown))
		if len(got) != size || got[1] != "台" {
			t.Fatalf("每頁 %d 字，台應在第二格，收到 %v", size, got)
		}
		if size == 8 {
			if page := itemTexts(s.key(proto.KeyPageDown)); !slices.Equal(page, []string{"聽", "同", "ㄊ"}) {
				t.Errorf("移入台後第二頁 %v", page)
			}
		}
	}
}
