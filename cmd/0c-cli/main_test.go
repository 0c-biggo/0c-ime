package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func buildCLI(t *testing.T) string {
	t.Helper()
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("請以 make test-native 或指定 ZC_NATIVE_BIN 執行 CLI 整合測試")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "0c-cli")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, out)
	}
	return binary
}

func TestFuturePersonalStoreContinuesInputWithoutWriting(t *testing.T) {
	binary := buildCLI(t)
	user := filepath.Join(t.TempDir(), "user.json")
	original := []byte(`{"Format":99,"English":{"private":{"Text":"private","Confirmed":9}},"Future":{"value":1}}` + "\n")
	if err := os.WriteFile(user, original, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := filepath.Abs("../../testdata/toy")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-mixed-input", "-data", data, "-user", user)
	cmd.Stdin = bytes.NewBufferString("hello\n\n:q\n")
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("hello")) || !bytes.Contains(out, []byte("較新版本")) {
		t.Fatalf("future store stopped input: %v\n%s", err, out)
	}
	got, err := os.ReadFile(user)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("future store overwritten: %v\n%s", err, got)
	}
}

func TestNativeCLI(t *testing.T) {
	binary := buildCLI(t)
	toy := "../../testdata/toy"
	run := func(t *testing.T, keys string, args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"-data", toy}, args...)...)
		cmd.Stdin = strings.NewReader(keys)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil || stderr.Len() != 0 {
			t.Fatalf("%v %v\n%s", args, err, stderr.String())
		}
		return string(out)
	}
	for _, name := range []string{"mapo-tab", "qinzidong", "yingai"} {
		t.Run(name, func(t *testing.T) {
			path := "../../testdata/transcripts/" + name
			want, err := os.ReadFile(path + ".golden.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			if got := run(t, "", "-replay", path+".req.jsonl"); got != string(want) {
				t.Fatalf("逐鍵快照與 golden 不同\n%s", got)
			}
		})
	}
	t.Run("diagnostics", func(t *testing.T) {
		args := []string{"-fuzzy", "en-eng=auto"}
		keys := "zp \n:why\n:c\n:why\n:x\n:why\n\n:why\n:q\n"
		check := func(want string) {
			t.Helper()
			got := run(t, keys, args...)
			if strings.Count(got, "風 [0,1) 打 ㄈㄣ → 讀 ㄈㄥ；en-eng；成本 1.2；"+want) != 3 ||
				strings.Count(got, "目前沒有自動近音修正") != 1 {
				t.Fatal(got)
			}
		}
		check("必須換音（精確讀音讀不出來）")
		dir := t.TempDir()
		for name, line := range map[string]string{"lexicon.tsv": "分\tㄈㄣ\t1\n", "lm.tsv": "分\t1e-12\n"} {
			b, err := os.ReadFile(filepath.Join(toy, name))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, name), append(b, line...), 0600); err != nil {
				t.Fatal(err)
			}
		}
		args = append(args, "-data", dir)
		check("領先 19.0 ≥ 門檻 9.0")
	})
	t.Run("record-candidate-grid", func(t *testing.T) {
		for _, rows := range []string{"2", "4", "6"} {
			record := filepath.Join(t.TempDir(), "grid.jsonl")
			run(t, "g4\n:k Down\n:k PageDown\n1\n\n:q\n", "-candidate-layout", "grid", "-candidate-rows", rows, "-record", record)
			b, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), "-candidate-layout grid -candidate-rows "+rows+"\n") {
				t.Errorf("%s 排缺少重播參數：%s", rows, b)
			}
		}
	})
	t.Run("individual-halfwidth", func(t *testing.T) {
		record := filepath.Join(t.TempDir(), "symbols.jsonl")
		flags := []string{"-halfwidth-backslash", "-halfwidth-underscore", "-halfwidth-double-quote"}
		got := run(t, "ji3\\_\"<\n\n:q\n", append(flags, "-record", record)...)
		if !strings.Contains(got, `提交：我\_"，`) {
			t.Fatal(got)
		}
		b, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range flags {
			if !bytes.Contains(b, []byte(f)) {
				t.Errorf("重播說明沒有 %s", f)
			}
		}
	})
	// 倚天與拼音不必用標準注音的切字鍵，所有符號半形不應取消聲調選填。
	t.Run("toneless-all-symbols-halfwidth", func(t *testing.T) {
		for _, tc := range []struct{ layout, keys, want string }{
			{"eten", "xo\n\n:q\n", "提交：我"},
			{"xiaohe", "wo\n:q\n", "我｜"},
			{"pinyin", "wo \n:q\n", "提交：我"},
		} {
			args := []string{"-keyboard-layout", tc.layout, "-all-symbols-halfwidth"}
			if got := run(t, tc.keys, args...); strings.Contains(got, tc.want) {
				t.Errorf("%s 未開啟聲調選填：%s", tc.layout, got)
			}
			if got := run(t, tc.keys, append(args, "-toneless")...); !strings.Contains(got, tc.want) {
				t.Errorf("%s 應保留聲調選填：%s", tc.layout, got)
			}
		}
		const keys = "ji\n\n:q\n"
		if got := run(t, keys, "-toneless"); !strings.Contains(got, "提交：我") {
			t.Fatal(got)
		}
		if got := run(t, keys, "-toneless", "-all-symbols-halfwidth"); strings.Contains(got, "提交：我") {
			t.Fatalf("標準注音應暫停聲調選填：%s", got)
		}
	})
	t.Run("chinese-completion", func(t *testing.T) {
		record := filepath.Join(t.TempDir(), "completion.jsonl")
		got := run(t, "a86qi6\n:k Tab\n\n:q\n", "-chinese-completion=false", "-record", record)
		if !strings.Contains(got, "提交：麻婆") || strings.Contains(got, "豆腐") {
			t.Fatal(got)
		}
		if raw, err := os.ReadFile(record); err != nil || !bytes.Contains(raw, []byte("-chinese-completion=false")) {
			t.Fatalf("缺少重播設定 %v\n%s", err, raw)
		}
	})
	t.Run("auto-candidates", func(t *testing.T) {
		record := filepath.Join(t.TempDir(), "preview.jsonl")
		got := run(t, "ru/3\n:n 1\nji3\n\n:q\n", "-auto-candidates", "-record", record)
		if !strings.Contains(got, ":n ID 選字 · :x 收起") || !strings.Contains(got, "提交：警我") {
			t.Fatal(got)
		}
		if raw, err := os.ReadFile(record); err != nil || !bytes.Contains(raw, []byte("-auto-candidates")) {
			t.Fatalf("重播提示缺少自動候選設定：%s %v", raw, err)
		}
	})
	t.Run("right-accepts-rewrite", func(t *testing.T) {
		keys := "recieve\n:k Right\n\n:q\n"
		if got := run(t, keys, "-mixed-input"); !strings.Contains(got, "提交：recieve") {
			t.Fatal(got)
		}
		record := filepath.Join(t.TempDir(), "rewrite.jsonl")
		if got := run(t, keys, "-mixed-input", "-right-accepts-rewrite", "-record", record); !strings.Contains(got, "提交：receive") {
			t.Fatal(got)
		}
		if raw, err := os.ReadFile(record); err != nil || !bytes.Contains(raw, []byte("-right-accepts-rewrite")) {
			t.Fatalf("缺少重播設定 %v\n%s", err, raw)
		}
	})
	t.Run("record-and-save", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "資料.json")
		record := filepath.Join(dir, "keys.jsonl")
		original := []byte("{\"Format\":8,\"PhraseOrder\":[\"風景\",\"親子\"],\"Phrases\":{\"風景\":\"ㄈㄥ ㄐㄧㄥˇ\",\"親子\":\"ㄑㄧㄣ ㄗˇ\"}}\n")
		if err := os.WriteFile(file, original, 0600); err != nil {
			t.Fatal(err)
		}
		keys := ":learned\nfup y3ru/3\n:to 2\n:c 1\n:n 3\n\n:q\n"
		out := run(t, keys, "-user", file, "-record", record, "-candidate-layout", "grid", "-fuzzy", "en-eng")
		if !strings.Contains(out, "個人片語： 親子、風景") || !strings.Contains(out, "提交：親子丼") {
			t.Fatal(out)
		}
		saved, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var st struct {
			Format      int
			TimeSet     bool
			Uses, Bi    map[string]float64
			Readings    map[string]bool
			PhraseOrder []string
		}
		if err := json.Unmarshal(saved, &st); err != nil || st.Format != 8 || !st.TimeSet ||
			st.Uses["丼"] != 1 || st.Bi["親子\t丼"] != 0.25 || !st.Readings["丼\tㄐㄧㄥˇ"] ||
			!slices.Equal(st.PhraseOrder, []string{"風景", "親子"}) {
			t.Fatalf("個人片語或學習紀錄不符 %v\n%s", err, saved)
		}
		raw, err := os.ReadFile(record)
		if err != nil || !bytes.Contains(raw, []byte("-fuzzy en-eng")) {
			t.Fatalf("錄製 %v\n%s", err, raw)
		}
		replayDir := t.TempDir()
		src := filepath.Join(replayDir, "user.json")
		if err = os.WriteFile(src, original, 0600); err != nil {
			t.Fatal(err)
		}
		snaps := run(t, "", "-user", src, "-replay", record, "-candidate-layout", "grid", "-fuzzy", "en-eng")
		lines := strings.Split(strings.TrimSpace(snaps), "\n")
		var last struct{ Commit string }
		if len(lines) != 16 || !strings.Contains(lines[0], "-candidate-layout grid -candidate-rows 2") ||
			!strings.Contains(lines[1], "-fuzzy en-eng") || json.Unmarshal([]byte(lines[len(lines)-1]), &last) != nil || last.Commit != "親子丼" {
			t.Fatal(snaps)
		}
		after, err := os.ReadFile(src)
		if err != nil || !bytes.Equal(after, original) {
			t.Fatalf("重播改動個人檔 %v\n%s", err, after)
		}
		if files, err := os.ReadDir(replayDir); err != nil || len(files) != 1 {
			t.Fatalf("重播多寫入檔案 %v %v", files, err)
		}
	})
	t.Run("corrupt", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "user.json")
		if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binary, "-data", toy, "-user", file)
		cmd.Stdin = strings.NewReader("up e9 \n\n")
		if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("無法讀取個人資料")) {
			t.Fatalf("%v %s", err, out)
		}
		if after, err := os.ReadFile(file); err != nil || string(after) != "{" {
			t.Fatal("損毀檔被改寫")
		}
	})
}
