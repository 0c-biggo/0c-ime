//go:build nativecheck && !nativegolden

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
)

func spatialSession(r *replay, o session.SpatialOptions, toneless, before bool) *touchReplay {
	flags := 0
	if toneless {
		flags = 4 | 1<<27
	}
	r.add(fmt.Sprintf("s\t0,%g,%g,%g,%g,%g,%g,%g\t%d,%d", o.Weight, o.Penalty, o.MaxCost, o.Missed, o.Swap, o.Repeat, o.Rejoin, flags, btoi(before)), "0")
	s := session.New(r.m)
	s.Toneless, s.Abbreviation = toneless, toneless
	s.Spatial = o
	s.CandidateBeforeCursor = before
	s.ZhuyinErrorHint = true
	return &touchReplay{r, s}
}

func nearKey(sym, near string, cost float64) proto.Request {
	return proto.Request{Type: proto.Symbol, Symbol: sym, Near: []proto.NearKey{{Symbol: near, Cost: cost}}}
}

func (x *touchReplay) typeTouch(seq ...any) {
	for _, k := range seq {
		if keys, ok := k.(string); ok && len(keys) > 0 && keys[0] >= 128 {
			for _, r := range keys {
				x.play("=" + string(r))
			}
		} else {
			x.play(k)
		}
	}
}

func TestSpatialPack(t *testing.T) {
	r, _ := packReplay(t)
	for _, toneless := range []bool{false, true} {
		x := spatialSession(r, session.SpatialOptions{Weight: 1, Penalty: 2, Missed: 4, Swap: 3, Repeat: 6, Rejoin: 3}, toneless, false)
		menu := proto.Request{Type: proto.Candidates, Length: 1}
		cursor := proto.Request{Type: proto.Cursor, To: 1}
		for _, seq := range [][]any{
			{"ㄋㄧˇ", nearKey("ㄒ", "ㄏ", 1), "ㄠˇ", cursor, menu, "1", "commit"},
			{"ㄋㄧˇㄠˇ", cursor, menu, "2", "commit"},
			{"ㄋㄧˇㄠㄏˇ", cursor, menu, "1", "commit"},
			{"ㄏㄠ", nearKey("ˋ", "ˇ", .4), menu, "1", "commit"},
			{"ㄒㄧㄠˇㄇㄠ", nearKey("ˊ", "ˉ", 2), "commit"},
		} {
			x.typeTouch(seq...)
		}
		if toneless {
			for _, seq := range [][]any{
				{"ㄋㄏ", "preview", "'", "commit"},
				{"ㄕㄐ", "'", "commit"},
				{"ㄉㄧㄢㄏㄚㄨ", "commit"},
				{"ㄋㄧˇㄏㄏㄠˇ", "commit"},
				{nearKey("ㄖ", "ㄒ", 1), "ㄧㄤ", "commit"},
				{"ㄠㄏ", "'", "ㄨㄟ", "commit"},
			} {
				x.typeTouch(seq...)
			}
		}
		x.save()
	}
	r.run()
}

func TestSpatialNeighborsPack(t *testing.T) {
	r, _ := packReplay(t)
	seq := [][]string{
		{"ㄋㄧˇㄏㄠˇ", "ㄇㄨˊㄍㄞˋ"},
		{"ㄒㄧㄠˇㄇㄠˉ", "ㄏㄨㄚˊㄋㄡˇ"},
		{"ㄉㄧㄢˋㄏㄨㄚˋ", "ㄊㄩㄣˊㄍㄧㄛˇ"},
		{"ㄓㄨㄥˉㄨㄣˊ", "ㄗㄩㄤˋㄧㄥˇ"},
		{"ㄊㄞˊㄨㄢˉ", "ㄉㄟˋㄩㄣˇ"},
	}
	for _, toneless := range []bool{true, false} {
		x := spatialSession(r, session.SpatialOptions{Weight: 1, Penalty: 2, Missed: 4, Swap: 3, Repeat: 6, Rejoin: 3}, toneless, false)
		for _, pair := range seq {
			good, bad := []rune(pair[0]), []rune(pair[1])
			for i := range good {
				for j, r := range good {
					if j == i {
						x.play(nearKey(string(bad[j]), string(r), .7))
					} else {
						x.typeTouch(string(r))
					}
				}
				x.play(proto.Request{Type: proto.Cursor, To: 0}, proto.Request{Type: proto.Candidates, Length: 2}, proto.Request{Type: proto.Cancel})
			}
		}
	}
	r.run()
}
