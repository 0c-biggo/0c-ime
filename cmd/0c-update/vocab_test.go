package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/userlock"
)

// engineDial 核對送到執行中服務的完整訊框。詞庫寫入另由離線和 IPC 測試核對。
func engineDial(t *testing.T, want proto.VocabRequest) autoupdate.Dialer {
	return func(time.Duration) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			var env ipc.Envelope
			if err := ipc.ReadFrame(server, &env); err != nil || !reflect.DeepEqual(env, ipc.Envelope{Op: ipc.OpVocab, Vocab: &want}) {
				t.Errorf("詞庫訊框 %+v %v，預期 %+v", env.Vocab, err, want)
				return
			}
			resp := proto.VocabResponse{OK: true, Changed: true, Version: 1, Count: 1, Limit: vocab.MaxWords}
			if err := ipc.WriteFrame(server, ipc.Reply{OK: true, Vocab: &resp}); err != nil {
				t.Error(err)
			}
		}()
		return client, nil
	}
}

func TestVocabDoGoesThroughEngine(t *testing.T) {
	base := t.TempDir()
	add := proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "陳怡君", Readings: []string{"ㄔㄣˊ ㄧˊ ㄐㄩㄣ"}}}}
	resp, err := vocabDo(engineDial(t, add), base, add)
	if err != nil || !resp.OK || resp.Count != 1 {
		t.Fatalf("%+v %v", resp, err)
	}
	var buf bytes.Buffer
	printVocab(&buf, proto.VocabAdd, resp)
	if !strings.Contains(buf.String(), "自訂詞 1／10000") {
		t.Fatal(buf.String())
	}
}

