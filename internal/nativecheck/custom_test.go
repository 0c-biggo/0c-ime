//go:build nativecheck

package nativecheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func customInput(raw []byte) *bytes.Buffer {
	var in bytes.Buffer
	fmt.Fprintln(&in, len(raw))
	in.Write(raw)
	return &in
}

func checkCustomIndex(t *testing.T, raw []byte, readings, words []string) {
	t.Helper()
	v, err := vocab.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	in := customInput(raw)
	var want bytes.Buffer
	fmt.Fprintln(&want, v.Version(), v.Len(), v.Longest())
	for _, r := range readings {
		fmt.Fprintln(in, "R"+r)
		s := zhuyin.ParseReading(r)
		fmt.Fprintln(&want, "prefix", btoi(v.HasPrefix(s)))
		for _, m := range v.Prefixed(s, 0) {
			key := zhuyin.Key(m.Reading)
			fmt.Fprintln(&want, m.Text, key, btoi(v.HasReading(m.Text, key)))
		}
	}
	for _, w := range words {
		fmt.Fprintln(in, "W"+w)
		_, ok := v.Lookup(w)
		fmt.Fprint(&want, btoi(ok), btoi(v.HasEnglish(w)), btoi(v.HasEnglishPrefix(w)))
		for _, s := range v.EnglishPrefix(w, 6) {
			fmt.Fprint(&want, " ", s)
		}
		want.WriteByte('\n')
	}
	cmd := driver(t, "custom")
	cmd.Stdin = in
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %.500s", err, output)
	}
	data, got, ok := bytes.Cut(output, []byte("\n"))
	if !ok || !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("C %.500s\nGo %.500s", got, want.Bytes())
	}
	loaded, err := vocab.Load(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var a, b bytes.Buffer
	if err = v.Save(&a); err != nil {
		t.Fatal(err)
	}
	if err = loaded.Save(&b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatalf("C 存檔後重載不符，Go %.500s，C %.500s", a.Bytes(), b.Bytes())
	}
}

func TestCustomIndex(t *testing.T) {
	v := vocab.New()
	long := strings.Repeat("好", 32)
	key := strings.TrimSpace(strings.Repeat("ㄏㄠˇ ", 32))
	_, err := v.Add([]vocab.Entry{
		{Text: "好", Readings: []string{"ㄏㄠˇ", "ㄏㄠˋ"}},
		{Text: "好棒", Readings: []string{"ㄏㄠˇ ㄅㄤˋ"}},
		{Text: "好吃", Readings: []string{"ㄏㄠˇ ㄔ", "ㄏㄠˋ ㄔ"}},
		{Text: "好事", Readings: []string{"ㄏㄠˇ ㄕˋ"}},
		{Text: "好市", Readings: []string{"ㄏㄠˇ ㄕˋ"}},
		{Text: long, Readings: []string{key}},
		{Text: "pCloud"}, {Text: "PC"}, {Text: "pc"}, {Text: "pC-x"}, {Text: "pC_2"}, {Text: "pC.3"}, {Text: "pc4"}, {Text: "ipv6"},
	}, vocab.SourceCompose, 123)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.AddPhrases([]string{"保留片語🙂\n第二行"}, vocab.SourceManual, 124); err != nil {
		t.Fatal(err)
	}
	if _, err = v.SetReadings("好棒", []string{"ㄏㄠˋ ㄅㄤˋ"}, vocab.SourceManual, 125); err != nil {
		t.Fatal(err)
	}
	if _, err = v.Undo(3, vocab.SourceManual, 126); err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err = v.Save(&raw); err != nil {
		t.Fatal(err)
	}
	checkCustomIndex(t, raw.Bytes(), []string{"", "ㄏㄠ", "ㄏㄠˇ", "ㄏㄠˋ", "ㄏㄠˇ ㄕˋ", "ㄏㄠˇ ㄏㄠˇ", key, "ㄅㄤˋ"}, []string{"", "好", long, "PC", "p", "pc", "pC", "pCl", "ipv", "Ipv", "ipv6", "ipV6"})
}

