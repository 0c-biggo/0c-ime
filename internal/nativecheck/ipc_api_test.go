//go:build nativecheck && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/vocabapi"
	"github.com/0c-biggo/0c-ime/internal/vocabtest"
)

type httpHost struct {
	*ipcHost
	dir, addr, token string
	client           *http.Client
}

func apiDir(root string) string { return filepath.Join(root, product.LinuxData) }

func apiPort(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func startAPI(t *testing.T, bin, data, root string) *httpHost {
	t.Helper()
	dir := apiDir(root)
	l := apiPort(t)
	cfg := vocabapi.Config{Enabled: true, Port: l.Addr().(*net.TCPAddr).Port}
	l.Close()
	if err := vocabapi.SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	h := runHost(t, bin, root, data)
	if info := h.op("health").Info; info["api_state"] != "listening" || info["api_addr"] != cfg.Addr() || info["api_last_used"] != "" || info["connections"] != "1" {
		t.Fatalf("啟動 API %v", info)
	}
	tok, err := vocabapi.LoadToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	return &httpHost{h, dir, cfg.Addr(), tok.Value, client}
}

func (h *httpHost) call(path, body string, code int) []byte {
	h.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req, err := http.NewRequest(method, "http://"+h.addr+path, strings.NewReader(body))
	if err != nil {
		h.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		h.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != code {
		h.Fatalf("%s 期望 %d 得到 %d %.300s %v", path, code, resp.StatusCode, b, err)
	}
	if code == 503 && resp.Header.Get("Retry-After") == "" {
		h.Fatal("沒有重試時間")
	}
	return b
}

func (h *httpHost) closed() {
	h.Helper()
	if c, err := net.DialTimeout("tcp", h.addr, time.Second); err == nil {
		c.Close()
		h.Fatal("引擎退出後仍可連上 API")
	}
}

func comparableAPI(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	var clean func(any)
	clean = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				clean(y)
			}
		case map[string]any:
			for k, y := range x {
				if _, ok := y.(json.Number); ok && (k == "time" || k == "added") {
					x[k] = "timestamp"
				} else {
					clean(y)
				}
			}
		}
	}
	// MCP 的 text 會再包一層 JSON，批次時間同樣要在比較前正規化。
	if obj, ok := v.(map[string]any); ok {
		result, _ := obj["result"].(map[string]any)
		content, _ := result["content"].([]any)
		for _, item := range content {
			field, _ := item.(map[string]any)
			if text, ok := field["text"].(string); ok {
				field["text"] = comparableAPI(t, []byte(text))
			}
		}
	}
	clean(v)
	return v
}

// productAPI 在靈犀字根把固定回覆裡各層的詞庫數量與上限換成字根版的。
func productAPI(t *testing.T, raw []byte, dir string) any {
	t.Helper()
	if product.Zigen {
		raw = bytes.ReplaceAll(raw, []byte("靈犀注音"), []byte(product.Name))
	}
	v := comparableAPI(t, raw)
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			zigenVocab(t, x, filepath.Join(dir, "vocab.json"))
			for _, y := range x {
				walk(y)
			}
		}
	}
	if product.Zigen {
		walk(v)
	}
	return v
}