// 測試只執行自己建置的服務，不在日常帳號尋找引擎。
func nativeVocabHome(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("ZC_NATIVE_BIN")
	if dir == "" {
		t.Skip("離線詞彙整合由 make test-native 執行")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LOCALAPPDATA", home)
	base := basePath()
	if !filepath.IsAbs(base) || !strings.HasPrefix(base, home+string(filepath.Separator)) {
		t.Fatalf("測試目錄未隔離：%s", base)
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(home, ".local/bin", enginedir.Executable())
	switch runtime.GOOS {
	case "darwin":
		exe = filepath.Join(home, "Library/Input Methods", product.MacApp, "Contents/MacOS", enginedir.Executable())
	case "windows":
		exe = filepath.Join(base, "versions/test", enginedir.Executable())
		if err := os.WriteFile(filepath.Join(base, "install-receipt.json"), []byte(`{"directory":"versions/test"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	// make native-server 的建置產物均為 0c-server，打包時才換產品名稱。
	raw, err := os.ReadFile(filepath.Join(dir, "0c-server"+filepath.Ext(enginedir.Executable())))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ZC_NATIVE_EXEC") != "" {
		// 與 internal/nativecheck 一樣，交叉建置時透過 QEMU 執行服務。
		raw = []byte("#!/bin/sh\nexec \"$ZC_NATIVE_EXEC\" \"$ZC_NATIVE_BIN/0c-server\" \"$@\"\n")
	}
	if err := os.WriteFile(exe, raw, 0700); err != nil {
		t.Fatal(err)
	}
	if got, _ := offlineEngine(base); got != exe {
		t.Fatalf("離線服務 %q，預期 %q", got, exe)
	}
	return base
}

// nativeWordCount 是引擎加入 n 個自訂詞後應回報的 count。靈犀字根只計片語，自訂詞不計入。
func nativeWordCount(n int) int {
	if product.Zigen {
		return 0
	}
	return n
}

func TestVocabOffline(t *testing.T) {
	base := nativeVocabHome(t)
	var buf bytes.Buffer
	if r, err := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabList}); err != nil || !r.OK || r.Total != 0 {
		t.Fatalf("沒有詞彙檔時是空的：%+v %v", r, err)
	}
	initial, err := os.ReadFile("testdata/vocab_initial.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "vocab.json"), initial, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabList})
	if err != nil || r.Total != 1 || r.Words[0].Text != "陳怡君" {
		t.Fatalf("離線讀檔：%+v %v", r, err)
	}
	buf.Reset()
	printVocab(&buf, proto.VocabList, r)
	if !strings.Contains(buf.String(), "陳怡君\tㄔㄣˊ ㄧˊ ㄐㄩㄣ") {
		t.Fatal(buf.String())
	}
	if r, err := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}}); err != nil || !r.OK || r.Count != nativeWordCount(2) || r.Stored != 2 {
		t.Fatalf("離線加詞：%+v %v", r, err)
	}
	if r, _ := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabList}); r.Total != 2 {
		t.Fatalf("寫回檔案：%+v", r)
	}
	for _, op := range []string{proto.VocabLearned, proto.VocabUnlearn, proto.VocabForgotten, proto.VocabRelearn, proto.VocabLearnedUndo} {
		if _, err := vocabDo(noEngine, base, proto.VocabRequest{Op: op, Texts: []string{"世傑"}}); err == nil || !strings.Contains(err.Error(), "學到的詞") {
			t.Fatalf("%s：學到的詞只能交給引擎：%v", op, err)
		}
	}
	// 有引擎拿著寫入者鎖（還沒開始服務）：不碰檔案。
	lock, err := userlock.TryLock(base)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabRemove, Texts: []string{"世傑"}}); !errors.Is(err, errEngineBusy) {
		t.Fatalf("鎖被別人拿著：%v", err)
	}
}

func TestParseVocabArgs(t *testing.T) {
	asJSON, source, rest, opts, err := parseVocabArgs([]string{"list", "-json", "-query", "ㄔㄣˊ", "-source", "assistant", "-limit", "5"})
	if err != nil || !asJSON || source != vocab.SourceAssistant || len(rest) != 1 || opts["query"] != "ㄔㄣˊ" || opts["limit"] != "5" {
		t.Fatalf("%v %q %v %v %v", asJSON, source, rest, opts, err)
	}
	if _, _, _, _, err := parseVocabArgs([]string{"list", "-source", "evil"}); err == nil {
		t.Fatal("未知來源")
	}
	if _, _, _, _, err := parseVocabArgs([]string{"list", "-query"}); err == nil {
		t.Fatal("缺值")
	}
}

// #146：英文詞不給讀音；離線也能新增、列出（標示英文）與刪除。
func TestVocabEnglishWordsCommand(t *testing.T) {
	got, ok := addArgs([]string{"ls", "陳怡君", "ㄔㄣˊ ㄧˊ ㄐㄩㄣ", "kubectl"})
	if !ok || len(got) != 3 || got[0].Text != "ls" || got[0].Readings != nil || got[1].Readings[0] != "ㄔㄣˊ ㄧˊ ㄐㄩㄣ" || got[2].Text != "kubectl" {
		t.Fatalf("%+v %v", got, ok)
	}
	if _, ok := addArgs([]string{"ls", "陳怡君"}); ok {
		t.Fatal("漢字詞缺讀音")
	}
}

func TestVocabOfflineEnglish(t *testing.T) {
	base := nativeVocabHome(t)
	got, _ := addArgs([]string{"ls", "陳怡君", "ㄔㄣˊ ㄧˊ ㄐㄩㄣ", "kubectl"})
	r, err := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabAdd, Words: got})
	if err != nil || !r.OK || r.Count != nativeWordCount(3) || r.Stored != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabList})
	var buf bytes.Buffer
	printVocab(&buf, proto.VocabList, r)
	if !strings.Contains(buf.String(), "ls\t（英文）\n") || !strings.Contains(buf.String(), "kubectl\t（英文）\n") {
		t.Fatal(buf.String())
	}
	if r, err := vocabDo(noEngine, base, proto.VocabRequest{Op: proto.VocabRemove, Texts: []string{"ls"}}); err != nil || !r.OK || r.Count != nativeWordCount(2) || r.Stored != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestVocabOfflineProtectionAndHandover(t *testing.T) {
	base := nativeVocabHome(t)
	path := filepath.Join(base, "vocab.json")
	add := proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "kubectl"}}}
	for _, raw := range []string{`{"format":2,"words":[]}`, `{"words":`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := vocabDo(noEngine, base, add)
		if err == nil || (strings.Contains(raw, "format") && !strings.Contains(err.Error(), "較新版本")) {
			t.Fatalf("未保護 %s：%v", raw, err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != raw {
			t.Fatalf("覆寫了 %s：%q %v", raw, got, err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	lock, err := userlock.TryLock(base)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	dialed := 0
	dial := func(wait time.Duration) (net.Conn, error) {
		dialed++
		if dialed == 1 {
			return noEngine(wait)
		}
		return engineDial(t, add)(wait)
	}
	r, err := vocabDo(dial, base, add)
	if err != nil || !r.Changed || r.Count != 1 || dialed != 2 {
		t.Fatalf("轉送失敗 %+v %v 次數 %d", r, err, dialed)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("搶鎖期間不應寫入詞庫：%v", err)
	}
}

func TestVocabOfflineReference(t *testing.T) {
	base := nativeVocabHome(t)
	_, data := offlineEngine(base)
	// 不讀使用者學習檔，包含較新格式也不會把它改掉。
	user := filepath.Join(base, "user.json")
	const personal = `{"Format":999,"Total":23}`
	if err := os.WriteFile(user, []byte(personal), 0600); err != nil {
		t.Fatal(err)
	}
	if err := datapack.CompileTSV("../../testdata/toy", data); err != nil {
		t.Fatal(err)
	}
	// 舊 Go 宿主的 13 次回覆及 5 次存檔。每次變更的時間另行代入，
	// 連同撤銷後仍應沿用原始加入時間的詞一起比對。
	raw, err := os.ReadFile("testdata/vocab_offline.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Op           string
		Reply, Store json.RawMessage
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	var times []string
	phrases := 0
	check := func(op string, got, want []byte) {
		t.Helper()
		var a, b any
		if err := json.Unmarshal(got, &a); err != nil {
			t.Fatal(err)
		}
		expected := strings.NewReplacer(times...).Replace(string(want))
		if err := json.Unmarshal([]byte(expected), &b); err != nil {
			t.Fatal(err)
		}
		// 靈犀字根只計片語，上限也是片語的；存檔沒有 limit，不受影響。
		if m, ok := b.(map[string]any); ok && product.Zigen && m["limit"] != nil {
			m["count"], m["limit"] = float64(phrases), float64(vocab.MaxPhrases)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s 得到 %s，預期 %s", op, got, expected)
		}
	}
	requests := []proto.VocabRequest{
		{Op: "status"},
		{Op: "add", Words: []vocab.Entry{{Text: "警", Readings: []string{"ㄐㄧㄥˇ"}}, {Text: "kubectl"}}},
		{Op: "readings", Text: "警", Readings: []string{"ㄐㄧㄥ"}, Expect: []string{}},
		{Op: "annotate", Texts: []string{"風景", "丼", "井", "kubectl"}},
		{Op: "rank"},
		{Op: "list"},
		{Op: "phrase-add", Texts: []string{"下次見", "多謝"}},
		{Op: "phrase-move", ID: 2, To: 0},
		{Op: "phrases"},
		{Op: "batches"},
		{Op: "remove", Texts: []string{"kubectl"}},
		{Op: "undo", Batch: 4},
		{Op: "list"},
	}
	if len(requests) != len(cases) {
		t.Fatalf("%d 筆指令，%d 筆預期結果", len(requests), len(cases))
	}
	for i, req := range requests {
		want := cases[i]
		if req.Op != want.Op {
			t.Fatalf("第 %d 筆 %q，預期 %q", i+1, req.Op, want.Op)
		}
		got, err := vocabDo(noEngine, base, req)
		if err != nil {
			t.Fatalf("%s: %v", req.Op, err)
		}
		if got.Changed {
			if got.Batch == nil || got.Batch.Time <= 0 {
				t.Fatalf("%s: 缺批次時間", req.Op)
			}
			times = append(times, fmt.Sprintf(`"@time%d"`, got.Batch.ID), strconv.FormatInt(got.Batch.Time, 10))
		}
		if req.Op == proto.VocabPhraseAdd {
			phrases += len(req.Texts)
		}
		reply, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		check(req.Op, reply, want.Reply)
		if want.Store != nil {
			actual, err := os.ReadFile(filepath.Join(base, "vocab.json"))
			if err != nil {
				t.Fatal(err)
			}
			check(req.Op, actual, want.Store)
		}
	}
	if got, err := os.ReadFile(user); err != nil || string(got) != personal {
		t.Fatalf("學習檔被修改 %s %v", got, err)
	}
}
