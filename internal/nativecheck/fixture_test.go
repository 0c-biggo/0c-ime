//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
)

func nativeBinary(t *testing.T, name string) string {
	t.Helper()
	dir := os.Getenv("ZC_NATIVE_BIN")
	if dir == "" {
		t.Fatal("請用 make test-native 建置並執行測試")
	}
	return filepath.Join(dir, name)
}

func driver(t *testing.T, name string, args ...string) *exec.Cmd {
	t.Helper()
	bin := nativeBinary(t, name)
	if runner := os.Getenv("ZC_NATIVE_EXEC"); runner != "" {
		return exec.Command(runner, append([]string{bin}, args...)...)
	}
	return exec.Command(bin, args...)
}

func fixture(t *testing.T) *lexicon.Compact {
	t.Helper()
	eng, err := datapack.Open("../../testdata/toy")
	if err != nil {
		t.Fatal(err)
	}
	entries := []lexicon.Entry{{Surface: "罕", Reading: zhuyin.ParseReading("ㄏㄢˇ"), Rare: true, PRW: 0.375}}
	eng.Lex.(*lexicon.Mem).All(func(e lexicon.Entry) { entries = append(entries, e) })
	l, err := lexicon.Build(entries)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func testModel(t *testing.T) (*lexicon.Compact, *lm.Compact) {
	t.Helper()
	eng, err := datapack.Open("../../testdata/toy")
	if err != nil {
		t.Fatal(err)
	}
	uni, bi := eng.LM.(*lm.Mem).Entries()
	var entries []lexicon.Entry
	fixture(t).All(func(e lexicon.Entry) { entries = append(entries, e) })
	// #139 的非詞疊字和同分、長詞、缺少單詞機率的邊界案例。
	for _, v := range []struct {
		word, reading string
		p             float64
	}{
		{"他", "ㄊㄚ", .001}, {"她", "ㄊㄚ", .005}, {"你", "ㄋㄧˇ", .003}, {"妳", "ㄋㄧˇ", .002},
		{"他們", "ㄊㄚ ㄇㄣ˙", .002}, {"她們", "ㄊㄚ ㄇㄣ˙", .001}, {"吉他", "ㄐㄧˊ ㄊㄚ", .002},
		{"好", "ㄏㄠˇ", .01}, {"恩", "ㄣ", 5.1e-5}, {"嗯", "ㄣ", 5e-5}, {"嗯嗯", "ㄣ ㄣ", 5.3e-8},
		{"恩恩怨怨", "ㄣ ㄣ ㄩㄢˋ ㄩㄢˋ", .005},
		{"空", "ㄎㄨㄥ", .01}, {"氣", "ㄑㄧˋ", .0001}, {"気", "ㄑㄧˋ", .0002}, {"空氣", "ㄎㄨㄥ ㄑㄧˋ", .01},
		{"再", "ㄗㄞˋ", .0001}, {"在", "ㄗㄞˋ", .02}, {"見", "ㄐㄧㄢˋ", .003},
		{"星空", "ㄒㄧㄥ ㄎㄨㄥ", .004}, {"星空", "ㄒㄧㄥ ㄎㄨㄥˋ", .004},
		{"新", "ㄒㄧㄥ", .003}, {"新星", "ㄒㄧㄥ ㄒㄧㄥ", .004},
		{"𠀀", "ㄏㄢˇ", .001}, {"㐀", "ㄏㄢˇ", .001}, {"喊", "ㄏㄢˇ", .001}, {"〇", "ㄏㄢˇ", .001},
		{"𠀀星", "ㄋㄧˇ ㄒㄧㄥ", .003},
		{"同", "ㄊㄨㄥˊ", .001}, {"桐", "ㄊㄨㄥˊ", .001},
		{"長長長長長長長長長", strings.Repeat("ㄔㄤˊ ", 9), .0002},
	} {
		uni[v.word] = v.p
		entries = append(entries, lexicon.Entry{Surface: v.word, Reading: zhuyin.ParseReading(v.reading), PRW: 1})
	}
	for _, x := range []struct {
		word, reading string
		prw           float64
	}{
		{"都市", "ㄉㄨ ㄕˋ", 1}, {"都市", "ㄉㄡ ㄕˋ", .2}, {"都是", "ㄉㄡ ㄕˋ", 1},
		{"喔", "ㄛ", 1}, {"喔", "ㄨㄛˋ", .1}, {"握", "ㄨㄛˋ", 1},
		{"欸你好", "ㄟˋ ㄋㄧˇ ㄏㄠˇ", 1}, {"次", "ㄘˋ", 1}, {"欸", "ㄟˋ", 1}, {"一", "ㄧ", 1},
		{"工口", "ㄟ ㄌㄨㄛˊ", 1}, {"妮子", "ㄋㄧ ㄗ˙", 1},
		{"台北行", "ㄊㄞˊ ㄅㄟˇ ㄒㄧㄥˊ", 1}, {"台北行", "ㄊㄞˊ ㄅㄟˇ ㄏㄤˊ", 1},
		{"台北市", "ㄊㄞˊ ㄅㄟˇ ㄕˋ", 1},
		{"星空圖", "ㄒㄧㄥ ㄎㄨㄥ ㄊㄨˊ", 1}, {"星空下", "ㄒㄧㄥ ㄎㄨㄥ ㄒㄧㄚˋ", 1},
	} {
		uni[x.word] = .001
		entries = append(entries, lexicon.Entry{Surface: x.word, Reading: zhuyin.ParseReading(x.reading), PRW: x.prw})
	}
	uni[lm.BOS] = .01
	bi[[2]string{lm.BOS, "恩"}] = 3e-5
	bi[[2]string{"恩", "恩"}] = 5.9e-3
	bi[[2]string{"嗯", "恩"}] = 2e-4
	bi[[2]string{"看", "桐"}] = .05
	bi[[2]string{"再", "見"}] = .9
	bi[[2]string{"空", "気"}] = .01
	uni["罕"] = .02
	for i := 0; i < 256; i++ {
		w := fmt.Sprintf("q%03d", i)
		uni[w] = 1e-6
		bi[[2]string{"同", w}] = math.Pow(10, -float64(i)/255*8)
	}
	lex, err := lexicon.Build(entries)
	if err != nil {
		t.Fatal(err)
	}
	sys, err := lm.BuildCompact(uni, bi)
	if err != nil {
		t.Fatal(err)
	}
	return lex, sys
}

func dataWrite(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func dataJSON(t *testing.T, dir string, m any) {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	dataWrite(t, dir, "manifest.json", b)
}

func dataRead(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func dataFixture(t *testing.T) (string, map[string]any) {
	t.Helper()
	lex, sys := testModel(t)
	return writeFixture(t, lex, sys)
}

// 使用原測試指定的單詞及詞對機率，編譯成可由 C 服務直接載入的資料包。
func engineTestPack(t *testing.T, entries []lexicon.Entry, sys *lm.Mem) (string, *lexicon.Compact) {
	t.Helper()
	lex, err := lexicon.Build(entries)
	if err != nil {
		t.Fatal(err)
	}
	m, err := lm.BuildCompact(sys.Entries())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := writeFixture(t, lex, m)
	return data, lex
}

func writeFixture(t *testing.T, lex *lexicon.Compact, sys *lm.Compact) (string, map[string]any) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "字典 '𠀀")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]any{}
	for name, b := range map[string][]byte{"lexicon.bin": lex.Encode(), "lm.bin": sys.Encode()} {
		dataWrite(t, dir, name, b)
		files[name] = map[string]string{"sha256": englishpack.Sum(b)}
	}
	m := map[string]any{"format": 1, "files": files}
	dataJSON(t, dir, m)
	return dir, m
}

var groups = []string{"ˊˇˋ˙", "ㄅㄉㄚ", "ㄍㄐㄞㄧ", "ㄓㄗㄢㄦ", "ㄆㄊㄛ", "ㄎㄑㄟㄨ", "ㄔㄘㄣ", "ㄇㄋㄜㄝ", "ㄏㄒㄠㄩ", "ㄕㄙㄤㄥ", "ㄈㄌㄡㄖ"}

func modelFiles(t *testing.T, dir string) []string {
	t.Helper()
	lex, sys := testModel(t)
	dataWrite(t, dir, "lm", sys.Encode())
	dataWrite(t, dir, "lex", lex.Encode())
	return []string{filepath.Join(dir, "lm"), filepath.Join(dir, "lex")}
}
func standardKeys(reading string) string {
	keys := "="
	for _, y := range zhuyin.ParseReading(reading) {
		keys += layout.Standard.Keys(y)
	}
	return keys
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
