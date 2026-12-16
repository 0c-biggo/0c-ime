//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func (s *touchProbe) reading(y string) proto.Snapshot {
	return s.typeKeys(layout.Standard.Keys(zhuyin.Syllable(y)))
}

func sendReadingProbe(t *testing.T, near bool) *touchProbe {
	t.Helper()
	return openProbe(t, func() (*lexicon.Mem, *lm.Mem) {
		return sessiontest.FuzzyLexicon(fzWord{"送", "ㄙㄨㄥˋ", 1e-3})
	}, fmt.Sprintf("s\t0\t%d", btoi(near)<<(4+fuzzy.SSh)))
}

// 讀音有字、是詞頭（#107 的 ㄟ）或模糊音的近音有字時照常收下，不提示。
func TestToneWithReadingIsNotRefused(t *testing.T) {
	s := openProbe(t, sessiontest.LiteralSyllables, "s\t0\t0")
	if snap := s.reading("ㄨㄛˇ"); snap.Bell || snap.Text() != "我" {
		t.Fatalf("有字的讀音照常：%q", snap.Text())
	}
	s = openProbe(t, sessiontest.PrefixOnly, "s\t0\t0")
	if snap := s.typeKeys("o "); snap.Bell || snap.Text() != "ㄟ" || s.Pending != "" || s.state("literals") != "1" {
		t.Fatalf("只能當詞頭的 ㄟ 照 #107 原樣留下，不擋：%q 暫存 %q", snap.Text(), s.Pending)
	}
	if snap := s.reading("ㄋㄧˇ"); snap.Text() != "ㄟ你" {
		t.Fatalf("ㄟ你：%q", snap.Text())
	}
	s = openProbe(t, sessiontest.PrefixOnly, "s\t0\t0")
	s.reading("ㄋㄧ")
	if snap := s.reading("ㄗ˙"); snap.Bell || snap.Text() != "妮子" {
		t.Fatalf("詞頭接得上：%q", snap.Text())
	}

	near := sendReadingProbe(t, true)
	if snap := near.reading("ㄕㄨㄥˋ"); snap.Bell || len(near.Syls) != 1 || near.Pending != "" {
		t.Fatalf("近音 ㄙㄨㄥˋ 有字：照常收下 %q 音節 %v", snap.Text(), near.Syls)
	}
	off := sendReadingProbe(t, false)
	if snap := off.reading("ㄕㄨㄥˋ"); !snap.Bell || off.Pending != "ㄕㄨㄥ" {
		t.Fatalf("模糊音關閉時 ㄕㄨㄥˋ 沒有字：擋下 %q", off.Pending)
	}
}

func TestEnglishInsertionDoesNotReselectSplitWord(t *testing.T) {
	s := openProbe(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		for _, word := range []string{"煩", "凡"} {
			lex.Add(lexicon.Entry{Surface: word, Reading: zhuyin.ParseReading("ㄈㄢˊ"), PRW: 1})
		}
		sys.SetUni("麻煩", 0.5)
		sys.SetUni("煩", 0.0001)
		sys.SetUni("凡", 0.1)
		return lex, sys
	}, "s\t0\t0")
	s.key("[") // 其他標點不能妨礙撤銷這次英數插入。
	s.reading("ㄇㄚˊ")
	if snap := s.reading("ㄈㄢˊ"); snap.Text() != "「麻煩" {
		t.Fatalf("需先組出原詞：%+v", snap)
	}
	s.key(proto.KeyLeft)
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key("1"); snap.Text() != "「麻1煩" {
		t.Fatalf("有其他同音字可解碼也不能擅自換字：%+v", snap)
	}
	s.key("2")
	s.key(proto.KeyBackspace)
	if snap := s.key(proto.KeyBackspace); snap.Text() != "「麻煩" {
		t.Fatalf("撤銷數字應恢復原詞：%+v", snap)
	}
	for _, c := range s.Cells {
		if c.Span != 0 || c.Fixed != "" {
			t.Fatal("刪掉分隔數字後應解除臨時文字保護")
		}
	}
	s.key("1")
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key(proto.KeyEnter); snap.Commit != "「麻1煩" {
		t.Fatalf("提交仍須符合畫面：%+v", snap)
	}
	var st struct{ Picked map[string][]string }
	if err := json.Unmarshal([]byte(s.query("w\t\t")), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Picked) != 0 {
		t.Fatal("保護文字不能被學成手動選字")
	}
}

// 字面插入的兩側顯示一般文字，跨音手選的詞庫讀音則要分別保留。
func TestFuzzyLockSurvivesALiteralInsertedInTheMiddle(t *testing.T) {
	const typed = "ㄗ ㄉㄠˋ"
	s := openProbe(t, func() (*lexicon.Mem, *lm.Mem) {
		return sessiontest.FuzzyLexicon(append(sessiontest.FuzzyFillers(typed), fzWord{"知道", "ㄓ ㄉㄠˋ", 1e-3}, fzWord{"道", "ㄉㄠˋ", 1e-3}, fzWord{"嗎", "ㄇㄚ˙", 1e-3})...)
	}, "s\t0\t240")
	s.reading("ㄗ")
	s.reading("ㄉㄠˋ")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	c := s.send(proto.Request{Type: proto.Candidates, Length: 2}).Candidates
	if c == nil {
		t.Fatal("沒有兩音節候選")
	}
	item, ok := fzFind(c.Items, "知道")
	if !ok {
		t.Fatalf("沒有知道：%+v", c.Items)
	}
	s.send(proto.Request{Type: proto.Select, Index: item.ID})
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	if snap := s.key("A"); snap.Text() != "知A道" || len(s.Cells) != 3 || s.Cells[0].Matched != "ㄓ" || s.Cells[2].Matched != "ㄉㄠˋ" {
		t.Fatalf("插入後兩側應保有讀音：%q %+v", snap.Text(), s.Cells)
	}
	s.key(proto.KeyEnd)
	if got := s.reading("ㄇㄚ˙").Text(); got != "知A道嗎" {
		t.Fatalf("繼續輸入不得退成注音：%q", got)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "知A道嗎" {
		t.Fatalf("提交 %q", got)
	}
}