func TestIPCAPIReplay(t *testing.T) {
	data, _ := dataFixture(t)
	h := startAPI(t, nativeHost(t), data, hostDir(t))
	// 取自相同操作下與 C 逐步核對的 Go 服務。未改動存檔的步驟沿用前一次內容。
	var golden []struct{ Reply, Store json.RawMessage }
	if err := json.Unmarshal(dataRead(t, "testdata", "ipc_api.json"), &golden); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		path, body string
		code       int
	}{
		{"/v1/status", "", 200},
		{"/v1/readings", `{"words":["我","風景","kubectl"]}`, 200},
		{"/v1/words", `{"words":[{"word":"風警","readings":["ㄈㄥ ㄐㄧㄥˇ"]},{"word":"kubectl"}]}`, 200},
		{"/v1/words", "", 200},
		{"/v1/words?q=ku&limit=1", "", 200},
		{"/v1/words", `{"words":[{"word":"kubectl"}]}`, 200},
		{"/v1/words", `{"words":[{"word":"git"},{"word":"錯","readings":["ㄅ ㄆ"]}]}`, 400},
		{"/v1/words/remove", `{"words":["kubectl"]}`, 200},
		{"/v1/batches/undo", `{"batch":2}`, 200},
		{"/v1/snippets", `{"snippets":["歡迎\n再來","💡"]}`, 200},
		{"/v1/snippets", "", 200},
		{"/v1/snippets/remove", `{"ids":[1]}`, 200},
		{"/v1/batches", "", 200},
		{"/mcp", `{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocolVersion":"2025-03-26"}}`, 200},
		{"/mcp", `{"jsonrpc":"2.0","method":"tools/list","id":2}`, 200},
		{"/mcp", `{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":"add_words","arguments":{"words":[{"word":"npm"}]}}}`, 200},
		{"/mcp", `{"jsonrpc":"2.0","method":"tools/call","id":4,"params":{"name":"remove_words","arguments":{"words":["不存在"]}}}`, 200},
		{"/v1/words", "", 200},
	}
	if len(golden) != len(steps) {
		t.Fatalf("預期有 %d 個步驟，得到 %d", len(steps), len(golden))
	}
	var store json.RawMessage
	for i, q := range steps {
		reply := h.call(q.path, q.body, q.code)
		if !reflect.DeepEqual(productAPI(t, golden[i].Reply, h.dir), comparableAPI(t, reply)) {
			t.Fatalf("第 %d 步 %s 預期 %.600s C %.600s", i, q.path, golden[i].Reply, reply)
		}
		if golden[i].Store != nil {
			store = golden[i].Store
		}
		if store != nil {
			raw := dataRead(t, h.dir, "vocab.json")
			if !reflect.DeepEqual(comparableAPI(t, store), comparableAPI(t, raw)) {
				t.Fatalf("第 %d 步寫回不同，預期 %.500s C %.500s", i, store, raw)
			}
		}
	}
	t.Logf("REST 與 MCP 比對 %d 組回應", len(steps))
	if h.op("health").Info["api_last_used"] == "" {
		t.Fatal("API 沒有記錄使用時間")
	}
	v := exchange(t, h.c, ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: "list"}}).Vocab
	if v == nil || v.Count != vocabCount(3) || v.Stored != 3 || len(v.Words) != 3 || v.Words[2].Text != "npm" || v.Words[2].Source != "assistant" {
		t.Fatal(v)
	}
	v = exchange(t, h.c, ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "third"}}}}).Vocab
	if v == nil || !v.Changed || !bytes.Contains(h.call("/v1/words", "", 200), []byte("third")) {
		t.Fatal("HTTP 看不到 IPC 新增的詞")
	}
	h.op("drain")
	h.wait()
	h.closed()
}

func TestIPCAPIWriteRetry(t *testing.T) {
	data, _ := dataFixture(t)
	h := startAPI(t, nativeHost(t), data, hostDir(t))
	dataWrite(t, h.dir, "vocab.json", []byte("external"))
	r := h.call("/v1/words", `{"words":[{"word":"kubectl"}]}`, 500)
	if !bytes.Contains(r, []byte("not_saved")) || string(dataRead(t, h.dir, "vocab.json")) != "external" {
		t.Fatal(string(r))
	}
	h.op("drain")
	if _, err := h.c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if !bytes.Contains(h.call("/v1/words", "", 200), []byte("kubectl")) {
		t.Fatal("交接失敗後遺失修改")
	}
	if err := os.Remove(filepath.Join(h.dir, "vocab.json")); err != nil {
		t.Fatal(err)
	}
	c, err := ipcDial(h.current)
	if err != nil {
		t.Fatal(err)
	}
	h.c.Close()
	h.c = c
	h.op("drain")
	h.wait()
	h.closed()
	if !bytes.Contains(dataRead(t, h.dir, "vocab.json"), []byte("kubectl")) {
		t.Fatal("交接時未重試")
	}
}

