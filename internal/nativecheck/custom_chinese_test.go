//go:build nativecheck && !nativegolden

package nativecheck

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/vocab"
)

func customChinese(r *replay) {
	r.customEntries([]vocab.Entry{
		{Text: "風警", Readings: []string{"ㄈㄥ ㄐㄧㄥˇ"}},
		{Text: "你好", Readings: []string{"ㄋㄧˇ ㄏㄠˇ", "ㄋㄧˊ ㄏㄠˋ"}},
		{Text: "霓", Readings: []string{"ㄋㄧˇ"}},
		{Text: "霓虹社", Readings: []string{"ㄋㄧˇ ㄏㄨㄥˊ ㄕㄜˋ", "ㄋㄧˇ ㄏㄨㄥˊ ㄕㄜˇ", "ㄋㄧˇ ㄏㄨㄥˊ ㄕㄜˊ", "ㄋㄧˇ ㄏㄨㄥˊ ㄕㄜ"}},
		{Text: "齉齉", Readings: []string{"ㄋㄤˋ ㄋㄤˋ"}},
		{Text: "心空", Readings: []string{"ㄒㄧㄣ ㄎㄨㄥ"}},
	})
}

func TestCustomPack(t *testing.T) {
	r, _ := packReplay(t)
	customChinese(r)
	for _, y := range []string{"ㄋㄧˇ", "ㄋㄧˇ ㄏㄠˇ", "ㄋㄧˊ ㄏㄠˋ", "ㄋㄧˇ ㄏㄨㄥˊ", "ㄋㄧˇ ㄏㄨㄥˊ ㄕㄜˋ", "ㄈㄥ ㄐㄧㄥˇ", "ㄎㄢˋ ㄈㄥ ㄐㄧㄥˇ"} {
		r.checkLattice(y, false, false, 0, 0)
	}
	s := typingSession(r, false, 0, 0)
	s.Preview02 = true
	r.keys(s, standardKeys("ㄈㄥ ㄐㄧㄥˇ"), "Down", "2", "Enter")
	r.save()
	r.run()
}

func (r *replay) customEntries(entries []vocab.Entry) {
	r.t.Helper()
	v := vocab.New()
	if _, err := v.Add(entries, vocab.SourceManual, 31); err != nil {
		r.t.Fatal(err)
	}
	var b bytes.Buffer
	if err := v.Save(&b); err != nil {
		r.t.Fatal(err)
	}
	file := filepath.Join(r.files, fmt.Sprintf("vocab-%d.json", len(r.commands)))
	if err := os.WriteFile(file, b.Bytes(), 0600); err != nil {
		r.t.Fatal(err)
	}
	r.m.Vocab = v
	r.m.Gen++
	r.add("custom\t"+file+"\t", "0")
}
