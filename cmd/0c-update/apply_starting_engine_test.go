//go:build !windows

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/autoupdate"
)

func testNativeEngine(t *testing.T, base string) (autoupdate.Dialer, func(string) *exec.Cmd, func() map[string]string) {
	t.Helper()
	dir := os.Getenv("ZC_NATIVE_BIN")
	if dir == "" || testing.Short() {
		t.Skip("C 服務整合由 make test-native 執行")
	}
	data := tinyDataPack(t)
	home := t.TempDir()
	run, err := os.MkdirTemp("", "0c378-") // unix socket 路徑有長度上限
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(run) })
	sock := filepath.Join(run, "e.sock")
	dial := func(d time.Duration) (net.Conn, error) { return net.DialTimeout("unix", sock, d) }
	command := func(name string) *exec.Cmd {
		bin := filepath.Join(dir, name)
		args := []string{"-data", data, "-user", filepath.Join(base, "user.json"), "-socket", sock, "-legacy-socket", ""}
		if runner := os.Getenv("ZC_NATIVE_EXEC"); runner != "" {
			args = append([]string{bin}, args...)
			bin = runner
		}
		cmd := exec.Command(bin, args...)
		cmd.Env = append(os.Environ(), "HOME="+home)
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

	return dial, command, health
}

func TestPersonalResetNative(t *testing.T) {
	base := personalBase(t)
	dial, command, health := testNativeEngine(t, base)
	cmd := command("0c-server")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-done })
	if info := health(); info["personal_store"] != "loaded" || info["personal_lock"] != "held" {
		t.Fatal(info)
	}
	res, err := resetPersonal(context.Background(), dial, base)
	if err != nil || res.Engine != "running" || res.BackupsRemoved != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	checkPersonalCleared(t, base)
	// 舊版 Go 寫出的空白檔。C 可省略未使用的空欄位。
	read := func(path string) map[string]any {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var st map[string]any
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"PhraseOrder", "EmojiRecent", "EmojiStats", "SymbolRecent", "SymbolStats"} {
			if st[k] == nil {
				delete(st, k)
			}
		}
		if st["PaletteTab"] == "" {
			delete(st, "PaletteTab")
		}
		return st
	}
	want := read("testdata/user_empty.json")
	check := func() {
		t.Helper()
		if got := read(filepath.Join(base, "user.json")); !reflect.DeepEqual(got, want) {
			t.Fatalf("清除後個人資料 %v，預期 %v", got, want)
		}
	}
	check()
	if err := autoupdate.Drain(context.Background(), dial, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("交接後沒有結束")
	}
	check()
}

// #378 用真的 0c-server 重現：引擎讀完設定檔、還沒開始監聽時（0c-server-sync 的同步點 settings_loaded 把它停在那裡）
// 執行 set … -apply。修正前 0c-update 連不上就回 engine_not_running，引擎起來之後一直用舊值；
// 修正後等引擎開始服務再請它交接，下一個引擎讀到新值。
func TestApplyReachesARealEngineThatReadSettingsBeforeTheWrite(t *testing.T) {
	base := t.TempDir()
	dial, command, health := testNativeEngine(t, base)
	// 引擎停在「設定檔已讀、還沒監聽」。
	engine := command("0c-server-sync")
	ready, err := engine.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	release, err := engine.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	loaded := make(chan string, 1)
	exited := make(chan struct{})
	go func() {
		line, _ := bufio.NewReader(ready).ReadString('\n')
		loaded <- line
		engine.Wait()
		close(exited)
	}()
	t.Cleanup(func() { engine.Process.Kill(); <-exited })
	select {
	case line := <-loaded:
		if line != "settings_loaded\n" {
			t.Fatalf("未讀取設定 %q", line)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("引擎沒有走到同步點")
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
	if _, err := release.Write([]byte("1")); err != nil {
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
	next := command("0c-server") // 外殼的下一個按鍵（或 0c-update 叫起的常駐引擎）
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { next.Process.Signal(os.Interrupt); next.Wait() }()
	if v := health()["document_context"]; v != "false" {
		t.Fatalf("下一個引擎的 document_context=%s，應為 false", v)
	}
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
