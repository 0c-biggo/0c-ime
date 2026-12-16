package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/fuzzyeval"
)

func TestFuzzyEval(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行模糊音評測")
	}
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for name, data := range map[string]string{
		"lexicon.tsv": "吃飯\tㄔ ㄈㄢˋ\t1\n飯\tㄈㄢˋ\t1\n吃\tㄔ\t1\n疵\tㄘ\t1\n",
		"lm.tsv":      "吃飯\t0.001\n飯\t0.002\n吃\t0.002\n疵\t0.000001\n",
		"corpus":      "吃飯\n吃飯\n",
	} {
		if err := os.WriteFile(path(name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := datapack.CompileTSV(dir, path("data")); err != nil {
		t.Fatal(err)
	}
	args := []string{"-data", path("data"), "-sentences", path("corpus"), "-min-len", "2", "-workers", "2", "-pairs", "c-ch", "-rate", "1", "-report", path("report"), "-changes", path("changes")}
	if err := run(append(args, "-sweep", "100,0")); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Provenance map[string]string
		Runs       []struct {
			Policy fuzzy.AutoPolicy
			Report fuzzyeval.Report
		}
	}
	raw, err := os.ReadFile(path("report"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Provenance["server_sha256"]) != 64 || len(result.Runs) != 2 || result.Runs[0].Report.Noisy.Fixed != 0 || result.Runs[1].Report.Noisy.Fixed != 1 || result.Runs[1].Report.Recall.AtPage1 != 1 {
		t.Fatalf("評測結果 %s", raw)
	}
	changes, err := os.ReadFile(path("changes"))
	if err != nil || !strings.Contains(string(changes), "improved\t吃飯\tㄘ ㄈㄢˋ\t疵飯\t吃飯\t") || !strings.Contains(string(changes), "門檻 0.0") {
		t.Fatalf("最後一組門檻 %q %v", changes, err)
	}
	if err := run(append(args, "-neural")); err == nil {
		t.Fatal("要求神經評測時，缺模型不能靜默退回統計結果")
	}
}
