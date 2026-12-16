package neural

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

// 測試用的假 worker：同一個測試執行檔以 ZUIN_TEST_NATIVE_CHILD 啟動，照 worker.c 的二進位協定回覆。

var testVocabDictionary = hexOf("dictionary")

func hexOf(s string) string { return neuraltest.Digest([]byte(s)) }

var testBases = []string{"ㄐㄧㄚ", "ㄧ", "ㄉㄜ", "ㄇㄚ"}
var testChars = []string{"甲", "乙", "已", "假", "今", "天", "氣", "很", "好", "有", "前", "文", "1", "的", "得", "嗎", "麻"}

// writePackage 寫一個假的模型套件：vocab.json、只有一點資料的 model.qsel（檔頭雜湊正確）、manifest.json。
// manifest 的欄位以 fields 覆蓋。
func writePackage(t *testing.T, kind uint32, fields map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	vocab, _ := json.Marshal(map[string]any{"bases": testBases, "characters": testChars, "dictionary_sha256": testVocabDictionary})
	write(t, filepath.Join(dir, "vocab.json"), vocab)
	src := hexOf("model.onnx " + strconv.Itoa(int(kind)))
	write(t, filepath.Join(dir, ModelFile), qsel.Stub(int(kind), src, []byte("weights of kind "+strconv.Itoa(int(kind)))))
	m := map[string]any{"files": map[string]string{"model.onnx": src, "vocab.json": hexOf(string(vocab))}}
	if kind == kindSelect {
		maps.Copy(m, map[string]any{"schema": "zuin-sequence-runtime-v1", "context_policy": "confirmed_left_64",
			"dictionary_sha256": testVocabDictionary, "weight": 1.0, "margin": 2.0, "hint_gap": 1.5})
	} else {
		maps.Copy(m, map[string]any{"schema": PunctSchema, "labels": PunctLabels, "threshold": 0.63, "window": 128, "stride": 64,
			"input": "bidirectional"})
	}
	maps.Copy(m, fields)
	b, _ := json.Marshal(m)
	write(t, filepath.Join(dir, "manifest.json"), b)
	return dir
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// selectConfig 是假選字套件的設定。
func selectConfig(t *testing.T, fields map[string]any) Config {
	return Config{Worker: "0c-neural", Package: writePackage(t, kindSelect, fields), DictionarySHA256: testVocabDictionary,
		Threads: 1, Timeout: 50 * time.Millisecond}
}

func testManifest(t *testing.T, fields map[string]any) Manifest {
	t.Helper()
	m, err := loadManifest(selectConfig(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// nativeChild 是以 mode 回覆的假 worker；ready 照 h 回報。
func nativeChild(mode string, h qselHeader, classes int) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestNativeProcess$")
	cmd.Env = append(os.Environ(), "ZUIN_TEST_NATIVE_CHILD="+mode, "ZUIN_TEST_NATIVE_KIND="+strconv.Itoa(int(h.kind)),
		"ZUIN_TEST_NATIVE_DATA="+h.dataSHA, "ZUIN_TEST_NATIVE_SRC="+h.srcSHA, "ZUIN_TEST_NATIVE_CLASSES="+strconv.Itoa(classes))
	return cmd
}

func childWorker(t *testing.T, mode string, m Manifest) *Worker {
	t.Helper()
	w, err := start(nativeChild(mode, m.header, 0), m, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}

func TestNativeProcess(t *testing.T) { neuraltest.RunWorker() }
