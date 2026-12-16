//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/fuzzyeval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

// 以同一個測試執行檔充當評分器，讓原音第二名「雌飯」勝出。
// 輸入「ㄘ ㄈㄢˋ」時，改成「吃飯」須先勝過統計首選「疵飯」，再套用神經額外門檻。
func TestPortFuzzyEval(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行模糊音神經評測")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	dataWrite(t, dir, "lexicon.tsv", []byte("吃飯\tㄔ ㄈㄢˋ\t1\n疵飯\tㄘ ㄈㄢˋ\t1\n雌飯\tㄘ ㄈㄢˋ\t1\n吃\tㄔ\t1\n疵\tㄘ\t1\n飯\tㄈㄢˋ\t1\n"))
	dataWrite(t, dir, "lm.tsv", []byte("吃飯\t0.1\n疵飯\t0.00001\n雌飯\t0.000009\n吃\t0.001\n疵\t0.00001\n飯\t0.001\n"))
	if err := datapack.CompileTSV(dir, data); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(data, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	hash := neuraltest.Digest(manifest)
	vocab, _ := json.Marshal(map[string]any{"bases": []string{"ㄘ", "ㄔ", "ㄈㄢ"}, "characters": []string{"吃", "飯", "疵", "雌"}, "dictionary_sha256": hash})
	src := neuraltest.Digest([]byte("fuzzy"))
	pkg := t.TempDir()
	dataJSON(t, pkg, map[string]any{"schema": "zuin-sequence-runtime-v1", "context_policy": "confirmed_left_64",
		"weight": 1.0, "margin": 2.0, "hint_gap": 1.5, "dictionary_sha256": hash, "files": map[string]string{"model.onnx": src, "vocab.json": neuraltest.Digest(vocab)}})
	dataWrite(t, pkg, "vocab.json", vocab)
	weights := []byte("fuzzy-weights")
	dataWrite(t, pkg, bundle.ModelFile, qsel.Stub(0, src, weights))
	t.Setenv("ZUIN_TEST_NATIVE_CHILD", "ok")
	t.Setenv("ZUIN_TEST_NATIVE_KIND", "0")
	t.Setenv("ZUIN_TEST_NATIVE_CLASSES", "0")
	t.Setenv("ZUIN_TEST_NATIVE_DATA", neuraltest.Digest(weights))
	t.Setenv("ZUIN_TEST_NATIVE_SRC", src)
	runner := fuzzyeval.Runner{Data: data, Model: &nativeinput.FuzzyModel{Package: pkg, Worker: os.Args[0], Threads: 1, Timeout: 100 * time.Millisecond}}
	cases := []fuzzyeval.Case{{Ref: "吃飯", Reading: zhuyin.ParseReading("ㄔ ㄈㄢˋ"), Words: []string{"吃飯"}}}
	p := fuzzyeval.Params{Auto: fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Auto), Policy: fuzzy.DefaultAutoPolicy(), Rate: 1}
	base, err := runner.RunBase(cases, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	if base[0].OffNoisy != "雌飯" || base[0].OffDegraded || runner.Stats.Scored == 0 {
		t.Fatalf("原音 %+v，評分 %+v", base[0], runner.Stats)
	}
	for _, tc := range []struct {
		extra float64
		want  string
	}{{0, "吃飯"}, {100, "雌飯"}} {
		p.Policy.NeuralExtra = tc.extra
		auto, err := runner.RunAuto(base, p, 1)
		if err != nil {
			t.Fatal(err)
		}
		if auto[0].Noisy != tc.want || auto[0].Degraded || runner.Stats.Missed() != 0 {
			t.Fatalf("額外門檻 %g，得到 %+v，評分 %+v", tc.extra, auto[0], runner.Stats)
		}
	}
	for _, mode := range []string{"timeout", "einput"} {
		t.Setenv("ZUIN_TEST_NATIVE_CHILD", mode)
		runner.Stats = nativeinput.NeuralStats{}
		if mode == "timeout" {
			runner.Model.Timeout = time.Millisecond
		} else {
			runner.Model.Timeout = 100 * time.Millisecond
		}
		auto, err := runner.RunAuto(base, p, 1)
		if err != nil {
			t.Fatal(err)
		}
		report := fuzzyeval.Summarize(base, auto)
		if report.Excluded != 1 || report.Sentences != 0 || (mode == "timeout" && runner.Stats.Timeouts == 0) || (mode == "einput" && runner.Stats.Errors == 0) {
			t.Fatalf("%s 排除 %d 句，採用 %d 句，評分 %+v", mode, report.Excluded, report.Sentences, runner.Stats)
		}
	}
}