func TestIPCAPISession(t *testing.T) {
	data, _ := dataFixture(t)
	h := startAPI(t, nativeHost(t), data, hostDir(t))
	tok, err := vocabapi.RegenToken(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	h.call("/v1/status", "", 401)
	if h.op("health").Info["api_last_used"] != "" {
		t.Fatal("無效 token 不應更新使用時間")
	}
	h.token = tok.Value
	h.call("/v1/status", "", 200)
	id := h.op("open").Session
	if r := h.keys(id, "j"); r.Text() != "ㄨ" {
		t.Fatal(r)
	}
	h.op("apply_settings")
	h.call("/v1/words", `{"words":[{"word":"denied"}]}`, 503)
	if r := h.keys(id, "i", "3", "Enter"); r.Commit != "我" {
		t.Fatal(r)
	}
	h.wait()
	h.closed()
	if _, err := os.Stat(filepath.Join(h.dir, "vocab.json")); !os.IsNotExist(err) {
		t.Fatal("交接期間仍寫入詞庫")
	}
}

func TestIPCAPIStart(t *testing.T) {
	data, _ := dataFixture(t)
	l := apiPort(t)
	port := l.Addr().(*net.TCPAddr).Port
	for _, tc := range []struct{ name, cfg, state string }{
		{"off", `{"enabled":false}`, "off"},
		{"damaged", `{`, "config_error"},
		{"invalid", `{"enabled":true,"port":"x"}`, "config_error"},
		{"busy", fmt.Sprintf(`{"enabled":true,"port":%d}`, port), "port_in_use"},
		{"newer", `{"enabled":true}`, "off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := hostDir(t)
			dir := apiDir(root)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			dataWrite(t, dir, "api.json", []byte(tc.cfg))
			if tc.name == "newer" {
				dataWrite(t, dir, "vocab.json", []byte(`{"format":99}`))
			}
			h := runHost(t, nativeHost(t), root, data)
			if info := h.op("health").Info; info["api_state"] != tc.state || info["api_addr"] != "" {
				t.Fatal(info)
			}
			if tc.name != "busy" {
				if _, err := os.Stat(filepath.Join(dir, "api-token.json")); !os.IsNotExist(err) {
					t.Fatal("未啟動卻建立 token")
				}
			}
			if h.keys(h.op("open").Session, "j", "i", "3", "Enter").Commit != "我" {
				t.Fatal("API 不可用時應照常輸入")
			}
			h.op("drain")
			h.wait()
		})
	}
}

// 200 則千字片語的請求未達 1 MiB，但回覆還要帶整份修改批次。
func TestIPCAPILarge(t *testing.T) {
	data, _ := dataFixture(t)
	h := startAPI(t, nativeHost(t), data, hostDir(t))
	items := make([]string, 200)
	for i := range items {
		items[i] = fmt.Sprintf("%03d%s", i, strings.Repeat("靈", 997))
	}
	body, err := json.Marshal(map[string][]string{"snippets": items})
	if err != nil || len(body) > ipc.MaxFrame {
		t.Fatal(err, len(body))
	}
	reply := h.call("/v1/snippets", string(body), 200)
	var out struct {
		Snippets []vocab.Phrase `json:"snippets"`
		Batch    vocab.Batch    `json:"batch"`
	}
	if err := json.Unmarshal(reply, &out); err != nil || len(reply) <= ipc.MaxFrame || len(out.Snippets) != 200 || len(out.Batch.Changes) != 200 || out.Snippets[199].Text != items[199] {
		t.Fatal("大筆回覆不完整", err, len(reply))
	}
	h.call("/v1/snippets", strings.Repeat(" ", ipc.MaxFrame+1), 413)
	h.call("/v1/words", `{"words":[{"word":"a\u0000b"}]}`, 400)
	h.call("/v1/status", "", 200)
	h.op("drain")
	h.wait()
	h.closed()
}

