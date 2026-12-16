//go:build nativecheck || nativegolden

package nativecheck

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

// C 宿主用 worker 參數啟動同一份測試執行檔，透過標準輸入輸出模擬故障。
func TestMain(m *testing.M) {
	if len(os.Args) == 7 && os.Args[1] == "--model" && os.Getenv("ZUIN_TEST_NATIVE_CHILD") != "" {
		neuraltest.RunWorker()
		return
	}
	os.Exit(m.Run())
}

func TestPortWorker(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "worker")
	if runtime.GOOS == "windows" {
		bin = os.Args[0]
	} else if err := os.Symlink(os.Args[0], bin); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZC_TEST_PROGRAM", os.Args[0])
	t.Setenv("ZUIN_TEST_NATIVE_DATA", "")
	t.Setenv("ZUIN_TEST_NATIVE_SRC", "")
	for _, name := range []string{
		"missing", "bad_ready", "silent_exit", "wrong_id", "oversize", "wrong_count", "nan", "crash",
		"einput", "slow_first", "slow_read", "split_reply", "timeout", "hold_ready", "exit_ready", "slow_ready", "limit",
		"punct_missing", "punct_silent_exit", "punct_hold_ready", "punct_exit_ready", "punct_limit", "punct_timeout",
	} {
		t.Run(name, func(t *testing.T) {
			mode, punct := strings.CutPrefix(name, "punct_")
			path := bin
			if mode == "missing" {
				path = filepath.Join(dir, "worker.missing.exe")
			}
			t.Setenv("ZUIN_TEST_NATIVE_CHILD", mode)
			if punct {
				t.Setenv("ZUIN_TEST_NATIVE_KIND", "1")
				t.Setenv("ZUIN_TEST_NATIVE_CLASSES", "7")
			} else {
				t.Setenv("ZUIN_TEST_NATIVE_KIND", "0")
				t.Setenv("ZUIN_TEST_NATIVE_CLASSES", "0")
			}
			if mode == "limit" {
				t.Setenv("ZUIN_TEST_NATIVE_CHILD", "bad_ready")
			}
			model := "model"
			if mode == "hold_ready" {
				model = filepath.Join(dir, "gate")
				if err := os.WriteFile(model, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "slow_ready", "hold_ready", "exit_ready", "limit", "crash", "timeout", "bad_ready", "missing", "silent_exit":
				neuraltest.Check(t, []byte("{}"), make([]byte, 64), nil, "worker", path, model, "supervisor", name)
			}
			if !punct && mode != "slow_ready" && mode != "hold_ready" && mode != "exit_ready" && mode != "limit" {
				neuraltest.Check(t, []byte("{}"), make([]byte, 64), nil, "worker", path, "model", "failure", mode)
			}
		})
	}
}
