package neural

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/punct"
)

// 用與 TestNativePackageIntegration 同一份出貨套件。預期插入位置由 0.2.18 的 Python worker 產生。
func TestNativePunctPackageIntegration(t *testing.T) {
	worker, dir := os.Getenv("ZUIN_TEST_NEURAL_WORKER"), os.Getenv("ZUIN_TEST_PUNCT_PACKAGE")
	if worker == "" || dir == "" {
		t.Skip("requires ZUIN_TEST_NEURAL_WORKER and ZUIN_TEST_PUNCT_PACKAGE")
	}
	w, err := OpenPunct(PunctConfig{Worker: worker, Package: dir, Threads: 4, Timeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if !w.waitReady(10 * time.Second) {
		t.Fatalf("punctuation worker: %s (%s)", w.State(), w.Reason())
	}
	long := []rune(strings.Repeat("今天天氣真好我們一起去公園散步好不好如果你沒有時間我們也可以改天再約", 8))
	for _, c := range []struct {
		text   string
		commas []int
	}{
		{"我今天去台北明天回高雄你想一起來嗎", []int{6, 11}},
		{"這是網址https://example.org/台灣你好，後面還有中文", nil},
		{string(long[:129]), []int{6, 25, 40, 59, 74, 93, 108, 127}},
		{string(long[:256]), []int{6, 25, 40, 59, 74, 93, 108, 127, 142, 161, 176, 195, 210, 229, 244}},
	} {
		var want []punct.Edit
		for _, offset := range c.commas {
			want = append(want, punct.Edit{Offset: offset, Text: "，"})
		}
		got, err := w.Punctuate(c.text)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%d runes: got %v, %v, want %v", len([]rune(c.text)), got, err, want)
		}
	}
}

func punctHeader(t *testing.T, dir string) qselHeader {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	var m punctManifest
	json.Unmarshal(b, &m)
	h, err := checkQsel(filepath.Join(dir, ModelFile), kindPunct, m.Files["model.onnx"])
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func openTestPunct(t *testing.T, mode string, timeout time.Duration) (*PunctWorker, error) {
	dir := writePackage(t, kindPunct, nil)
	h := punctHeader(t, dir)
	w, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: timeout}, func() *exec.Cmd {
		return nativeChild(mode, h, len(PunctLabels))
	})
	if err == nil && !w.waitReady(10*time.Second) {
		t.Fatal("punct worker did not become ready")
	}
	return w, err
}

// 假 worker 在字表第奇數個字（天）之後給「，」0.9。
const punctText = "今天氣"

// 啟動在背景進行：開啟後立即可用，就緒前的提交照原文送出，不等待 Python 載入模型。
func TestPunctStartupDoesNotBlock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh to delay the fake worker")
	}
	dir := writePackage(t, kindPunct, nil)
	h := punctHeader(t, dir)
	started := time.Now()
	w, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: 200 * time.Millisecond}, func() *exec.Cmd {
		cmd := nativeChild("ok", h, len(PunctLabels))
		cmd.Args = append([]string{"sh", "-c", "sleep 1; exec \"$0\" \"$@\""}, cmd.Args...)
		cmd.Path = "/bin/sh"
		return cmd
	})
	if err != nil || time.Since(started) > 500*time.Millisecond {
		t.Fatalf("open blocked on worker startup: %v %v", err, time.Since(started))
	}
	if _, err = w.Punctuate(punctText); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("before ready the commit must go through unchanged: %v", err)
	}
	if state := w.State(); state != "loading" {
		t.Fatalf("background start must report loading: %s", state)
	}
	if !w.waitReady(10 * time.Second) {
		t.Fatal("worker never became ready")
	}
	if edits, err := w.Punctuate(punctText); err != nil || len(edits) != 1 {
		t.Fatalf("after ready: %v %v", edits, err)
	}
	if state := w.State(); state != "ready" {
		t.Fatalf("ready punct worker: %s", state)
	}
	w.Close()
	if state := w.State(); state != "closed" {
		t.Fatalf("closed punct worker: %s", state)
	}
}

func TestPunctStateReportsStartupFailure(t *testing.T) {
	dir := writePackage(t, kindPunct, nil)
	h := punctHeader(t, dir)
	w, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: 100 * time.Millisecond}, func() *exec.Cmd {
		return nativeChild("silent_exit", h, len(PunctLabels)) // 沒有 ready 握手，行程直接結束
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for deadline := time.Now().Add(5 * time.Second); w.State() != "fallback"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("failed background startup did not report fallback")
		}
	}
	if _, err := w.Punctuate(punctText); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("failed worker should preserve original text: %v", err)
	}
	if reason := w.Reason(); reason != ReasonFailed {
		t.Fatalf("startup failure reason: %q", reason)
	}
}

func TestPunctStateDetectsExitBeforeNextCommit(t *testing.T) {
	w, err := openTestPunct(t, "ok", 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	p := w.proc
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("punct worker did not exit")
	}
	if state := w.State(); state != "fallback" {
		t.Fatalf("exited punct worker still reported ready before next commit: %s", state)
	}
}

