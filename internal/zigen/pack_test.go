package zigen

import (
	"cmp"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const source = "../../data/zigen"

func TestShippedTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(source, "cangjie3.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	full, err := ReadTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	quick := QuickCodes(full)
	for _, c := range []struct {
		char        rune
		full, short string
	}{{'日', "a", "a"}, {'明', "ab", "ab"}, {'我', "hqi", "hi"}, {'倉', "oiar", "or"}, {'頡', "grmbc", "gc"}} {
		if full[c.char][0] != c.full || quick[c.char][0] != c.short {
			t.Errorf("%c：倉頡 %v 速成 %v", c.char, full[c.char], quick[c.char])
		}
	}
}

// 五代的碼只補三代沒有的，字都在三代的碼表裡。
func TestShippedFifth(t *testing.T) {
	var tables []map[rune][]string
	for _, name := range []string{"cangjie3.tsv", "cangjie5.tsv"} {
		raw, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		codes, err := ReadTable(raw)
		if err != nil {
			t.Fatal(name, err)
		}
		tables = append(tables, codes)
	}
	third, fifth := tables[0], tables[1]
	for r, codes := range fifth {
		for _, c := range codes {
			if len(third[r]) == 0 || slices.Contains(third[r], c) {
				t.Errorf("%c %s：三代 %v", r, c, third[r])
			}
		}
	}
	for r, want := range map[rune]string{'拿': "orq", '應': "iogp", '昨': "aos", '塊': "ghui", '面': "mwsl", '非': "lmsy", '鬼': "hui"} {
		if !slices.Contains(third[r], want) && !slices.Contains(fifth[r], want) {
			t.Errorf("%c 打不出五代的 %s：三代 %v、五代 %v", r, want, third[r], fifth[r])
		}
	}
}

// 節的五代碼是三代的卯。卯比較少用，但原本就在這個碼，仍排前面。
func TestCharsKeepsThirdFirst(t *testing.T) {
	words := []lexicon.Entry{{Surface: "節"}, {Surface: "卯"}, {Surface: "郎"}, {Surface: "假"}}
	probs := map[string]float64{"節": 0.4, "卯": 0.001, "郎": 0.5, "假": 0.2}
	third := map[rune][]string{'節': {"hail"}, '卯': {"hhsl"}, '郎': {"iinl"}, '假': {"orye"}, '𠨍': {"hhsl"}}
	fifth := map[rune][]string{'節': {"hhsl"}, '郎': {"hhsl"}, '假': {"orse"}}
	order := map[string][]lexicon.Entry{}
	for _, e := range Chars(words, third, fifth, func(w string) float64 { return probs[w] }) {
		order[string(e.Reading[0])] = append(order[string(e.Reading[0])], e)
	}
	list := order["hhsl"]
	slices.SortFunc(list, func(a, b lexicon.Entry) int { return cmp.Compare(float32(b.PRW), float32(a.PRW)) }) // 詞庫存 float32
	got := ""
	for i, e := range list {
		if got += e.Surface; i > 0 && float32(e.PRW) == float32(list[i-1].PRW) {
			t.Errorf("%s 與前一個字分不出先後", e.Surface)
		}
	}
	if got != "卯𠨍郎節" {
		t.Errorf("hhsl 的順序是 %s", got)
	}
	if a, b := float32(order["orse"][0].PRW), float32(order["orye"][0].PRW); a >= b || a < b*0.99999 {
		t.Errorf("沒有撞碼時，五代碼的權重應略低：%v、%v", a, b)
	}
}

func TestTableRules(t *testing.T) {
	full, err := ReadTable([]byte("# 說明\na\t日曰\nabcde\t甲\nab\t"))
	if err == nil {
		t.Fatalf("沒有依碼排序或缺字的碼表應拒絕：%v", full)
	}
	full, err = ReadTable([]byte("a\t日曰\nabc\t甲\nac\t甲乙\nzxab\t，\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := full['甲']; !reflect.DeepEqual(got, []string{"ac", "abc"}) {
		t.Errorf("短碼應在前：%v", got)
	}
	want := map[rune][]string{'日': {"a"}, '曰': {"a"}, '甲': {"ac"}, '乙': {"ac"}}
	if got := QuickCodes(full); !reflect.DeepEqual(got, want) {
		t.Errorf("速成碼 %v", got)
	}
}

func TestCompile(t *testing.T) {
	lex, err := lexicon.Build([]lexicon.Entry{
		{Surface: "明", Reading: zhuyin.ParseReading("ㄇㄧㄥˊ"), PRW: 1},
		{Surface: "明日", Reading: zhuyin.ParseReading("ㄇㄧㄥˊ ㄖˋ"), PRW: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), Dir)
	uni := func(string) float64 { return 0.1 }
	m, err := Compile(source, out, lex.Encode(), uni)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]map[string]string{"quick.bin": {"明日": "ab a", "頡": "gc"}, "cangjie.bin": {"頡": "grmbc"}} {
		raw, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(raw)) != m.Files[name].Size {
			t.Errorf("%s 大小與清單不符", name)
		}
		got, err := lexicon.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		for word, code := range want {
			var codes []string
			for _, e := range got.Lookup(word) {
				var parts []string
				for _, s := range e.Reading {
					parts = append(parts, string(s))
				}
				codes = append(codes, strings.Join(parts, " "))
			}
			if len(codes) != 1 || codes[0] != code {
				t.Errorf("%s 的 %s：%v", name, word, codes)
			}
		}
	}
	changed := t.TempDir()
	if err := os.CopyFS(changed, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dayi4.tsv", "dayi-symbols.tsv", "LICENSE-dayi.txt"} {
		if err := os.Remove(filepath.Join(changed, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(out, "dayi.bin"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(changed, out, lex.Encode(), uni); err == nil {
		t.Fatal("沒有拒絕舊的 dayi.bin")
	}
	stripped := t.TempDir()
	optional, err := Compile(changed, stripped, lex.Encode(), uni)
	if err != nil {
		t.Fatal(err)
	}
	if optional.DayiDownload != DayiSHA256 || optional.Files["dayi.bin"].Size != 0 || optional.Files["array.bin"].Size == 0 {
		t.Fatal(optional)
	}
	for _, name := range []string{"manifest.json", "NOTICE.txt"} {
		if b, err := os.ReadFile(filepath.Join(stripped, name)); err != nil || strings.Contains(string(b), "大易") {
			t.Fatalf("%s 仍列出大易，或讀取失敗：%v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(changed, "cangjie3.tsv"), []byte("a\t日\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(changed, stripped, lex.Encode(), nil); err == nil {
		t.Error("碼表與記錄的雜湊不符時應停止")
	}
}
