package lexicon

import (
	"reflect"
	"sort"
	"testing"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// EachSurface：每個詞面一次，帶它全部的讀音；Compact 與 Mem 分出來的組相同（#374 的字頻用）。
func TestEachSurfaceGroupsEveryReadingOfASurface(t *testing.T) {
	var entries []Entry
	for _, e := range []struct{ w, r string }{
		{"東西", "ㄉㄨㄥ ㄒㄧ˙"}, {"薩", "ㄙㄚˋ"}, {"東西", "ㄉㄨㄥ ㄒㄧ"}, {"披薩", "ㄆㄧ ㄙㄚˋ"}, {"撒", "ㄙㄚˇ"}, {"撒", "ㄙㄚ"},
		{"著", "ㄓㄜ˙"}, {"著", "ㄓㄠˊ"}, {"著", "ㄓㄨˋ"},
	} {
		entries = append(entries, Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
	}
	mem := NewMem()
	for _, e := range entries {
		mem.Add(e)
	}
	compact, err := Build(entries)
	if err != nil {
		t.Fatal(err)
	}
	groups := func(src BySurface) map[string][]string {
		out := map[string][]string{}
		src.EachSurface(func(surface string, es []Entry) {
			if _, dup := out[surface]; dup {
				t.Errorf("%s 走了兩次", surface)
			}
			for _, e := range es {
				if e.Surface != surface {
					t.Errorf("%s 的組裡有 %s", surface, e.Surface)
				}
				out[surface] = append(out[surface], zhuyin.Key(e.Reading))
			}
			sort.Strings(out[surface])
		})
		return out
	}
	got, want := groups(compact), groups(mem)
	if len(want) != 5 || len(want["著"]) != 3 || len(want["東西"]) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("Compact 分成 %v，Mem 分成 %v", got, want)
	}
}
