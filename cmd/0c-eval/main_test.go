package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestEval(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行逐鍵評測")
	}
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(path(name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	// 「是」單字較強，「式 在」詞對較強。只展開最強的一個前詞會漏掉後者。
	write("lexicon.tsv", "式\tㄕˋ\t1\n是\tㄕˋ\t1\n在\tㄗㄞˋ\t1\n再\tㄗㄞˋ\t1\n")
	write("lm.tsv", "式\t0.01\n是\t0.2\n在\t0.02\n再\t0.01\n式\t在\t0.9\n是\t再\t0.01\n")
	if err := datapack.CompileTSV(dir, path("data")); err != nil {
		t.Fatal(err)
	}
	write("sentences", "式在\n式在\n")
	write("field_cases.tsv", "header\ntest\tㄕˋ ㄗㄞˋ\t\t式在\t\tfield\n")
	write("confusion_pairs.tsv", "header\n")
	var vocab bytes.Buffer
	vocab.WriteString(`{"format":1,"words":[{"word":"bad","readings":["ㄅ"]},`)
	for i := range 500 {
		fmt.Fprintf(&vocab, `{"word":"word%04d","readings":[]},`, i)
	}
	vocab.WriteString(`{"word":"是再","readings":["ㄕˋ ㄗㄞˋ"]}]}`)
	write("vocab", vocab.String())
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"default", "", nil},
		// 沒有句首詞對時仍有合法路徑，兩條路徑同為負無限大，分數差沿用 NaN。
		{"bigram", "式在\t式再\t模型\t式 在\tNaN\n", []string{"-mu", "1"}},
		{"narrow", "式在\t是再\t搜尋\t式 在\t1.20\n", []string{"-beam", "1"}},
		{"unigram", "式在\t是在\t模型\t式 在\t-3.00\n", []string{"-mu", "0", "-beam", "0", "-attention-cost", "0", "-minconf", "0", "-continue", "0", "-rewrite-prefix", "-rewrite-minconf", "0", "-separate-continuation=false"}},
		{"loaded", "式在\t是再\t模型\t式 在\t-1.11\n", []string{"-vocab", path("vocab")}},
		{"added", "式在\t是再\t模型\t式 在\t-1.11\n", []string{"-vocab", path("vocab"), "-vocab-add"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"-data", path("data"), "-cases", dir, "-sentences", path("sentences"), "-split", "all", "-errors", path("errors"), "-report", path("report"), "-summary"}
			if err := run(append(args, tc.args...)); err != nil {
				t.Fatal(err)
			}
			if got := string(read("errors")); got != tc.want {
				t.Fatalf("錯誤明細 %q，預期 %q", got, tc.want)
			}
			var report struct {
				Segments, Correct int
				FieldPass         int `json:"field_pass"`
				Options           nativeinput.EvalOptions
				Mu                float64
				Runtime           map[string]any
			}
			if err := json.Unmarshal(read("report"), &report); err != nil {
				t.Fatal(err)
			}
			o := report.Options
			if report.Segments != 1 || report.Correct != report.FieldPass || (report.Correct == 1) != (tc.want == "") || o.DocumentContextWeight != 0.1 || report.Runtime["server_sha256"] == nil {
				t.Fatalf("報告 %+v", report)
			}
			if tc.name == "unigram" && (report.Mu != 0 || o.Beam != 0 || o.Continue != 0 || o.SeparateContinuation || !o.Suggest.RewritePrefix || o.Suggest.MinConf != 0 || o.Suggest.MinRewriteConf != 0 || o.Suggest.AttentionCost != 0) {
				t.Fatalf("零值被覆蓋 %+v", report)
			}
		})
	}
	if !bytes.Equal(read("vocab"), vocab.Bytes()) {
		t.Fatal("評測寫回詞庫")
	}
	// 初始模型沒有相衝突的手選紀錄，分批加入也不應無條件增加學習證據。
	e, err := nativeinput.OpenEvaluator("", path("data"))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for _, add := range []bool{false, true, false} {
		if err := e.Tune(e.DefaultOptions(), 0.7, vocab.Bytes(), add); err != nil {
			t.Fatal(err)
		}
		data, err := e.Store()
		if err != nil || bytes.Contains(data, []byte("是再")) {
			t.Fatalf("add=%v，學習紀錄有誤 %v", add, err)
		}
	}
}
