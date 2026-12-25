package zigen

import (
	"os"
	"path/filepath"
	"reflect"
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
	m, err := Compile(source, out, lex.Encode(), func(string) float64 { return 0.1 })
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
	if err := os.WriteFile(filepath.Join(changed, "cangjie3.tsv"), []byte("a\t日\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(changed, out, lex.Encode(), nil); err == nil {
		t.Error("碼表與記錄的雜湊不符時應停止")
	}
}