func TestCustomEdited(t *testing.T) {
	raw := []byte(`{"Format":1,"VERSION":18446744073709551615,"Words":[
        {"word":"漢","readings":["ㄅㄩ"]},{"word":"漢","readings":["　ㄏㄢˋ ","ㄏㄢˋ"]},
        {"word":"漢","readings":["ㄏㄢˊ"]},{"word":"漢字","readings":["ㄏㄢˋ\tㄗˋ"]},
        {"word":"五","readings":["ㄨ","ㄨˊ","ㄨˇ","ㄨˋ","ㄨ˙"]},
        {"word":"𠀀","readings":["ㄏㄢˋ"]},{"word":"〇","readings":["ㄌㄧㄥˊ"]},
        {"word":"\u4dc0","readings":["ㄏㄢˋ"]},{"word":"🙂","readings":["ㄏㄢˋ"]},
        {"word":" OK "},{"word":"a\u0000b"},{"word":"ok","readings":["  "]},{"word":"k2","readings":["ㄇㄚ"]},
        {"word":"123"},{"word":"A12345678901234567890123456789012"},{"word":"E"},{"word":"大小"},{"word":"a漢"}]}`)
	checkCustomIndex(t, raw, []string{"ㄨ", "ㄏㄢˋ", "ㄏㄢˊ", "ㄏㄢˋ ㄗˋ", "ㄌㄧㄥˊ"}, []string{"漢", "五", "𠀀", "大小", "ok", "OK", "E", "123", "a", "k2"})
	checkCustomIndex(t, []byte("{}"), []string{"", "ㄏㄢˋ"}, []string{"a"})
	var words []vocab.Word
	for i := 0; i < vocab.MaxWords+1; i++ {
		words = append(words, vocab.Word{Text: fmt.Sprintf("w%d", i)})
	}
	data, err := json.Marshal(map[string]any{"words": words})
	if err != nil {
		t.Fatal(err)
	}
	checkCustomIndex(t, data, []string{""}, []string{"w", "w9999", "w10000"})
}

func TestCustomFileGuard(t *testing.T) {
	for _, raw := range []string{`{"format":2}`, `{"FoRmAt":2}`, `{"format":1,"FORMAT":2}`, `{"words":1}`, `{"words":[{"readings":[false]}]}`, `{"batches":[{"changes":[{"before":{"word":42}}]}]}`, `{"version":-1}`, `[]`, `{`, `{"format":1.5}`} {
		want := "invalid\n"
		if raw == `{"format":2}` || raw == `{"FoRmAt":2}` {
			want = "newer\n"
		}
		check(t, driver(t, "custom"), customInput([]byte(raw)), bytes.NewBufferString(want))
	}
}

// 固定順序，不呼叫 Go 詞庫計算答案。
func TestCustomOrder(t *testing.T) {
	in := customInput([]byte(`{"format":1,"words":[
      {"word":"好市","readings":["ㄏㄠˇ ㄕˋ"]},
      {"word":"好事","readings":["ㄏㄠˇ ㄕˋ"]},
      {"word":"好","readings":["ㄏㄠˇ","ㄏㄠˇ"]},
      {"word":"pCloud"},{"word":"PC"},{"word":"pc"}]}`))
	in.WriteString("Rㄏㄠˇ\nWpC\n")
	cmd := driver(t, "custom")
	cmd.Stdin = in
	output, err := cmd.CombinedOutput()
	_, got, ok := bytes.Cut(output, []byte("\n"))
	const want = "0 6 2\nprefix 1\n好 ㄏㄠˇ 1\n好市 ㄏㄠˇ ㄕˋ 1\n好事 ㄏㄠˇ ㄕˋ 1\n0 0 1 PC pc pCloud\n"
	if err != nil || !ok || string(got) != want {
		t.Fatalf("%v: %s", err, output)
	}
}
