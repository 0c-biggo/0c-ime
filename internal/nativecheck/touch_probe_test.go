//go:build nativecheck || nativegolden

package nativecheck

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

type touchOptions struct {
	Weight, Penalty, MaxCost, Missed, Swap, Repeat, Rejoin float64
}
type probeSegment struct {
	Start, End int
	Word       string
	Partial    bool
}
type probeCell struct {
	Reading, Resolved, Fixed, Matched string
	Typed, Nine                       []string
	Untoned, Abbreviated, Near        bool
	Span, Rejected                    int
	Reject                            uint64
}
type probeState struct {
	Snapshot                 proto.Snapshot
	Cells                    []probeCell
	Path                     []probeSegment
	Pending                  string
	PendingNear, NinePending bool
}
type probeRow struct {
	Count     int
	Corrected []string
}
type touchProbe struct {
	*testing.T
	in  io.WriteCloser
	out *bufio.Scanner
	probeState
	Syls []string
	last proto.Snapshot
}

func openTouchProbe(t *testing.T, words func() (*lexicon.Mem, *lm.Mem), flags int, before bool, opt touchOptions) *touchProbe {
	t.Helper()
	setup := fmt.Sprintf("s\t0,%g,%g,%g,%g,%g,%g,%g\t%d,%d", opt.Weight, opt.Penalty, opt.MaxCost, opt.Missed, opt.Swap, opt.Repeat, opt.Rejoin, flags, btoi(before))
	return openProbe(t, words, setup)
}

// 每個輸入框使用自己的 C 解碼程序，從同一套測試詞頻建立精簡詞庫。
// 在程序結束前讀完每個請求的回覆，才能按照候選項目或讀音繼續操作。
func openProbe(t *testing.T, words func() (*lexicon.Mem, *lm.Mem), setup string) *touchProbe {
	t.Helper()
	lex, sys := words()
	var entries []lexicon.Entry
	lex.All(func(e lexicon.Entry) { entries = append(entries, e) })
	data, _ := engineTestPack(t, entries, sys)
	return openDataProbe(t, data, setup)
}

func openDataProbe(t *testing.T, data, setup string) *touchProbe {
	t.Helper()
	cmd := driver(t, "decode", "--data", data)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("decode: %v\n%s", err, stderr.String())
		}
	})
	p := &touchProbe{T: t, in: in, out: bufio.NewScanner(out)}
	p.out.Buffer(nil, 16<<20)
	// decode 啟動時先輸出詞庫大小。interactive 只開啟逐行刷新。
	if header := p.query("interactive\t\t"); strings.HasPrefix(header, "invalid") {
		t.Fatal(header)
	}
	if reply := p.query(setup); reply != "0" {
		t.Fatalf("setup %q: %s", setup, reply)
	}
	return p
}

func (s *touchProbe) query(line string) string {
	s.Helper()
	if _, err := fmt.Fprintln(s.in, line); err != nil {
		s.Fatal(err)
	}
	if !s.out.Scan() {
		s.Fatalf("decode %q: missing reply (%v)", line, s.out.Err())
	}
	return s.out.Text()
}

func (s *touchProbe) readState(op string) {
	s.Helper()
	var state probeState
	if err := json.Unmarshal([]byte(s.query("touch_probe\t"+op)), &state); err != nil {
		s.Fatal(err)
	}
	s.probeState = state
	s.Syls = nil
	for _, c := range s.Cells {
		y := zhuyin.Syllable(c.Reading)
		if c.Abbreviated {
			tone := 0
			if !c.Untoned {
				tone = y.ToneOf()
			}
			y = zhuyin.Abbreviate(y.Base(), tone)
		} else if c.Untoned {
			y = zhuyin.Untone(y)
		}
		s.Syls = append(s.Syls, string(y))
	}
}

func (s *touchProbe) send(req proto.Request) proto.Snapshot {
	s.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		s.Fatal(err)
	}
	s.readState("send\t" + string(data))
	s.last = s.Snapshot
	return s.last
}
func (s *touchProbe) key(k string) proto.Snapshot {
	s.Helper()
	return s.send(proto.Request{Type: proto.Key, Key: k})
}
func (s *touchProbe) typeKeys(keys string) proto.Snapshot {
	s.Helper()
	for _, k := range keys {
		s.key(string(k))
	}
	return s.last
}
func (s *touchProbe) rows(lo, hi int) []probeRow {
	s.Helper()
	var reply struct{ Rows []probeRow }
	if err := json.Unmarshal([]byte(s.query(fmt.Sprintf("touch_probe\trows\t%d,%d", lo, hi))), &reply); err != nil {
		s.Fatal(err)
	}
	if len(reply.Rows) != len(s.Cells) {
		s.Fatalf("rows %v, cells %v", reply.Rows, s.Cells)
	}
	return reply.Rows
}
func (s *touchProbe) merged() int {
	n := 0
	for _, c := range s.Cells {
		if len(c.Typed) > 1 {
			n++
		}
	}
	return n
}

func (s *touchProbe) fixture(name, arg string) {
	s.Helper()
	if result := s.query("touch_probe\t" + name + "\t" + arg); result != "0" {
		s.Fatalf("%s %q: %s", name, arg, result)
	}
}

type probeStore struct {
	Format      int
	Total       float64
	Bi          map[string]float64
	English     map[string]json.RawMessage
	EmojiRecent []string
	PaletteTab  string
}

func (s *touchProbe) store() probeStore {
	s.Helper()
	var store probeStore
	if err := json.Unmarshal([]byte(s.query("w\t\t")), &store); err != nil {
		s.Fatal(err)
	}
	return store
}
