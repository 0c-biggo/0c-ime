//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
	"github.com/0c-biggo/0c-ime/internal/simplified"
)

type documentReplay struct {
	*replay
	s *session.Session
}

func (r *replay) document(flags int, off bool) *documentReplay {
	s := session.New(r.m)
	s.ZhuyinErrorHint, s.CapsLockEnglish = true, true
	s.Toneless = flags&4 != 0
	s.Abbreviation = flags&(1<<27) != 0
	s.DocumentContextOff = off
	if r.documentWeight != nil {
		s.Opt.DocumentContextWeight = *r.documentWeight
	}
	if flags&simplifiedFlag != 0 {
		var err error
		s.Simplified, err = simplified.TW2S()
		if err != nil {
			r.t.Fatal(err)
		}
	}
	cmd := "s"
	if off {
		cmd = "s-off"
	}
	r.add(fmt.Sprintf("%s\t0\t%d", cmd, flags), "0")
	return &documentReplay{r, s}
}

func (x *documentReplay) step(q proto.Request) proto.Snapshot {
	actions := map[string]int{proto.Key: 0, proto.Cancel: 2, proto.Commit: 3, proto.Toggle: 4, proto.Mode: 5, proto.CapsLock: 6, proto.Pause: 7, proto.UndoLearn: 8, proto.Select: 9, proto.Cursor: 10, proto.Candidates: 11, proto.Close: 14, proto.Symbol: 16, proto.Context: 20, proto.Predict: 21}
	action, ok := actions[q.Type]
	if !ok {
		x.t.Fatal(q)
	}
	v := x.s.Handle(q)
	cmd, w := x.snapshot(x.s, v)
	if q.DigitBefore != nil {
		cmd += fmt.Sprintf("digit%d", btoi(*q.DigitBefore))
	}
	prefix := fmt.Sprintf("%d,%d", v.Revision, v.ContextID)
	for _, n := range v.Notices {
		prefix += "," + n
	}
	index := q.Index
	if q.Type == proto.Cursor {
		index = q.To
	}
	if q.Type == proto.Candidates {
		index = q.Length
	}
	x.add(fmt.Sprintf("%sdoc\t%d,%d,%d,%d,%d,%d\t%s", cmd, action, btoi(q.On), btoi(q.Private), index, btoi(q.ContextEnabled), q.ContextID, q.Key+q.Symbol), prefix+"\t"+w)
	return v
}

func (x *documentReplay) offer(y string) uint64 {
	for _, c := range y {
		x.step(proto.Request{Type: proto.Symbol, Symbol: string(c)})
	}
	return x.step(proto.Request{Type: proto.Commit}).ContextID
}

func (x *documentReplay) confirm(id uint64) {
	x.step(proto.Request{Type: proto.Context, On: true, ContextID: id})
}

func TestPredictPack(t *testing.T) {
	r, _ := packReplay(t)
	x := r.document(0, false)
	x.step(proto.Request{Type: proto.Context, ContextEnabled: true})
	for _, y := range []string{"ㄨㄛˇ", "ㄉㄜ˙", "ㄋㄧˇㄏㄠˇ", "ㄊㄞˊㄨㄢˉ", "ㄒㄧㄝˋㄒㄧㄝ˙"} {
		x.confirm(x.offer(y))
		x.step(proto.Request{Type: proto.Predict})
		x.step(proto.Request{Type: proto.Select, Index: 0})
	}
	x.save()
	x.run()
}

func (x *documentReplay) typeKeys(keys string) proto.Snapshot {
	var v proto.Snapshot
	for _, c := range keys {
		v = x.step(proto.Request{Type: proto.Key, Key: string(c)})
	}
	return v
}
