package session

import (
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 自動切字（nine_segment.go）：九宮格的鍵連續按、不必按聲調鍵。

func segSession() *Session {
	lex, sys := sessiontest.NineSegment()
	s := New(personal.NewModel(lex, sys))
	s.NineSegment = true
	return s
}

// keysOf 是讀音在三星式九宮格上的鍵（nineGroups 的號碼）。
func keysOf(reading string) []int {
	var out []int
	for _, y := range zhuyin.ParseReading(reading) {
		for _, r := range string(y.Base()) {
			for k := 1; k <= 10; k++ {
				if strings.ContainsRune(nineGroups[k], r) {
					out = append(out, k)
				}
			}
		}
	}
	return out
}

// segs 是目前的切法：每個九宮格音節的鍵數（固定的加 *、按了聲調鍵的加 '）。
func segs(s *Session) string {
	var b []string
	for p := range s.syls {
		n, ok := s.nineSeg[p]
		if !ok {
			b = append(b, "-")
			continue
		}
		t := fmt.Sprint(len(n.keys))
		if n.anchor >= 0 {
			t += "'"
		}
		if n.fixed != "" {
			t += "*"
		}
		b = append(b, t)
	}
	return strings.Join(b, " ")
}

// 被換掉的詞記成拒絕（學習用），位置要跟字數一致：學習照 Syls[Start:End] 取讀音。選字或 fix 沒改音節數時照常記；
// 改了音節數（ㄒㄧㄢ 的「先」換成兩個音節的「西安」）時，「先」在新的切法裡沒有一個音節對得上，不記。
func TestNineSegmentSelectKeepsRejected(t *testing.T) {
	pick := func(word string) []personal.RejectedSeg {
		s := segSession()
		press(s, keysOf("ㄒㄧㄢ ㄋㄧ")...)
		snap := s.Handle(proto.Request{Type: proto.Cursor, To: 0})
		snap = s.Handle(proto.Request{Type: proto.Candidates, Length: 1})
		for _, it := range snap.Candidates.Items {
			if it.Text == word {
				s.Handle(proto.Request{Type: proto.Select, Index: it.ID})
				return s.rejected
			}
		}
		t.Fatalf("no candidate %s", word)
		return nil
	}
	if got := pick("鮮"); !reflect.DeepEqual(got, []personal.RejectedSeg{{Word: "先", Start: 0, End: 1}}) {
		t.Fatalf("same cut: %+v", got)
	}
	if got := pick("西安"); len(got) != 0 {
		t.Fatalf("new cut: %+v", got)
	}
	s := segSession()
	press(s, keysOf("ㄒㄧㄢ")...)
	s.Handle(proto.Request{Type: proto.Fix, To: 0, Length: 1, Word: "西安"})
	if len(s.rejected) != 0 {
		t.Fatalf("fix: %+v", s.rejected)
	}
}

// reshown：選字改了音節數之後，畫面上的路徑換到新的位置時每一段的字數都等於它佔的音節數、首尾相接（selection
// stability 才用得上）。
func TestNineSegmentReshown(t *testing.T) {
	path := []decode.Seg{{Word: "你", Start: 0, End: 1}, {Word: "先生", Start: 1, End: 3}, {Word: "好", Start: 3, End: 4}}
	// 第 1 個音節（「先」）換成兩個音節的「西安」。
	got, rejected := reshown(path, 1, 1, 2, "西安")
	want := []decode.Seg{{Word: "你", Start: 0, End: 1}, {Word: "西安", Start: 1, End: 3}, {Word: "生", Start: 3, End: 4, Partial: true}, {Word: "好", Start: 4, End: 5}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("path %+v", got)
	}
	if len(rejected) != 0 {
		t.Fatalf("rejected %+v", rejected) // 「先生」換過去佔三個音節，兩個字：不記
	}
	// 音節數沒變時照常記。
	if _, rejected = reshown(path, 1, 1, 1, "仙"); !reflect.DeepEqual(rejected, []personal.RejectedSeg{{Word: "先生", Start: 1, End: 3}}) {
		t.Fatalf("same count: %+v", rejected)
	}
}

// 解不出路徑時的退路（localCuts）：run 中間只能當開頭拼法的音節（長按的 ㄈ 加上 ㄍㄐㄞㄧ 鍵，只有 ㄈㄧㄠ 的開頭）
// 在按鍵圖上沒有讀音，要切開；之前照尾端算，當成有讀音整個留著，之後每一鍵都解不出、一直走退路。
// run 最後、沒按聲調鍵的同一個音節是還沒打完的尾端，留著。
func TestNineSegmentLocalCutsSplitsPrefixOnly(t *testing.T) {
	s := segSession()
	press(s, keysOf("ㄋㄧ ㄏㄠ")...)
	ni := slices.Clone(s.nineSeg[0].keys)
	prefix := nineSyl{keys: []string{"ㄈ", nineGroups[keysOf("ㄧ")[0]]}, anchor: -1}
	s.replaceRun(0, len(s.syls), []nineSyl{prefix, {keys: ni, anchor: -1}})
	s.syncNine()
	if got := s.localCuts(0, len(s.syls), -1); !slices.Equal(got, []int{1, 2, 4}) {
		t.Fatalf("mid-run prefix: cuts %v", got)
	}
	s.replaceRun(0, len(s.syls), []nineSyl{{keys: ni, anchor: -1}, prefix})
	s.syncNine()
	if got := s.localCuts(0, len(s.syls), -1); !slices.Equal(got, []int{2, 4}) {
		t.Fatalf("tail prefix: cuts %v", got)
	}
}

// 存檔還原：放不進的 fix 把鍵、錨點與固定的狀態整個還原。
func TestNineSegmentRestoreKeepsKeys(t *testing.T) {
	s := segSession()
	press(s, 7, 2, 0, 8, 8)
	before := segState(s)
	s.Handle(proto.Request{Type: proto.Fix, To: 0, Length: 2, Word: "西安"})
	if after := segState(s); !reflect.DeepEqual(before, after) {
		t.Fatalf("before %v after %v", before, after)
	}
	saved := s.saveSyllables()
	s.Handle(proto.Request{Type: proto.Backspace})
	s.restoreSyllables(saved)
	if after := segState(s); !reflect.DeepEqual(before, after) {
		t.Fatalf("restore: before %v after %v", before, after)
	}
}

func segState(s *Session) []string {
	var out []string
	for p := range s.syls {
		n := s.nineSeg[p]
		out = append(out, fmt.Sprintf("%s/%v/%d/%s", s.syls[p], n.keys, n.anchor, n.fixed))
	}
	return out
}

// 重播決定性：同一串請求從空組字重播，每一步的快照（切法、固定、左欄）逐一相同。
func TestNineSegmentReplayIsDeterministic(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for round := range 30 {
		var reqs []proto.Request
		for range 20 {
			switch rng.Intn(10) {
			case 0:
				reqs = append(reqs, proto.Request{Type: proto.Symbol, Group: nineTone})
			case 1:
				reqs = append(reqs, proto.Request{Type: proto.Backspace})
			case 2:
				reqs = append(reqs, proto.Request{Type: proto.NineReading, To: rng.Intn(3), Word: []string{"ㄒㄧ", "ㄋㄧ", "ㄏㄠ", "ㄢ"}[rng.Intn(4)], Length: rng.Intn(3)})
			case 3:
				reqs = append(reqs, proto.Request{Type: proto.Fix, To: 0, Length: 1 + rng.Intn(2), Word: []string{"西安", "你好", "先"}[rng.Intn(3)]})
			default:
				reqs = append(reqs, proto.Request{Type: proto.Symbol, Group: nineGroups[[]int{7, 2, 8, 3, 9, 10, 6}[rng.Intn(7)]]})
			}
		}
		// 第二次每個請求前清掉逐鍵增量的狀態：結果也不能跟快取有關。
		run := func(fresh bool) []string {
			s := segSession()
			var out []string
			for i, r := range reqs {
				if fresh {
					s.nineSearch, s.sylSearch = nil, nil
				}
				if i%5 == 4 {
					// 照快照點左欄或選字，跟外殼一樣
					if r := s.View().NineReadings; r != nil && len(r.Readings) > 1 {
						k := i % len(r.Readings)
						length := 0
						if r.Keys != nil {
							length = r.Keys[k]
						}
						s.Handle(proto.Request{Type: proto.NineReading, To: r.At, Word: r.Readings[k], Length: length})
					}
				}
				snap := s.Handle(r)
				out = append(out, fmt.Sprintf("%q %v %+v %+v %s", snap.Text(), snap.Notices, snap.NineReadings, snap.NineSegments, segs(s)))
			}
			return out
		}
		a, b := run(false), run(true)
		if !slices.Equal(a, b) {
			t.Fatalf("round %d differs:\n%v\n%v", round, a, b)
		}
	}
}
