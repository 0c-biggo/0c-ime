//go:build nativecheck && (linux || darwin)

package nativecheck

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/vocabapi"
)

func TestIPCEngineRedirect(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	base := apiDir(root)
	target := filepath.Join(base, "versions", "新版")
	if err := os.MkdirAll(filepath.Join(target, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(data, filepath.Join(base, "data")); err != nil {
		t.Fatal(err)
	}
	// 預設資料包可以載入。若轉交，測試程式會回報傳入的字典與防重入標記。
	script := filepath.Join(target, product.ID+"-server")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$ZC_ENGINE_REDIRECTED $@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	check := func(want bool, guard string, extra ...string) {
		t.Helper()
		cmd := driver(t, "0c-server", append([]string{"-check-data"}, extra...)...)
		cmd.Env = append(os.Environ(), "HOME="+root, "XDG_RUNTIME_DIR="+root, "ZC_ENGINE_REDIRECTED="+guard)
		got, err := cmd.CombinedOutput()
		expected := "資料包可載入\n"
		if want {
			expected = "1 -data " + filepath.Join(target, "data") + " -check-data\n"
		}
		if err != nil || string(got) != expected {
			t.Fatalf("%s %v，預期 %q", got, err, expected)
		}
	}
	check(false, "")
	pointer := enginedir.Current{Directory: "versions/新版", Version: "1"}
	if err := enginedir.Write(base, pointer); err != nil {
		t.Fatal(err)
	}
	check(false, "") // 沒有 manifest
	dataWrite(t, filepath.Join(target, "data"), "manifest.json", []byte("{}"))
	check(true, "")
	check(false, "1")
	check(false, "", "-data", data)
	check(false, "", "--data="+data)
	for _, raw := range []string{
		"{", `{"schema":2,"directory":"versions/新版"}`,
		`{"schema":1,"directory":"versions/../versions/新版"}`,
		`{"schema":1,"directory":"versions/新版","directory":"versions/其他"}`,
		`{"schema":1,"directory":"versions/新版\u0000"}`,
	} {
		dataWrite(t, base, "engine.json", []byte(raw))
		check(false, "")
	}
	if err := enginedir.Write(base, pointer); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(script, 0600); err != nil {
		t.Fatal(err)
	}
	check(false, "") // exec 失敗沿用原本的程式
	other := filepath.Join(base, "copy")
	if err := os.Rename(script, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, script); err != nil {
		t.Fatal(err)
	}
	check(false, "")
}

func TestIPCEngineVersionAPI(t *testing.T) {
	if os.Getenv("ZC_NATIVE_EXEC") != "" {
		t.Skip("版本目錄的引擎由 OS 直接 exec，在原生平台驗證")
	}
	t.Setenv("ZC_ENGINE_REDIRECTED", "")
	data, _ := dataFixture(t)
	root := hostDir(t)
	base := apiDir(root)
	dir := filepath.Join(base, "versions", "v2")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Linux 核心更新的版本目錄沒有 0c-mcp。僅放引擎、同版更新器和配對字典。
	for bin, name := range map[string]string{"0c-server": product.ID + "-server", product.ID + "-update": product.ID + "-update"} {
		b, err := os.ReadFile(nativeBinary(t, bin))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(filepath.Join(dir, "data"), os.DirFS(data)); err != nil {
		t.Fatal(err)
	}
	if err := enginedir.Write(base, enginedir.Current{Directory: "versions/v2", Version: "v2"}); err != nil {
		t.Fatal(err)
	}
	l := apiPort(t)
	cfg := vocabapi.Config{Enabled: true, Port: l.Addr().(*net.TCPAddr).Port}
	l.Close()
	if err := vocabapi.SaveConfig(base, cfg); err != nil {
		t.Fatal(err)
	}
	h := &ipcHost{T: t, root: root, done: make(chan struct{}), current: filepath.Join(root, product.LinuxRuntime), legacy: defaultLegacy(root)}
	h.start(nativeHost(t))
	if info := h.op("health").Info; info["api_state"] != "listening" || info["api_addr"] != cfg.Addr() {
		t.Fatal(info)
	}
	token, err := vocabapi.LoadToken(base)
	if err != nil {
		t.Fatal(err)
	}
	api := &httpHost{h, base, cfg.Addr(), token.Value, &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}}
	defer api.client.CloseIdleConnections()
	out := api.call("/v1/words", `{"words":[{"word":"kubectl"}]}`, 200)
	if !json.Valid(out) || !bytes.Contains(dataRead(t, base, "vocab.json"), []byte("kubectl")) {
		t.Fatal(string(out))
	}
	if r := h.keys(h.op("open").Session, "j", "i", "3", "Enter"); r.Commit != "我" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
	api.closed()
}
