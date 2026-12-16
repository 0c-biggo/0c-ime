//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
)

type touchReplay struct {
	*replay
	s *session.Session
}

func touch(r *replay) *touchReplay {
	r.add("s\t0\t0", "0")
	s := session.New(r.m)
	s.ZhuyinErrorHint = true
	return &touchReplay{r, s}
}

func (t *touchReplay) input(req proto.Request) {
	actions := map[string]int{proto.Key: 0, proto.Cancel: 2, proto.Commit: 3, proto.Toggle: 4, proto.Pause: 7, proto.Select: 9, proto.Cursor: 10, proto.Candidates: 11, proto.Close: 14, proto.Symbol: 16, proto.NineReading: 17, proto.Backspace: 18, proto.Fix: 19, proto.Literal: 24, proto.Complete: 25}
	a, ok := actions[req.Type]
	if !ok {
		t.t.Fatal(req.Type)
	}
	at, key := req.To, req.Key
	switch req.Type {
	case proto.Symbol:
		key = req.Symbol + "\t" + req.Group
	case proto.NineReading, proto.Fix, proto.Literal, proto.Complete, proto.Commit:
		key = req.Word
	case proto.Candidates:
		at = req.Length
	case proto.Select:
		at = req.Index
	}
	snap := t.s.Handle(req)
	cmd, w := t.snapshot(t.s, snap)
	if t.s.Abbreviation || t.s.Spatial != (session.SpatialOptions{}) {
		for _, n := range req.Near {
			key += fmt.Sprintf("\t%s,%g", n.Symbol, n.Cost)
		}
		for i := 0; i < 16; i++ {
			typed := t.s.TypedAt(i)
			if len(typed) == 0 {
				break
			}
			w += fmt.Sprintf("\t%d=%s,%s", i, t.s.ReadingAt(i), strings.Join(typed, ","))
		}
		for _, notice := range snap.Notices {
			w += "\t" + notice
		}
		t.add(fmt.Sprintf("%stouch\t%d,%d,%d,%d,%d\t%s", cmd, a, btoi(req.On), btoi(req.Private), at, req.Length, key), w)
		return
	}
	if n := snap.NineReadings; n != nil {
		w += fmt.Sprintf("\tnine=%d,%d,%d,%s", n.At, btoi(n.Pending), n.Current, strings.Join(n.Readings, ","))
		if len(n.Keys) > 0 {
			w += fmt.Sprintf("\tkeys=%d", n.Key)
			for _, k := range n.Keys {
				w += fmt.Sprintf(",%d", k)
			}
		}
	}
	for _, g := range snap.NineSegments {
		w += fmt.Sprintf("\tseg=%d,%d,%d,%s,%d,%d,%d", g.At, g.Key, g.Keys, g.Reading, btoi(g.Anchor), btoi(g.Fixed), btoi(g.Partial))
	}
	for _, notice := range snap.Notices {
		w += "\t" + notice
	}
	for i := 0; i < 16; i++ {
		if y := t.s.ReadingAt(i); y != "" {
			w += fmt.Sprintf("\t%d=%s", i, y)
			for _, p := range t.s.NineReadingsAt(i) {
				w += "," + p
			}
		}
	}
	t.add(fmt.Sprintf("%snine\t%d,0,%d,%d,%d\t%s", cmd, a, btoi(req.Private), at, req.Length, key), w)
}

func (t *touchReplay) press(ids ...int) {
	for _, i := range ids {
		t.input(proto.Request{Type: proto.Symbol, Group: groups[i]})
	}
}
func (t *touchReplay) preview() {
	c := t.s.PreviewPending()
	w := "0"
	if c != nil {
		w = fmt.Sprint(len(c.Items))
		for _, item := range c.Items {
			w += fmt.Sprintf("\t%d,%s", item.ID, item.Text)
		}
	}
	t.add("preview\t\t", w)
}

func (t *touchReplay) play(keys ...any) {
	for _, k := range keys {
		switch x := k.(type) {
		case int:
			t.press(x)
		case proto.Request:
			t.input(x)
		case string:
			switch {
			case x == "save":
				t.save()
			case x == "preview":
				t.preview()
			case x == "back":
				t.input(proto.Request{Type: proto.Backspace})
			case x == "commit":
				t.input(proto.Request{Type: proto.Commit})
			case strings.HasPrefix(x, "="):
				t.input(proto.Request{Type: proto.Symbol, Symbol: x[1:]})
			case strings.HasPrefix(x, "+"):
				t.input(proto.Request{Type: proto.Symbol, Group: x[1:]})
			default:
				t.input(proto.Request{Type: proto.Key, Key: x})
			}
		}
	}
}

func TestNinePack(t *testing.T) {
	r, _ := packReplay(t)
	x := touch(r)
	x.play(7, 2, 0, 8, 8, 0, "commit", 7, 2, 0, 10, 6, 0, "commit", 7, 2, "preview", 0, "Down", "2", "commit")
	for i := 1; i <= 10; i++ {
		for j := 1; j <= 10; j++ {
			x.play(i, j, 0, proto.Request{Type: proto.Cancel})
			for k := 1; k <= 10; k++ {
				x.play(i, j, k, 0, proto.Request{Type: proto.Cancel})
			}
		}
	}
	x.save()
	x.run()
}

func autoNine(r *replay) *touchReplay {
	r.add("s\t0\t67108864", "0")
	s := session.New(r.m)
	s.ZhuyinErrorHint = true
	s.NineSegment = true
	return &touchReplay{r, s}
}

func TestNineSegmentPack(t *testing.T) {
	r, _ := packReplay(t)
	x := autoNine(r)
	x.play(7, 2, 8, 8, "commit", 8, 2, 3, 9, "commit", 7, 2, 10, 6, "commit")
	for _, keys := range [][]int{{7}, {8, 2, 3}, {8, 2, 3, 9}, {7, 2, 8, 8}, {7, 2, 0, 8, 8, 0}} {
		x.press(keys...)
		x.play(proto.Request{Type: proto.Cursor, To: 0}, proto.Request{Type: proto.Candidates, Length: 1}, "2", "commit")
	}
	for i := 1; i <= 10; i++ {
		for j := 1; j <= 10; j++ {
			x.play(i, j, 0, proto.Request{Type: proto.Cancel})
			for k := 1; k <= 10; k++ {
				x.play(i, j, k, proto.Request{Type: proto.Cancel})
			}
		}
	}
	x.save()
	x.run()
}
