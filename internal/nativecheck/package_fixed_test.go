//go:build nativecheck || nativegolden

package nativecheck

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

type package0219 struct {
	Data, English, Selection, Punctuation string
	Snapshots                             []proto.Snapshot
}

func readPackage0219(t *testing.T) package0219 {
	t.Helper()
	var golden package0219
	if err := json.Unmarshal(dataRead(t, "testdata", "ipc_models_0219.json"), &golden); err != nil {
		t.Fatal(err)
	}
	if len(golden.Snapshots) != 88 || golden.Data == "" || golden.English == "" || golden.Selection == "" || golden.Punctuation == "" {
		t.Fatal("0.2.19 測資不完整")
	}
	return golden
}

func manifestDigest(t *testing.T, dir string) string {
	t.Helper()
	return fmt.Sprintf("%x", sha256.Sum256(dataRead(t, dir, "manifest.json")))
}

func (g package0219) matchesEnglish(t *testing.T, data string) bool {
	t.Helper()
	dir := filepath.Join(data, "english")
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); os.IsNotExist(err) {
		return false
	}
	return manifestDigest(t, dir) == g.English
}

// 同一份中文詞典可另配不同的英文詞典或神經模型，各自核對清單。
// 只寫入測試的暫存目錄，資料與模型目錄可設唯讀。
func TestPackage0219(t *testing.T) {
	data := os.Getenv("ZC_NATIVE_DATA")
	if data == "" {
		t.Skip("未指定完整資料包")
	}
	golden := readPackage0219(t)
	if manifestDigest(t, data) != golden.Data {
		t.Skip("資料包與 0.2.19 不同，自備資料包請用 make test-native 對照")
	}
	args := []string{"--data", data}
	t.Run("Decode", func(t *testing.T) { checkDecoder(t, "decode_0219", 25431, args) })
	if !golden.matchesEnglish(t, data) {
		t.Log("英文詞典與 0.2.19 不同，僅重播解碼")
		return
	}
	var cases []recordedTrace
	if err := loadRecorded("pack_0219", &cases); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, trace := range cases {
		count += len(trace.Steps)
		t.Run(trace.Case, func(t *testing.T) {
			if trace.Case == "RerankPackage" {
				dir := os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
				if dir == "" || os.Getenv("ZUIN_TEST_NEURAL_WORKER") == "" {
					t.Skip("未指定選字套件與推論程序")
				}
				if manifestDigest(t, dir) != golden.Selection {
					t.Skip("選字模型與 0.2.19 不同")
				}
				if len(trace.Steps) != 204 || trace.Steps[0][0] != "rankpack\t$SELECT\t" || trace.Steps[203] != [2]string{"calls\t\t", "40"} {
					t.Fatal("模型測資不完整")
				}
				trace.Steps[0][0] = "rankpack\t" + dir + "\t"
				t.Setenv("ZC_TEST_THREADS", fmt.Sprint(min(8, runtime.NumCPU())))
			}
			trace.play(t, t.TempDir(), args)
		})
	}
	if len(cases) != 17 || count != 14002 {
		t.Fatalf("讀到 %d 組 %d 筆", len(cases), count)
	}
}
