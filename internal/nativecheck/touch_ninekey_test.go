//go:build nativecheck || nativegolden

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func probePress(s *touchProbe, keys ...int) proto.Snapshot {
	s.Helper()
	for _, k := range keys {
		s.send(proto.Request{Type: proto.Symbol, Group: groups[k]})
	}
	return s.last
}

func TestNineKeyReadingFollowsContext(t *testing.T) {
	// 同一串鍵 7 2：接 8 8（ㄏㄠ）是你好，接 10 6（ㄈㄣ）是米粉。
	s := openProbe(t, sessiontest.Nine, "s\t0\t0")
	if got := probePress(s, 7, 2, 0, 8, 8, 0).Text(); got != "你好" {
		t.Fatalf("你好: %q", got)
	}
	s = openProbe(t, sessiontest.Nine, "s\t0\t0")
	snap := probePress(s, 7, 2, 0, 10, 6, 0)
	if snap.Text() != "米粉" {
		t.Fatalf("米粉: %q", snap.Text())
	}
	// 挑中的讀音寫回組字：第一個音節現在是 ㄇㄧ（仍是沒打聲調），學習用的讀音是詞庫的 ㄇㄧˇ ㄈㄣˇ。
	if len(s.Syls) != 2 || s.Syls[0] != "ㄇㄧ?" {
		t.Fatalf("syls %v", s.Syls)
	}
	if r := s.Cells[0].Nine; !slices.Contains(r, "ㄇㄧ") {
		t.Fatalf("readings %v", r)
	}
	if got := []string{s.Cells[0].Resolved, s.Cells[1].Resolved}; !slices.Equal(got, []string{"ㄇㄧˇ", "ㄈㄣˇ"}) {
		t.Fatalf("resolved %v", got)
	}
	if r := snap.NineReadings; r == nil || r.At != 1 || r.Readings[r.Current] != "ㄈㄣ" {
		t.Fatalf("last syllable %+v", r)
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "米粉" {
		t.Fatalf("commit %q", got)
	}
}

func TestNineKeyReadingsAreCapped(t *testing.T) {
	s := openProbe(t, sessiontest.Nine, "s\t0\t0")
	const maxNineReadings = 12
	const initial = "ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄓㄔㄕㄖㄗㄘㄙ"
	const final = "ㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥ"
	spellings := 0
	for _, a := range initial {
		for _, b := range final {
			if zhuyin.Syllable(string(a) + string(b)).Legal() {
				spellings++
			}
		}
	}
	if spellings <= maxNineReadings {
		t.Fatalf("only %d spellings", spellings)
	}
	s.send(proto.Request{Type: proto.Symbol, Group: initial})
	s.send(proto.Request{Type: proto.Symbol, Group: final})
	s.send(proto.Request{Type: proto.Symbol, Group: groups[0]})
	if len(s.Cells) != 1 {
		t.Fatalf("cells: %+v", s.Cells)
	}
	if len(s.Cells[0].Nine) != maxNineReadings {
		t.Fatalf("kept %d readings", len(s.Cells[0].Nine))
	}
	if row := s.rows(0, 0)[0]; row.Count != 5*maxNineReadings {
		t.Fatalf("lattice row %d", row.Count)
	}
}

func TestNineKeyIgnoresNear(t *testing.T) {
	s := openTouchProbe(t, sessiontest.Nine, 0, false, touchOptions{Weight: 1})
	near := []proto.NearKey{{Symbol: "ㄏ", Cost: 1}}
	s.send(proto.Request{Type: proto.Symbol, Group: groups[7], Near: near})
	s.send(proto.Request{Type: proto.Symbol, Group: groups[2], Near: near})
	snap := s.send(proto.Request{Type: proto.Symbol, Group: groups[0]})
	if snap.Text() != "你" || len(s.Cells) != 1 || s.Cells[0].Near || s.PendingNear {
		t.Fatalf("near used: %q spatial=%v", snap.Text(), s.Cells)
	}
}

func TestNineKeyPreviewPending(t *testing.T) {
	s := openProbe(t, sessiontest.Nine, "s\t0\t0")
	probePress(s, 7, 2)
	c := strings.Split(s.query("preview\t\t"), "\t")
	if len(c) < 2 || !strings.HasSuffix(c[1], ",你") {
		t.Fatalf("preview %+v", c)
	}
	s.readState("state\t")
	if !s.NinePending || len(s.Syls) != 0 {
		t.Fatal("preview changed the session")
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "你" {
		t.Fatalf("enter finishes the keys untoned: %q", got)
	}
}

// 組字條要畫九宮格音節目前的讀音：ReadingAt 是解碼挑中的那個，跟快照 nine_readings 的 current 一致，
// 固定別的讀音之後跟著變；範圍外是空字串。
func TestNineKeyReadingAt(t *testing.T) {
	s := openProbe(t, sessiontest.Nine, "s\t0\t0")
	snap := probePress(s, 7, 2, 0, 8, 8, 0) // ㄋㄧ ㄏㄠ：你好
	if snap.Text() != "你好" {
		t.Fatalf("got %q", snap.Text())
	}
	if got := []string{s.Cells[0].Reading, s.Cells[1].Reading}; !slices.Equal(got, []string{"ㄋㄧ", "ㄏㄠ"}) {
		t.Fatalf("readings %v", got)
	}
	r := snap.NineReadings
	if r == nil || r.Readings[r.Current] != s.Cells[1].Reading {
		t.Fatalf("nine readings %+v, reading %q", r, s.Cells[1].Reading)
	}
	snap = s.send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄇㄧ"})
	if s.Cells[0].Reading != "ㄇㄧ" || !strings.HasPrefix(snap.Text(), "米") {
		t.Fatalf("after pinning ㄇㄧ: %q %q", s.Cells[0].Reading, snap.Text())
	}
	// 兩端範圍外的讀音由 touch_state 在每次讀取時一併檢查。
	// 一般注音鍵打的音節也照畫面寫法：打了聲調的帶聲調。
	s = openProbe(t, sessiontest.Nine, "s\t0\t0")
	for _, k := range "ㄋㄧˇ" {
		s.send(proto.Request{Type: proto.Symbol, Symbol: string(k)})
	}
	if s.Cells[0].Reading != "ㄋㄧˇ" {
		t.Fatalf("typed reading %q", s.Cells[0].Reading)
	}
}

// 統計首選「你好」走 ㄋㄧ。神經評分器即使偏好「米」也不能改掉九宮格的拼法。
func TestNineKeyScorerKeepsStatisticalSpelling(t *testing.T) {
	s := openProbe(t, sessiontest.Nine, "s-nine-rank\t0\t0")
	probePress(s, 7, 2, 0, 8, 8, 0)
	got := s.send(proto.Request{Type: proto.Commit}).Commit
	report := s.query("nine_rank\t\t")
	if got != "你好" || report != "1,1" {
		t.Fatalf("commit %q, scored 米 / received untoned ㄋㄧ ㄏㄠ: %s", got, report)
	}
}
