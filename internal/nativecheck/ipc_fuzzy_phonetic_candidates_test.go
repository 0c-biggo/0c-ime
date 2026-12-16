//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

const typoReading = sessiontest.TypoReading
const repairReading = sessiontest.IdiomReading

func splitTypoSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, splitTypoWords, 0)
}

func splitTypoWords() (*lexicon.Mem, *lm.Mem) {
	return sessiontest.SplitTypo(.1)
}

func typoSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, typoWords, 0)
}

func typoWords() (*lexicon.Mem, *lm.Mem) {
	return sessiontest.FuzzyLexicon(
		fzWord{"一年難近", typoReading, 1e-8},
		fzWord{"一言難盡", repairReading, 1e-2},
		fzWord{"啊", "ㄚ", 1e-3},
		fzWord{"泰平盛世", "ㄊㄞˋ ㄆㄧㄥˊ ㄕㄥˋ ㄕˋ", 1e-8},
		fzWord{"太平盛世", "ㄊㄞˋ ㄆㄧㄥˊ ㄕㄥˋ ㄕˋ", 1e-2})
}

func TestWholeWordPickerKeepsRawLastAndExactChoice(t *testing.T) {
	s := splitTypoSession(t)
	fzType(s, typoReading)
	// 句尾 ↓ 選結束在游標的詞（難盡）；單字清單由明確的詞長請求打開，原樣注音仍排最後。
	if snap := s.key(proto.KeyDown); snap.Candidates == nil || snap.Candidates.Start != 2 || snap.Candidates.Length != 2 {
		t.Fatalf("tail Down: %+v", snap.Candidates)
	}
	snap := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	first := snap.Candidates.Items[0].Text
	end := s.key(proto.KeyEnd).Candidates
	last := end.Items[end.Highlight].Text
	s.key(proto.KeyHome)
	if last != "ㄐㄧㄣˋ" {
		t.Fatalf("raw last: %q", last)
	}
	if got := s.key(proto.KeyEnter).Text(); !strings.HasSuffix(got, first) || len([]rune(got)) != 4 {
		t.Fatal(got)
	}
	s = splitTypoSession(t)
	fzType(s, typoReading)
	s.send(proto.Request{Type: proto.Candidates, Length: 1})
	lastPage := s.key(proto.KeyEnd).Candidates
	raw := lastPage.Items[lastPage.Highlight]
	s.key(proto.KeyHome)
	if got := s.send(proto.Request{Type: proto.Select, Index: raw.ID}).Text(); !strings.HasSuffix(got, "ㄐㄧㄣˋ") {
		t.Fatal("raw ID displaced")
	}
}

func TestPhoneticCandidatesAreSelectionOnly(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		s := typoSession(t)
		before := fzType(s, typoReading).Text()
		if before == "一言難盡" {
			t.Fatal("new repair leaked into automatic decoding")
		}
		if cancel {
			items := fzList(s, 0, 4)
			it, ok := fzFind(items, "一言難盡")
			if !ok || it.Note != "近音 "+repairReading || it.Label != "" {
				t.Fatalf("missing provenance: %+v", items)
			}
			if items[0].Text != "一年難近" {
				t.Fatalf("original first candidate changed: %+v", items)
			}
			if got := s.key(proto.KeyEscape).Text(); got != before {
				t.Fatalf("cancel changed composition: %q", got)
			}
		}
		if got := s.key(proto.KeyEnter).Commit; got != before {
			t.Fatalf("direct commit changed: %q, want %q", got, before)
		}
	}
}

func TestPhoneticCandidateNavigationBothDirections(t *testing.T) {
	for _, before := range []bool{false, true} {
		s := navBox(t, typoWords, before, false)
		fzType(s, typoReading)
		cursor := 0
		if before {
			cursor = 4
		}
		s.send(proto.Request{Type: proto.Cursor, To: cursor})
		s.send(proto.Request{Type: proto.Candidates, Length: 1})
		for range 4 {
			snap := s.key(proto.KeyTab)
			if snap.Candidates != nil && snap.Candidates.Length == 4 {
				it, ok := fzFind(snap.Candidates.Items, "一言難盡")
				if !ok || it.Note != "近音 "+repairReading {
					t.Fatalf("repair not on first page: %+v", snap.Candidates)
				}
				s.send(proto.Request{Type: proto.Select, Index: it.ID})
				break
			}
		}
		if fzStyled(s.last, proto.StyleLocked) != "一言難盡" {
			t.Fatalf("selection did not lock repair: %+v", s.last.Preedit)
		}
		s.send(proto.Request{Type: proto.Cursor, To: 4})
		if got := s.reading("ㄚ").Text(); got != "一言難盡啊" {
			t.Fatalf("continued input lost selection: %q", got)
		}
		s.key(proto.KeyEnter)
		st := fzLearning(t, s)
		if st.Uni["一言難盡"] != 0 || st.Uses["一言難盡"] != 0 {
			t.Fatal("assisted input learned as independent evidence")
		}
		for reading := range st.Readings {
			if strings.Contains(reading, "一言難盡") {
				t.Fatal("incorrect input learned as a pronunciation")
			}
		}
	}
}

