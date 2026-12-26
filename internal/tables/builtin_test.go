package tables

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/binfmt"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func TestBuiltinEmptySlot(t *testing.T) {
	b := Builtin{Kind: "array", SelectionKeys: "1234567890", Behavior: Behavior{Space: "page", Quick: "!"},
		Rows: [][2]string{{"!a", "一"}, {"!a", "□"}, {"!a", "□"}, {"!a", "到"}, {"w3", "◎"}, {"w3", "□"}, {"w3", "■"}}}
	data, err := b.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	r := binfmt.NewReader(data, "ZCTABLE\x00", 1)
	r.View(1)
	lex, err := lexicon.Decode(r.View(1))
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"!a", "w3"} {
		for _, e := range lex.Exact([]zhuyin.Syllable{zhuyin.Syllable(code[:1]), zhuyin.Syllable(code[1:])}) {
			got[code+e.Surface] = e.PRW
		}
	}
	want := map[string]float64{"!a一": 1, "!a到": 0.25, "w3◎": 1, "w3□": 0.5, "w3■": 1.0 / 3}
	if len(got) != len(want) {
		t.Errorf("內容 %v", got)
	}
	for k, v := range want {
		if d := got[k] - v; d > 1e-6 || d < -1e-6 {
			t.Errorf("%s 是 %v，應為 %v", k, got[k], v)
		}
	}
	b.Rows = append(b.Rows, [2]string{"w3", "□"})
	if _, err := b.Encode(); err == nil {
		t.Error("不是簡碼的 □ 重複了卻收下")
	}
}
