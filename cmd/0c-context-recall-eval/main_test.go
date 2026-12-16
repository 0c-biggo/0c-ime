package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func fixture(t *testing.T, partial bool) *nativeinput.Evaluator {
	t.Helper()
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("請以 make test-native 執行前文召回測試")
	}
	dir := t.TempDir()
	lex := "井\tㄐㄧㄥˇ\t1\n景\tㄐㄧㄥˇ\t1\n"
	lm := "井\t0.01\n景\t0.001\n風\t景\t0.9\n"
	if partial {
		lex += "風景\tㄈㄥ ㄐㄧㄥˇ\t1\n"
		lm += "風景\t0.5\n風\t0.5\n"
	} else {
		lex += "風\tㄈㄥ\t1\n"
		lm += "風\t0.5\n"
	}
	for name, data := range map[string]string{"lexicon.tsv": lex, "lm.tsv": lm} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	input, err := nativeinput.OpenEvaluator("", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := input.Close(); err != nil {
			t.Error(err)
		}
	})
	return input
}

func TestActualLeftAndTargetNeverInjected(t *testing.T) {
	input := fixture(t, false)
	c := sample{"x", "峰", "景", "ㄈㄥ", "ㄐㄧㄥˇ"}
	row, err := evaluate(input, .075, c)
	if err != nil {
		t.Fatal(err)
	}
	if row.LeftShown != "風" || row.Tail != "風" || !row.Confirmed || row.LeftCorrect {
		t.Fatalf("reference leaked into context: %+v", row)
	}
	if row.Production != "景" {
		t.Fatalf("context unused: %+v", row)
	}
	baseline, err := evaluate(input, 0, c)
	if err != nil || baseline.Production != "井" {
		t.Fatalf("權重為零時仍套用前文：%v %+v", err, baseline)
	}
	c.Want = "井"
	other, err := evaluate(input, .075, c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(row.Candidates, other.Candidates) {
		t.Fatal("target affected candidate generation")
	}
}
func TestPartialCommitHasNoContext(t *testing.T) {
	input := fixture(t, true)
	row, err := evaluate(input, .075, sample{"x", "風", "井", "ㄈㄥ", "ㄐㄧㄥˇ"})
	if err != nil {
		t.Fatal(err)
	}
	if row.Confirmed || row.Tail != "" || row.Production != "井" {
		t.Fatalf("partial tail used as confirmed word: %+v", row)
	}
}
func TestSplitPoint(t *testing.T) {
	if eval.SplitPoint([]string{"甲乙", "丙", "丁戊"}, 5) != 2 {
		t.Fatal("tie must use earlier word boundary")
	}
	if eval.SplitPoint([]string{"甲乙"}, 2) != 0 {
		t.Fatal("cannot split within a reference word")
	}
}