func TestPhoneticCandidateScope(t *testing.T) {
	for _, tc := range []struct {
		typed, target, reading string
		want                   bool
	}{
		{typoReading, "一言難盡", repairReading, true},
		{typoReading + " ㄚ", "一言難盡啊", repairReading + " ㄚ", true},
		{"ㄧ ㄋㄧㄢˊ ㄋㄢˊ ㄧㄣˋ", "一言難盡", repairReading, false}, // two edits
		{"ㄧ ㄧㄢˇ ㄋㄢˊ ㄐㄧㄣˋ", "一言難盡", repairReading, false}, // tone
		{"ㄏㄢˋ ㄏㄨㄚˋ", "漫畫", "ㄇㄢˋ ㄏㄨㄚˋ", false},
		{"ㄌㄧㄣˊ ㄒㄧㄢ ㄕㄥ", "劉先生", "ㄌㄧㄡˊ ㄒㄧㄢ ㄕㄥ", false},
	} {
		t.Run(tc.target+tc.typed, func(t *testing.T) {
			extra := append(sessiontest.FuzzyFillers(tc.typed), fzWord{tc.target, tc.reading, 0.1})
			s := fuzzySession(t, fuzzy.Config{}, extra...)
			fzType(s, tc.typed)
			_, got := fzFind(fzList(s, 0, len(strings.Fields(tc.typed))), tc.target)
			if got != tc.want {
				t.Fatalf("repair present %v, want %v", got, tc.want)
			}
		})
	}
	// A long sentence does not make its two-character component eligible.
	s := fuzzySession(t, fuzzy.Config{}, append(sessiontest.FuzzyFillers("ㄧ ㄋㄧㄢˊ ㄏㄢˋ ㄏㄨㄚˋ"), fzWord{"漫畫", "ㄇㄢˋ ㄏㄨㄚˋ", .1})...)
	fzType(s, "ㄧ ㄋㄧㄢˊ ㄏㄢˋ ㄏㄨㄚˋ")
	if _, ok := fzFind(fzList(s, 2, 2), "漫畫"); ok {
		t.Fatal("short word inside a long sentence was repaired")
	}
}

func TestPhoneticCandidatePreservesDeliberateNameAndCanBeReselected(t *testing.T) {
	s := typoSession(t)
	fzType(s, "ㄊㄞˋ ㄆㄧㄥˊ ㄕㄥˋ ㄕˋ")
	fzSelect(t, s, 0, 4, "泰平盛世")
	if got := s.reading("ㄚ").Text(); got != "泰平盛世啊" {
		t.Fatalf("deliberate name overwritten: %q", got)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "泰平盛世啊" {
		t.Fatal(got)
	}
	s = typoSession(t)
	fzType(s, typoReading)
	fzSelect(t, s, 0, 4, "一言難盡")
	picked := fzSelect(t, s, 0, 4, "一年難近")
	if picked.Note != "" || fzStyled(s.last, proto.StyleLocked) != "一年難近" || s.key(proto.KeyEnter).Commit != "一年難近" {
		t.Fatal("could not restore literal original reading")
	}
}

func TestPhoneticCandidateSkipsAliasesAndDeduplicatesDialect(t *testing.T) {
	lex, sys := typoWords()
	lex.Add(lexicon.Entry{Surface: "錯誤別名", Reading: zhuyin.ParseReading(repairReading), PRW: 1, Correction: true})
	s := fuzzyBox(t, fuzzy.Config{}, lex, sys)
	fzType(s, typoReading)
	if _, ok := fzFind(fzList(s, 0, 4), "錯誤別名"); ok {
		t.Fatal("correction alias bypassed edit budget")
	}
	s = fuzzySession(t, allPairs(), append(sessiontest.FuzzyFillers("ㄒㄧㄣ ㄒㄧㄥ ㄓ ㄏㄨㄛˇ"), fzWord{"星星之火", "ㄒㄧㄥ ㄒㄧㄥ ㄓ ㄏㄨㄛˇ", .1})...)
	fzType(s, "ㄒㄧㄣ ㄒㄧㄥ ㄓ ㄏㄨㄛˇ")
	items := navTexts(fzList(s, 0, 4))
	if slices.Index(items, "星星之火") < 0 || strings.Count(strings.Join(items, ","), "星星之火") != 1 {
		t.Fatalf("duplicate/missing suggestion: %v", items)
	}
}
