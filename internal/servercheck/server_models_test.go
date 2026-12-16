//go:build nativecheck && !windows

package servercheck

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
)

func writeCompiledData(t *testing.T, data string) string {
	t.Helper()
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	lex, err := lexicon.Build([]lexicon.Entry{{Surface: "麻婆", Reading: zhuyin.ParseReading("ㄇㄚˊ ㄆㄛˊ"), PRW: 1}})
	if err != nil {
		t.Fatal(err)
	}
	sys, err := lm.BuildCompact(map[string]float64{"麻婆": 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]any{}
	for name, body := range map[string][]byte{"lexicon.bin": lex.Encode(), "lm.bin": sys.Encode()} {
		if err := os.WriteFile(filepath.Join(data, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
		files[name] = map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256(body))}
	}
	manifest, _ := json.Marshal(map[string]any{"format": 1, "files": files})
	if err := os.WriteFile(filepath.Join(data, "manifest.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(manifest))
}

func healthOf(t *testing.T, sock string) map[string]string {
	t.Helper()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if err := ipc.WriteFrame(c, ipc.Envelope{Op: ipc.OpHealth}); err != nil {
		t.Fatal(err)
	}
	var r ipc.Reply
	if err := ipc.ReadFrame(c, &r); err != nil || !r.OK {
		t.Fatalf("health: %+v %v", r, err)
	}
	return r.Info
}

// fakeQsel 是檔頭雜湊正確、內容是假的 model.qsel（kind 0 選字、1 補標點；src 是 manifest 記的 model.onnx 雜湊）。
func fakeQsel(kind uint32, src string) []byte {
	data := []byte("weights")
	b := make([]byte, 128)
	copy(b, "0CQSEL1\x00")
	binary.LittleEndian.PutUint32(b[8:], 2)
	binary.LittleEndian.PutUint32(b[20:], kind)
	binary.LittleEndian.PutUint64(b[24:], 128)
	binary.LittleEndian.PutUint64(b[32:], uint64(len(data)))
	sum := sha256.Sum256(data)
	copy(b[40:], sum[:])
	raw, _ := hex.DecodeString(src)
	copy(b[72:], raw)
	return append(b, data...)
}

// 系統安裝（Debian）：worker 在 libexec（與 0c-server 同目錄），模型可以放在個人目錄；找到模型卻沒有 worker
// 時回報 runtime_missing，照常用統計引擎打字。
func TestSystemInstallNeuralDiscovery(t *testing.T) {
	root := t.TempDir()
	libexec := filepath.Join(root, "libexec", "0c")
	os.MkdirAll(libexec, 0o755)
	built, err := os.ReadFile(serverBinary(t))
	if err != nil {
		t.Fatal(err)
	}
	server := filepath.Join(libexec, "0c-server")
	os.WriteFile(server, built, 0o755)
	data := filepath.Join(root, "share", "0c", "data")
	sha := writeCompiledData(t, data)
	os.MkdirAll(filepath.Join(root, "share", "0c", "neural"), 0o755)
	userDir := filepath.Join(root, "home", "zuin")
	// 核對得過的模型套件（雜湊、字典配對、model.qsel 檔頭都對；模型內容是假的，worker 不會真的就緒）。
	vocab, _ := json.Marshal(map[string]any{"bases": []string{"ㄅㄚ"}, "characters": []string{"八"}, "dictionary_sha256": sha})
	for name, manifest := range map[string]map[string]any{
		"select": {"schema": "zuin-sequence-runtime-v1", "context_policy": "confirmed_left_64", "dictionary_sha256": sha, "weight": 1},
		"punct": {"schema": "zuin-punct-runtime-v1", "labels": []string{"", "，", "。", "？", "！", "、", "；"}, "threshold": 0.63, "window": 128, "stride": 64,
			"input": "bidirectional"},
	} {
		p := filepath.Join(userDir, "models", sha, name)
		os.MkdirAll(p, 0o755)
		src := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
		kind := uint32(0)
		if name == "punct" {
			kind = 1
		}
		os.WriteFile(filepath.Join(p, bundle.ModelFile), fakeQsel(kind, src), 0o644)
		os.WriteFile(filepath.Join(p, "vocab.json"), vocab, 0o644)
		manifest["files"] = map[string]string{"model.onnx": src, "vocab.json": fmt.Sprintf("%x", sha256.Sum256(vocab))}
		b, _ := json.Marshal(manifest)
		os.WriteFile(filepath.Join(p, "manifest.json"), b, 0o644)
	}
	os.WriteFile(filepath.Join(userDir, "settings.json"), []byte(`{"punctuation":true}`), 0o600)
	health := func(t *testing.T) map[string]string {
		sock := filepath.Join(root, "0c.sock")
		cmd := serverCommand(server, "-data", data, "-user", filepath.Join(userDir, "user.json"), "-socket", sock, "-install-watch", "off")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { cmd.Process.Signal(os.Interrupt); cmd.Wait() }()
		waitDial(t, sock)
		info := healthOf(t, sock)
		for deadline := time.Now().Add(5 * time.Second); info["selection_state"] == "loading" || info["punctuation_state"] == "loading"; info = healthOf(t, sock) {
			if time.Now().After(deadline) {
				t.Fatalf("still loading: %v", info)
			}
			time.Sleep(20 * time.Millisecond)
		}
		return info
	}
	check := func(t *testing.T, info, want map[string]string) {
		for k, v := range want {
			if info[k] != v {
				t.Errorf("%s = %q，應為 %q（%v）", k, info[k], v, info)
			}
		}
	}
	t.Run("沒有 worker", func(t *testing.T) {
		// 照樣以預設路徑啟動 worker：執行檔不存在是 runtime_missing（10 分鐘重試，補裝後不必重啟引擎）；模型來源照實回報。
		check(t, health(t), map[string]string{"neural_startup_state": "runtime_missing", "selection_state": "runtime_missing",
			"punctuation_state": "runtime_missing", "neural_worker": "missing", "selection_source": "user", "punctuation_source": "user"})
	})
	t.Run("libexec 的 worker 與個人目錄的模型", func(t *testing.T) {
		// 存在的執行檔；不回報就緒就結束，退回統計引擎（fallback），不是 runtime_missing。
		os.WriteFile(filepath.Join(libexec, bundle.WorkerName()), []byte("#!/bin/sh\nexit 1\n"), 0o755)
		check(t, health(t), map[string]string{"neural_worker": "system", "neural_startup_state": "enabled", "selection_state": "fallback",
			"punctuation_state": "fallback", "selection_source": "user", "punctuation_source": "user"})
	})
}