func TestPunctWorkerScoresAndFallsBack(t *testing.T) {
	w, err := openTestPunct(t, "ok", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	edits, err := w.Punctuate(punctText)
	if err != nil || len(edits) != 1 || edits[0].Offset != 2 || edits[0].Text != "，" {
		t.Fatalf("edits=%v err=%v", edits, err)
	}
	w.Close()

	w, err = openTestPunct(t, "timeout", 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // 逾時只放棄那一次，worker 留著（見 TestLateReplies）
		if _, err = w.Punctuate(punctText); !errors.Is(err, ErrTimeout) {
			t.Fatalf("timeout err=%v", err)
		}
	}
	if s := w.Stats(); s.Timeouts != 2 || s.Unavailable != 0 || w.proc.dead {
		t.Fatalf("stats %+v dead=%v", s, w.proc.dead)
	}
	w.Close()

	w, err = openTestPunct(t, "wrong_id", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Punctuate(punctText); err == nil {
		t.Fatal("mismatched reply id must be rejected")
	}
	w.Close()

	if _, err = OpenPunct(PunctConfig{Timeout: time.Second, Threads: 1}); err == nil {
		t.Fatal("timeout above 500ms must be rejected")
	}
}

// 套件契約：只跑雙向 encoder、標點類別要相同、窗口與門檻在範圍內；model.qsel 要是補標點的模型。
func TestPunctManifestContract(t *testing.T) {
	for name, fields := range map[string]map[string]any{
		"echo input":     {"input": "echo"},
		"no input field": {"input": nil},
		"labels":         {"labels": []string{"", "，"}},
		"threshold":      {"threshold": 1.0},
		"window":         {"window": 200},
		"stride":         {"stride": 0},
		"schema":         {"schema": "other"},
	} {
		dir := writePackage(t, kindPunct, fields)
		if _, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: 100 * time.Millisecond}, nil); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	dir := writePackage(t, kindPunct, nil)
	os.WriteFile(filepath.Join(dir, ModelFile), []byte("x"), 0o644)
	if _, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: 100 * time.Millisecond}, nil); err == nil {
		t.Error("damaged model.qsel accepted")
	}
	sel := writePackage(t, kindSelect, nil)
	dir = writePackage(t, kindPunct, nil)
	b, _ := os.ReadFile(filepath.Join(sel, ModelFile))
	os.WriteFile(filepath.Join(dir, ModelFile), b, 0o644)
	if _, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: 100 * time.Millisecond}, nil); err == nil {
		t.Error("selection model accepted as punctuation")
	}
}

// 可插入位置與以前的 punct_runtime.eligible_boundaries 逐位相同（答案由它產生）。
func TestEligibleBoundariesMatchPython(t *testing.T) {
	cases := []struct {
		text string
		want []bool
	}{
		{"我想吃飯", []bool{true, true, true, true}},
		{"看 https://example.com/路徑 再說", append(append([]bool{true}, make([]bool, 24)...), true, true)},
		{"請上WWW.Example.com網站看看", append([]bool{true}, make([]bool, 20)...)},
		{"www.", make([]bool, 4)},
		{"http://", make([]bool, 7)},
		{"我有3個蘋果", []bool{true, false, false, true, true, true}},
		{"今天\u3000天氣 好", []bool{true, true, false, true, true, false, true}},
		{"中文abc中文", []bool{true, false, false, false, false, true, true}},
		{"中文 ABC 中文", []bool{true, true, false, false, false, false, false, true, true}},
		{"測試，已有標點", []bool{true, false, false, true, true, true, true}},
		{"a中b", []bool{false, false, false}},
		{"中\x1c文", []bool{true, false, true}},
		{"x", []bool{false}},
		{"中文 é 中文", []bool{true, false, false, false, false, true, true}},
		{"𠀋𪚥字", []bool{true, true, true}},
	}
	for _, c := range cases {
		if got := eligibleBoundaries([]rune(c.text)); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.text, got, c.want)
		}
	}
}

func TestPunctWindowsAndEdits(t *testing.T) {
	for _, c := range []struct {
		n    int
		want []int
	}{{10, []int{0}}, {128, []int{0}}, {129, []int{0, 1}}, {200, []int{0, 64, 72}}, {256, []int{0, 64, 128}}} {
		if got := punctWindows(c.n, 128, 64); !slices.Equal(got, c.want) {
			t.Errorf("windows(%d) = %v, want %v", c.n, got, c.want)
		}
	}
	text := []rune("一本正經地說")
	p := func(label int, v float32) []float32 { r := make([]float32, 7); r[0] = 1 - v; r[label] = v; return r }
	probs := [][]float32{p(5, .9), p(1, .5), p(2, .7), p(3, .63), p(4, .99), p(1, .99)}
	allowed := []bool{true, true, true, false, true, true}
	got := punctEdits(text, allowed, probs, .63)
	// 開頭的數字之後不補頓號；未達門檻不補；不可插入的位置不補；段尾不補。
	want := []string{"3。", "5！"}
	var s []string
	for _, e := range got {
		s = append(s, fmt.Sprint(e.Offset)+e.Text)
	}
	if !slices.Equal(s, want) {
		t.Fatalf("edits %v, want %v", s, want)
	}
}

// 長文分窗：每個位置取離窗口邊緣最遠那一窗；全部窗口共用一次提交的時限。
func TestPunctLongTextUsesWindows(t *testing.T) {
	w, err := openTestPunct(t, "ok", 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	long := strings.Repeat(punctText, 70) // 210 字：三個窗口
	edits, err := w.Punctuate(long)
	if err != nil || len(edits) != 70 {
		t.Fatalf("long text: %d edits, %v", len(edits), err)
	}
	if _, err := w.Punctuate(strings.Repeat("今", punctMaxText+1)); err == nil {
		t.Fatal("text over the limit accepted")
	}
	if edits, err := w.Punctuate("abc"); err != nil || edits != nil {
		t.Fatalf("text without eligible boundaries: %v %v", edits, err)
	}
}