func TestIPCAPIRestart(t *testing.T) {
	data, _ := dataFixture(t)
	bin := nativeHost(t)
	root := hostDir(t)
	h := startAPI(t, bin, data, root)
	h.call("/v1/words", `{"words":[{"word":"kubectl"}]}`, 200)
	if err := h.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("引擎強制結束後 API 仍持有管線")
	}
	h.closed()
	next := runHost(t, bin, root, data, "-idle-exit=500ms")
	if info := next.op("health").Info; info["api_state"] != "listening" || info["api_addr"] != h.addr {
		t.Fatal(info)
	}
	if r := h.call("/v1/words", "", 200); !bytes.Contains(r, []byte("kubectl")) {
		t.Fatal(string(r))
	}
	next.c.Close()
	next.wait()
	h.closed()
}

func TestIPCAPIConcurrent(t *testing.T) {
	data, _ := dataFixture(t)
	h := startAPI(t, nativeHost(t), data, hostDir(t))
	const count = 12
	// HTTP 可同時收到多個請求。每個呼叫者應取回自己的批次，且版本只增加一次。
	type result struct {
		version uint64
		err     error
	}
	results := make(chan result, count)
	for i := 0; i < count; i++ {
		go func(word string) {
			var r result
			defer func() { results <- r }()
			body := fmt.Sprintf(`{"words":[{"word":%q}]}`, word)
			req, err := http.NewRequest("POST", "http://"+h.addr+"/v1/words", strings.NewReader(body))
			if err != nil {
				r.err = err
				return
			}
			req.Header.Set("Authorization", "Bearer "+h.token)
			req.Header.Set("Content-Type", "application/json")
			resp, err := h.client.Do(req)
			if err != nil {
				r.err = err
				return
			}
			defer resp.Body.Close()
			var info struct {
				Version uint64      `json:"version"`
				Batch   vocab.Batch `json:"batch"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
				r.err = err
				return
			}
			changes := info.Batch.Changes
			if resp.StatusCode != 200 || len(changes) != 1 || changes[0].After == nil || changes[0].After.Text != word {
				r.err = fmt.Errorf("詞 %s 收到錯誤的批次 %+v", word, info)
				return
			}
			r.version = info.Version
		}(fmt.Sprintf("api-%d", i))
	}
	id := h.op("open").Session
	if r := h.keys(id, "j", "i", "3", "Enter"); r.Commit != "我" {
		t.Error(r)
	}
	seen := map[uint64]bool{}
	for i := 0; i < count; i++ {
		r := <-results
		if r.err != nil || r.version == 0 || r.version > count || seen[r.version] {
			t.Error(r.version, r.err)
		}
		seen[r.version] = true
	}
	set, err := vocab.Load(bytes.NewReader(dataRead(t, h.dir, "vocab.json")))
	if err != nil || set.Version() != count || set.Len() != count {
		t.Fatal(err, set)
	}
	h.op("drain")
	h.wait()
	h.closed()
}

// 驗證 Go 網路測試重播的每一筆詞庫指令。各情境從空詞庫開始，只有時間依執行時刻而異。
func TestIPCAPICommands(t *testing.T) {
	data := t.TempDir()
	if err := datapack.CompileTSV("../vocabtest/testdata", data); err != nil {
		t.Fatal(err)
	}
	for name, steps := range vocabtest.Cases(t) {
		if len(steps) == 0 {
			continue
		}
		t.Run(name, func(t *testing.T) {
			h := runHost(t, nativeHost(t), hostDir(t), data)
			for i, step := range steps {
				var res struct {
					OK    bool
					Vocab json.RawMessage
				}
				raw := frame(t, h.c, ipc.Envelope{Op: ipc.OpVocab, Vocab: &step.Request})
				if err := json.Unmarshal(raw, &res); err != nil || !res.OK || res.Vocab == nil {
					t.Fatalf("第 %d 筆 %s 回覆錯誤 %s", i+1, step.Request.Op, raw)
				}
				want, err := json.Marshal(step.Reply)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(comparableAPI(t, res.Vocab), productAPI(t, want, filepath.Dir(h.user))) {
					t.Fatalf("第 %d 筆 %s 回覆 %s，預期 %s", i+1, step.Request.Op, res.Vocab, want)
				}
			}
			h.op("drain")
			h.wait()
		})
	}
}
