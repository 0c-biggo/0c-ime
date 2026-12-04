//go:build !windows

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/autoupdate"
)

// #378 用真的 0c-server 重現：引擎讀完設定檔、還沒開始監聽時（e2etest 建置的同步點 settings_loaded 把它停在那裡）
// 執行 set … -apply。修正前 0c-update 連不上就回 engine_not_running，引擎起來之後一直用舊值；
// 修正後等引擎開始服務再請它交接，下一個引擎讀到新值。
func TestApplyReachesARealEngineThatReadSettingsBeforeTheWrite(t *testing.T) {
	if testing.Short() {
		t.Skip("要建置並啟動 0c-server")
	}
	binary := filepath.Join(t.TempDir(), "0c-server")
	if out, err := exec.Command("go", "build", "-tags", "e2etest", "-o", binary, "../0c-server").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	data := tinyDataPack(t)
	base, home := t.TempDir(), t.TempDir()
	run, err := os.MkdirTemp("", "0c378-") // unix socket 路徑有長度上限
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(run) })
	sock := filepath.Join(run, "e.sock")
	dial := func(d time.Duration) (net.Conn, error) { return net.DialTimeout("unix", sock, d) }
	start := func() *exec.Cmd {
		cmd := exec.Command(binary, "-data", data, "-user", filepath.Join(base, "user.json"), "-socket", sock, "-legacy-socket", "")
		cmd.Env = append(os.Environ(), "HOME="+home)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		return cmd
	}
	health := func() map[string]string {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if info, running, err := autoupdate.Health(dial); err == nil && running {
				return info
			}
		}
		t.Fatal("引擎沒有開始服務")
		return nil
	}

	// 引擎停在「設定檔已讀、還沒監聽」。
	syncDir := filepath.Join(base, "e2e-sync")
	if err := os.MkdirAll(syncDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(syncDir, "settings_loaded.json"), []byte(`{"run":"r378","timeout_ms":5000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	engine := start()
	exited := make(chan struct{})
	go func() { engine.Wait(); close(exited) }()
	ready := filepath.Join(syncDir, "settings_loaded.r378.ready.json")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("引擎沒有走到同步點")
		}
	}
	if c, err := dial(200 * time.Millisecond); err == nil {
		c.Close()
		t.Fatal("同步點應在開始監聽之前")
	}

	// 這時改設定並要求套用；0c-update 第一次連不上之後才放開引擎。
	var once sync.Once
	missed := make(chan struct{})
	probing := func(d time.Duration) (net.Conn, error) {
		c, err := dial(d)
		if err != nil {
			once.Do(func() { close(missed) })
		}
		return c, err
	}
	type outcome struct {
		res setResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := runSet(base, probing, setOptions{pairs: [][2]string{{"document-context", "off"}}, apply: true}, nop)
		done <- outcome{res, err}
	}()
	select {
	case <-missed:
	case <-time.After(4 * time.Second):
		t.Fatal("0c-update 沒有在引擎啟動中嘗試套用")
	}
	if err := os.WriteFile(filepath.Join(syncDir, "settings_loaded.r378.release"), []byte("r378"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got outcome
	select {
	case got = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("set -apply 沒有結束")
	}
	if got.err != nil {
		t.Fatal(got.err)
	}

	// 0c-update 說「下一個按鍵起生效」（applied、engine_not_running）時，之後服務的引擎不可以還是舊值。
	select {
	case <-exited: // 讀到舊設定的引擎已交接結束
	case <-time.After(3 * time.Second):
		if v := health()["document_context"]; v != "false" {
			t.Fatalf("settings.json 已是 document-context=off，啟動中的引擎起來後回報 document_context=%s、沒有被請去交接；0c-update 回報 %+v",
				v, got.res.Apply)
		}
	}
	if got.res.Apply.State != applyApplied {
		t.Fatalf("%+v", got.res.Apply)
	}
	next := start() // 外殼的下一個按鍵（或 0c-update 叫起的常駐引擎）
	if v := health()["document_context"]; v != "false" {
		t.Fatalf("下一個引擎的 document_context=%s，應為 false", v)
	}
	next.Process.Signal(os.Interrupt)
}

func tinyDataPack(t *testing.T) string {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(data, 0o700); err != nil {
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
		if err := os.WriteFile(filepath.Join(data, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
		files[name] = map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256(body))}
	}
	manifest, _ := json.Marshal(map[string]any{"format": 1, "files": files})
	if err := os.WriteFile(filepath.Join(data, "manifest.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}
