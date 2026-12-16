//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 比較有無宣告九宮格跨拼法評分時，真正送進模型的封包是否逐位元組相同。
func TestNineSpellingTextLeavesOtherRequestsAlone(t *testing.T) {
	runs := []struct {
		name  string
		words sessionWords
		flags int
		typ   func(*sessionBox) proto.Snapshot
	}{
		{"toned", sessiontest.Basic, 0, func(s *sessionBox) proto.Snapshot { return s.reading("ㄨㄛˇ ㄒㄧㄤˇ ㄐㄧㄥˇ") }},
		{"single-with-context", sessiontest.Basic, 0, func(s *sessionBox) proto.Snapshot {
			s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
			confirmedRank(t, s, "ㄨㄛˇ")
			return s.reading("ㄐㄧㄥˇ")
		}},
		{"single-without-context", sessiontest.Basic, 0, func(s *sessionBox) proto.Snapshot { return s.reading("ㄐㄧㄥˇ") }},
		{"toneless", sessiontest.Toneless, ipcToneOptional, func(s *sessionBox) proto.Snapshot { return s.bare("ㄏㄨㄟㄧ ㄒㄧㄢㄗㄞ") }},
		{"abbreviation", sessiontest.Toneless, ipcToneOptional | ipcAbbreviation, func(s *sessionBox) proto.Snapshot { return s.bare("ㄏㄨㄟㄧ") }},
		{"nine-then-literal", sessiontest.Toneless, ipcToneOptional, func(s *sessionBox) proto.Snapshot {
			press(s, 7, 2, 0, 8, 8, 0)
			toggle(s)
			s.key("1")
			toggle(s)
			return s.bare("ㄏㄨㄟㄧ")
		}},
	}
	for _, r := range runs {
		var want []string
		var wantText, wantCommit string
		for _, declared := range []bool{false, true} {
			s := modelBox(t, r.words, r.flags, rankModel{TextMode: true, TextWeight: 2, AnyLength: declared, Bonus: map[string]float64{"井": 1}})
			text := r.typ(s).Text()
			commit := s.send(proto.Request{Type: proto.Commit}).Commit
			var log []string
			for _, req := range rankPackets(s) {
				if r.name == "nine-then-literal" {
					// 九宮格那段的請求會變，只比英數後面一般注音那段。
					if !slices.Equal(req.bases, []string{"ㄏㄨㄟ", "ㄧ"}) {
						continue
					}
					text, commit = "", ""
				}
				log = append(log, req.raw)
			}
			if !declared {
				want, wantText, wantCommit = log, text, commit
				if len(want) == 0 && r.name != "single-without-context" {
					t.Fatalf("%s：沒有評分", r.name)
				}
				continue
			}
			if !slices.Equal(log, want) || text != wantText || commit != wantCommit {
				t.Fatalf("%s：請求或組字改變 %q %q %d 筆，原為 %q %q %d 筆", r.name, text, commit, len(log), wantText, wantCommit, len(want))
			}
		}
	}
}

func nineModel(t *testing.T, segment, declared bool) *sessionBox {
	t.Helper()
	var flags int
	if segment {
		flags = ipcNineSegment
	}
	return modelBox(t, sessiontest.Nine, flags, rankModel{AnyLength: declared, Bonus: map[string]float64{"米": 200}})
}

// Go 的原始 JSON 對照另保留。這裡核對封包的候選、聲調及統計首選的拼法。
func TestNineSpellingTextOffUsesStatisticalReading(t *testing.T) {
	s := nineModel(t, false, false)
	press(s, 7, 2, 0, 8, 8, 0)
	got := s.send(proto.Request{Type: proto.Commit}).Commit
	r := lastRank(s)
	if got != "你好" || !slices.Equal(r.bases, []string{"ㄋㄧ", "ㄏㄠ"}) || !slices.Equal(r.tones, []int{0, 0}) || !slices.Contains(r.texts, "米好") {
		t.Fatalf("送出 %q，基底 %q 聲調 %v 候選 %q", got, r.bases, r.tones, r.texts)
	}
}

// 文字評分封包只有前文與候選，不帶音節節點。選到「米好」代表能跨拼法。
func TestNineSpellingTextPicksAnotherSpelling(t *testing.T) {
	for _, segment := range []bool{false, true} {
		s := nineModel(t, segment, true)
		if segment {
			press(s, 7, 2, 8, 8)
		} else {
			press(s, 7, 2, 0, 8, 8, 0)
		}
		got := s.send(proto.Request{Type: proto.Commit}).Commit
		r := lastRank(s)
		if got != "米好" || len(r.bases) != 0 || r.context != "" || !slices.Contains(r.texts, "你好") || !slices.Contains(r.texts, "米好") {
			t.Fatalf("自動切字 %v：送出 %q，基底 %q 前文 %q 候選 %q", segment, got, r.bases, r.context, r.texts)
		}
	}
}

func TestNineSpellingTextNeedsAChoice(t *testing.T) {
	s := nineModel(t, false, true)
	press(s, 7, 2, 0, 8, 8, 0)
	s.send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄋㄧ"})
	s.send(proto.Request{Type: proto.NineReading, To: 1, Word: "ㄏㄠ"})
	// 固定讀音本身不送模型。加上再刪掉標點，讓相同段落重新評分。
	before := len(rankPackets(s))
	s.key("<")
	s.key(proto.KeyBackspace)
	got := s.send(proto.Request{Type: proto.Commit}).Commit
	after := rankPackets(s)[before:]
	if got != "你好" || len(after) == 0 {
		t.Fatalf("固定拼法後送出 %q，評分 %d 次", got, len(after))
	}
	for _, r := range after {
		if !slices.Equal(r.bases, []string{"ㄋㄧ", "ㄏㄠ"}) {
			t.Fatalf("固定拼法後基底 %q 候選 %q", r.bases, r.texts)
		}
	}
}
