//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
)

func (h *ipcHost) modelState() map[string]string {
	h.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		info := h.op("health").Info
		if info["selection_state"] != "loading" && info["punctuation_state"] != "loading" {
			out := map[string]string{}
			for _, key := range strings.Fields("neural_startup_state neural_worker selection_source selection_state selection_reason punctuation punctuation_source punctuation_state punctuation_reason") {
				if v, ok := info[key]; ok {
					out[key] = v
				}
			}
			return out
		}
		if time.Now().After(deadline) {
			h.Fatal("模型啟動逾時", info)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestIPCHostModelContract(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"punctuation":true}`))
	for _, name := range []string{"select", "punct"} {
		dir := filepath.Join(filepath.Dir(data), "neural", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		dataWrite(t, dir, "manifest.json", []byte("{}"))
	}
	h := runHost(t, nativeHost(t), root, data)
	want := map[string]string{"selection_source": "bundled", "punctuation_source": "bundled", "neural_startup_state": "startup_fallback", "selection_state": "fallback", "neural_worker": "missing", "punctuation": "false", "punctuation_state": "fallback"}
	if got := h.modelState(); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if r := h.keys(h.op("open").Session, "j", "i", "3", "Enter"); r.Commit != "我" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
}

func TestIPCHostModels(t *testing.T) {
	data, worker := os.Getenv("ZC_NATIVE_DATA"), os.Getenv("ZUIN_TEST_NEURAL_WORKER")
	selectDir, punctDir := os.Getenv("ZUIN_TEST_NEURAL_PACKAGE"), os.Getenv("ZUIN_TEST_PUNCT_PACKAGE")
	if data == "" || worker == "" || selectDir == "" || punctDir == "" {
		t.Skip("需指定字典、選字、補標點與推論程序")
	}
	// 三份清單都吻合才比對 0.2.19 的長句選字與補標點。其他套件仍核對
	// 啟動狀態、基本逐鍵快照和實際提交，亦可另指定舊版服務做逐鍵對照。
	golden := readPackage0219(t)
	hash := manifestDigest(t, data)
	matched := hash == golden.Data && manifestDigest(t, selectDir) == golden.Selection && manifestDigest(t, punctDir) == golden.Punctuation
	if !matched {
		t.Log("使用其他資料包或模型，長句只驗提交文字和標點。可設 ZC_NATIVE_REFERENCE 加測逐鍵對照。")
	}
	for _, tc := range []struct{ name, state, startup, source, exe, reason string }{
		{"bundled", "ready", "enabled", "bundled", "bundled", ""},
		{"personal", "ready", "enabled", "user", "custom", ""},
		{"missing", "runtime_missing", "runtime_missing", "bundled", "missing", ""},
		{"timeout", "fallback", "enabled", "bundled", "custom", "timeout"},
		{"failed", "fallback", "enabled", "bundled", "custom", "failed"},
		{"explicit", "ready", "enabled", "", "custom", ""},
		{"invalid", "fallback", "startup_fallback", "", "custom", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			link := func(src, dst string) {
				t.Helper()
				abs, err := filepath.Abs(src)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
					t.Fatal(err)
				}
				if runtime.GOOS == "windows" {
					// 一般使用者不一定有建立符號連結的權限。
					st, err := os.Stat(abs)
					if err != nil {
						t.Fatal(err)
					}
					if st.IsDir() {
						if err := os.CopyFS(dst, os.DirFS(abs)); err != nil {
							t.Fatal(err)
						}
					} else if err := os.WriteFile(dst, dataRead(t, filepath.Dir(abs), filepath.Base(abs)), 0700); err != nil {
						t.Fatal(err)
					}
					return
				}
				if err := os.Symlink(abs, dst); err != nil {
					t.Fatal(err)
				}
			}
			dictionary := filepath.Join(dir, "data")
			link(data, dictionary)
			neural := filepath.Join(dir, "neural")
			var args []string
			if tc.source == "bundled" {
				link(selectDir, filepath.Join(neural, "select"))
				link(punctDir, filepath.Join(neural, "punct"))
			}
			if tc.exe == "bundled" {
				name := "0c-neural"
				if runtime.GOOS == "windows" {
					name += ".exe"
				}
				link(worker, filepath.Join(neural, name))
			}
			if tc.exe == "custom" {
				exe := worker
				if runtime.GOOS == "windows" && (tc.name == "failed" || tc.name == "timeout") {
					exe = nativeBinary(t, "neural.exe")
					t.Setenv("ZC_TEST_WORKER_START", tc.name)
				} else if tc.name == "failed" {
					exe = "/usr/bin/false"
				} else if tc.name == "timeout" {
					exe = filepath.Join(dir, "no-handshake")
					if err := os.WriteFile(exe, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
						t.Fatal(err)
					}
				}
				args = append(args, "-neural-worker", exe)
			}
			if tc.source == "" {
				args = append(args, "-neural-package", selectDir, "-punct-package", punctDir)
				if tc.name == "invalid" {
					args = append(args, "-neural-timeout", "101ms", "-punct-threads", "9")
				}
			}
			run := func(bin string) *ipcHost {
				root := hostDir(t)
				if tc.source == "user" {
					models := filepath.Join(root, product.LinuxData, "models", hash)
					link(selectDir, filepath.Join(models, "select"))
					link(punctDir, filepath.Join(models, "punct"))
				}
				cfg := `{"punctuation":true}`
				if tc.source == "" {
					cfg = `{"selection":"statistical","punctuation":false}`
				}
				hostSettings(t, root, []byte(cfg))
				return runHost(t, bin, root, dictionary, args...)
			}
			h := run(nativeHost(t))
			want := map[string]string{
				"selection_state": tc.state, "punctuation_state": tc.state,
				"neural_worker": tc.exe, "neural_startup_state": tc.startup,
				"punctuation": fmt.Sprint(tc.name != "invalid"),
			}
			for _, kind := range []string{"selection", "punctuation"} {
				if tc.source != "" {
					want[kind+"_source"] = tc.source
				}
				if tc.reason != "" {
					want[kind+"_reason"] = tc.reason
				}
			}
			if got := h.modelState(); !reflect.DeepEqual(want, got) {
				t.Fatalf("啟動狀態 %v，預期 %v", got, want)
			}
			id := h.op("open").Session
			var reference *ipcHost
			var refID uint64
			if bin := os.Getenv("ZC_NATIVE_REFERENCE"); bin != "" {
				reference = run(bin)
				if got := reference.modelState(); !reflect.DeepEqual(want, got) {
					t.Fatalf("參考服務狀態 %v，預期 %v", got, want)
				}
				refID = reference.op("open").Session
			}
			position := 0
			readings := []string{"ㄨㄛˇ"}
			if tc.name == "bundled" {
				readings = append(readings, "ㄋㄧˇ ㄏㄠˇ ㄇㄚˇ", "ㄨㄛˇ ㄒㄧㄤˇ ㄔ ㄉㄡˋ ㄈㄨˇ", "ㄨㄛˇ ㄐㄧㄣ ㄊㄧㄢ ㄑㄩˋ ㄊㄞˊ ㄅㄟˇ ㄇㄧㄥˊ ㄊㄧㄢ ㄏㄨㄟˊ ㄍㄠ ㄒㄩㄥˊ ㄋㄧˇ ㄒㄧㄤˇ ㄧˋ ㄑㄧˇ ㄌㄞˊ ㄇㄚ˙")
			}
			for _, reading := range readings {
				keys := strings.Split(standardKeys(reading)[1:], "")
				for _, key := range append(keys, "Enter") {
					y := h.keys(id, key)
					if matched || reading == "ㄨㄛˇ" {
						if position >= len(golden.Snapshots) || !reflect.DeepEqual(*y, golden.Snapshots[position]) {
							t.Fatalf("第 %d 鍵 %s %s 快照不同 %+v", position+1, reading, key, y)
						}
					}
					position++
					if reference != nil {
						if x := reference.keys(refID, key); !reflect.DeepEqual(x, y) {
							t.Fatalf("%s %s 參考 %+v C %+v", reading, key, x, y)
						}
					}
					if key == "Enter" {
						t.Logf("%s → %s", reading, y.Commit)
						if y.Commit == "" || (len(keys) > 32 && !strings.ContainsAny(y.Commit, "，。？！")) {
							t.Fatal("未送出預期文字或標點")
						}
					}
				}
			}
			if matched && tc.name == "bundled" && position != len(golden.Snapshots) {
				t.Fatalf("只核對了 %d 份快照", position)
			}
			h.op("drain")
			h.wait()
			if reference != nil {
				reference.op("drain")
				reference.wait()
			}
		})
	}
}
