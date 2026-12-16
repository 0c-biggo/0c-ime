//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func candidateLabel(t *testing.T, snapshot proto.Snapshot, word string) string {
	t.Helper()
	if snapshot.Candidates != nil {
		for _, item := range snapshot.Candidates.Items {
			if item.Text == word {
				return item.Label
			}
		}
	}
	t.Fatalf("candidate %q missing: %+v", word, snapshot.Candidates)
	return ""
}

func TestCandidateLabelsDoNotFollowRankOrHighlight(t *testing.T) {
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		sys.SetUni("景", 1e-7)
		sys.SetUni("井", 2e-8)
		return lex, sys
	}, 0)
	s.reading("ㄐㄧㄥˇ")
	snapshot := s.key(proto.KeyDown)
	if snapshot.Candidates.Items[0].Text != "景" {
		t.Fatal("fixture must put the rare word first")
	}
	items := snapshot.Candidates.Items
	for _, item := range items[:len(items)-1] {
		if item.Label != "" {
			t.Fatalf("rare first candidate mislabeled: %+v", item)
		}
	}
	if raw := items[len(items)-1]; raw.Text != "ㄐㄧㄥˇ" || raw.Label != proto.CandidateReading {
		t.Fatalf("raw Zhuyin must be labelled only as the reading: %+v", raw)
	}
	s = newSession(t)
	s.reading("ㄐㄧㄥˇ")
	before := s.key(proto.KeyDown).Candidates.Items
	after := s.key(proto.KeyDown).Candidates.Items
	if !slices.Equal(before, after) || after[0].Label != proto.CandidateCommon {
		t.Fatal("moving the highlight must preserve labels and candidate IDs/order")
	}
	if after[len(after)-1].Label != proto.CandidateReading {
		t.Fatal("raw Zhuyin must not receive a usage label")
	}
}

func TestRelatedLabelsUseAdjacentContext(t *testing.T) {
	related := func(t *testing.T, side string) *sessionBox {
		t.Helper()
		return openBox(t, func() (*lexicon.Mem, *lm.Mem) {
			lex, sys := sessiontest.Basic()
			if side == "left" {
				sys.SetBi("我", "井", .1)
			} else {
				sys.SetBi("井", "我", .1)
			}
			return lex, sys
		}, 0)
	}
	for _, side := range []string{"left", "right"} {
		t.Run(side, func(t *testing.T) {
			s := related(t, side)
			if side == "left" {
				s.reading("ㄨㄛˇ")
				s.reading("ㄐㄧㄥˇ")
			} else {
				s.reading("ㄐㄧㄥˇ")
				s.reading("ㄨㄛˇ")
				s.send(proto.Request{Type: proto.Cursor, To: 0})
			}
			snapshot := s.send(proto.Request{Type: proto.Candidates, Length: 1})
			if got := candidateLabel(t, snapshot, "井"); got != proto.CandidateRelated {
				t.Fatalf("adjacent %s context not reflected: %q", side, got)
			}
		})
	}
	s := related(t, "left")
	s.reading("ㄨㄛˇ")
	s.key("<")
	s.reading("ㄐㄧㄥˇ")
	if got := candidateLabel(t, s.key(proto.KeyDown), "井"); got == proto.CandidateRelated {
		t.Fatal("related label crossed a punctuation boundary")
	}
}

// #361：單字清單結尾照字面的讀音（原樣注音；拼音排列是拼音）標 proto.CandidateReading，只標那一項；
// 混合清單（#161）接在後面的單字也一樣在結尾。私密請求重算標示後還在。
func TestRawReadingIsLabelled(t *testing.T) {
	check := func(name string, snap proto.Snapshot, raw string) {
		t.Helper()
		items := snap.Candidates.Items
		for i, item := range items {
			last := i == len(items)-1
			if last && (item.Text != raw || item.Label != proto.CandidateReading) || !last && item.Label == proto.CandidateReading {
				t.Errorf("%s: item %d %+v (raw %q)", name, i, item, raw)
			}
		}
	}
	for _, private := range []bool{false, true} {
		s := newSession(t)
		s.reading("ㄐㄧㄥˇ")
		s.send(proto.Request{Type: proto.Cursor, To: 0, Private: private})
		check("zhuyin", s.send(proto.Request{Type: proto.Candidates, Length: 1, Private: private}), "ㄐㄧㄥˇ")

		s = openBox(t, sessiontest.Toneless, 3<<6) // 拼音排列
		s.typeKeys("ni3hao3")
		s.send(proto.Request{Type: proto.Cursor, To: 0, Private: private})
		snap := s.send(proto.Request{Type: proto.Candidates, Length: 2, Private: private})
		if navSplit(s.last) == 0 {
			t.Fatalf("fixture must open words and singles in one list: %+v", snap.Candidates)
		}
		check("pinyin words and singles", snap, "ni3")
	}
	s := newSession(t) // 多字的詞清單沒有原樣注音
	s.reading("ㄈㄥ")
	s.reading("ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.send(proto.Request{Type: proto.Candidates, Length: 2})
	for i, item := range snap.Candidates.Items {
		if item.Label == proto.CandidateReading && (navSplit(s.last) == 0 || i != len(snap.Candidates.Items)-1) {
			t.Errorf("only the singles' raw reading is labelled: %+v", snap.Candidates.Items)
		}
	}
}
