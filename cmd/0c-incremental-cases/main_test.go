package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestIncrementalCapture(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行逐音節測試")
	}
	dir := t.TempDir()
	lex := "風\tㄈㄥ\t1\n景\tㄐㄧㄥˇ\t1\n警\tㄐㄧㄥˇ\t1\n風景\tㄈㄥ ㄐㄧㄥˇ\t1\n"
	lm := "風\t0.01\n景\t0.01\n警\t0.01\n風景\t0.05\n"
	lex += "好\tㄏㄠˇ\t1\n聽\tㄊㄧㄥ\t1\n廳\tㄊㄧㄥ\t1\n到\tㄉㄠˋ\t1\n聽不到\tㄊㄧㄥ ㄅㄨ˙ ㄉㄠˋ\t1\n"
	lm += "好\t0.01\n聽\t0.02\n廳\t0.01\n到\t0.01\n聽不到\t0.01\n"
	// 前兩音節顯示「批下」，加上「來」後跌出前八名。「下→來」很強，延伸仍須保留整詞。
	lex += "批\tㄆㄧ\t1\n下\tㄒㄧㄚˋ\t1\n批下\tㄆㄧ ㄒㄧㄚˋ\t1\n來\tㄌㄞˊ\t1\n"
	lm += "批\t0.1\n下\t0.1\n批下\t0.1\n來\t0.001\n下\t來\t0.9\n"
	for _, r := range "甲乙丙丁戊己庚辛" {
		lex += fmt.Sprintf("%c下來\tㄆㄧ ㄒㄧㄚˋ ㄌㄞˊ\t1\n", r)
		lm += fmt.Sprintf("%c下來\t0.02\n", r)
	}
	for name, s := range map[string]string{"lexicon.tsv": lex, "lm.tsv": lm} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(dir, "data")
	if err := datapack.CompileTSV(dir, data); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "input")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for _, tc := range []struct{ target, reading string }{
		{"風景", "ㄈㄥ ㄐㄧㄥˇ"}, {"風警", "ㄈㄥ ㄐㄧㄥˇ"}, {"好聽不到", "ㄏㄠˇ ㄊㄧㄥ ㄅㄨ˙ ㄉㄠˋ"}, {"批下來", "ㄆㄧ ㄒㄧㄚˋ ㄌㄞˊ"},
	} {
		var reading []map[string]any
		for _, y := range zhuyin.ParseReading(tc.reading) {
			reading = append(reading, map[string]any{"base": y.Base(), "tone": y.ToneOf(), "status": "complete"})
		}
		if err := enc.Encode(map[string]any{"split": "dev", "targets": []string{tc.target}, "query": map[string]any{"reading": reading}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, partial := range []bool{false, true} {
		out := filepath.Join(dir, fmt.Sprint(partial))
		if err := run("", data, input, out, partial, "test"); err == nil {
			t.Fatal("未檢查資料分割")
		}
		if err := run("", data, input, out, partial, "dev"); err != nil {
			t.Fatal(err)
		}
		if err := run("", data, input, out, partial, "dev"); err == nil {
			t.Fatal("覆寫既有檔案")
		}
		file, err := os.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		dec := json.NewDecoder(file)
		var rows [11]struct {
			Production, Target string
			Request            *nativeinput.RankingRequest
		}
		for i := range rows {
			if err := dec.Decode(&rows[i]); err != nil {
				t.Fatal(err)
			}
		}
		q := rows[1].Request
		if dec.More() || rows[0].Request != nil || q == nil || q.Revision != 7 || q.AllowPartial != partial || len(q.Candidates) != 2 || q.Candidates[0].Text != "風景" || q.Candidates[1].Text != "風警" || rows[3].Target != "風警" || !reflect.DeepEqual(q, rows[3].Request) {
			t.Fatalf("目標或前一例影響候選 %+v", q)
		}
		if rows[5].Request == nil || rows[6].Production != "好聽ㄅㄨ˙" || rows[6].Request != nil || rows[7].Production != "好聽不到" {
			t.Fatalf("字面注音與整詞 %+v", rows[4:8])
		}
		q = rows[10].Request
		if rows[9].Production != "批下" || q == nil || len(q.Candidates) < 9 || q.Candidates[8].Text != "批下來" || len(q.Candidates[8].Segments) != 2 || q.Candidates[8].Segments[0].Word != "批下" {
			t.Fatalf("延伸先前顯示的詞 %+v", q)
		}
	}
}
