//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/vocab"
)

func compareValue(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && math.Abs(x-y) < 1e-9
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			u, ok := y[k]
			if !ok || !compareValue(v, u) {
				return false
			}
		}
		return true
	}
	return false
}

func decodeLines(t *testing.T, args, commands []string) []string {
	t.Helper()
	cmd := driver(t, "decode", args...)
	cmd.Stdin = strings.NewReader(strings.Join(commands, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("%v %s", err, stderr.String())
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(commands)+1 {
		t.Fatalf("回覆 %d 預期 %d", len(lines)-1, len(commands))
	}
	return lines
}

// 測資由移除前的 Go 引擎產生，每筆是 [輸入指令, 預期回覆]。記錄的是逐步結果，
// 不以 C 的輸出更新答案。個人檔只容許空欄位省略、JSON 排列及浮點尾數差異。
func fixedStore(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	normalizeStore(m)
	return m
}

func normalizeStore(m map[string]any) {
	for _, k := range []string{"PhraseOrder", "EmojiRecent", "SymbolRecent", "EmojiStats", "SymbolStats"} {
		if m[k] == nil {
			delete(m, k)
		}
	}
	if m["PaletteTab"] == "" {
		delete(m, "PaletteTab")
	}
}

func loadRecorded(name string, out any) error {
	f, err := os.Open(filepath.Join("testdata", "replay", name+".json.gz"))
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	raw, err := io.ReadAll(z)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

type recordedTrace struct {
	Case  string
	Files map[string][]byte
	Pack  bool
	Steps [][2]string
}

func (r recordedTrace) run(t *testing.T) {
	t.Helper()
	r.runInTempDir(t)
}

func (r recordedTrace) runInTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var args []string
	if r.Pack {
		dir, _ = dataFixture(t)
		args = []string{"--data", dir}
	} else if _, ok := r.Files["lex"]; ok {
		args = []string{filepath.Join(dir, "lm"), filepath.Join(dir, "lex")}
	} else {
		args = modelFiles(t, dir)
	}
	r.play(t, dir, args)
	return dir
}

func (r recordedTrace) play(t *testing.T, dir string, args []string) {
	t.Helper()
	for name, body := range r.Files {
		if !filepath.IsLocal(name) || name != filepath.Base(name) {
			t.Fatalf("測資檔名無效 %q", name)
		}
		dataWrite(t, dir, name, body)
	}
	commands := make([]string, len(r.Steps))
	for i, step := range r.Steps {
		commands[i] = strings.ReplaceAll(step[0], "$DIR/", dir+string(filepath.Separator))
	}
	lines := decodeLines(t, args, commands)
	for i, step := range r.Steps {
		got, want := lines[i+1], step[1]
		if got == want {
			continue
		}
		if strings.HasPrefix(step[0], "savecustom\t") {
			checkCustomSave(t, i, got, want)
			continue
		}
		if strings.HasPrefix(step[0], "w\t") && compareValue(fixedStore(t, want), fixedStore(t, got)) {
			continue
		}
		t.Fatalf("第 %d 筆 %q，預期 %.480q，收到 %.480q", i+1, commands[max(0, i-5):i+1], want, got)
	}
}

func recordedCases(t *testing.T, suite string) []recordedTrace {
	t.Helper()
	var cases map[string][]recordedTrace
	if err := loadRecorded(suite, &cases); err != nil {
		t.Fatal(err)
	}
	return cases[t.Name()]
}

func checkRecorded(t *testing.T, suite string, count int) {
	t.Helper()
	traces := recordedCases(t, suite)
	total := 0
	for _, trace := range traces {
		total += len(trace.Steps)
		if trace.Case == "" {
			trace.run(t)
		} else {
			t.Run(trace.Case, trace.run)
		}
	}
	if total != count {
		t.Fatalf("預期 %d 筆，讀到 %d 筆", count, total)
	}
}

// 共享模式、預設英文及 Caps Lock 的八種組合。固定亂數種子 415，每組交錯操作三個輸入框 350 次。
func TestEngineBoxes(t *testing.T) { checkRecorded(t, "basic", 9080) }

// 六種組字狀態，各自核對立即切回、查詢狀態、選字、舊版要求、輸入字母、移動、提交及模式切換。
func TestEngineRestore(t *testing.T) { checkRecorded(t, "basic", 483) }

// 英文詞確認、跨日衰減與遺忘。
func TestHabitsEnglish(t *testing.T) { checkRecorded(t, "basic", 51) }

// 代名詞偏好、提示詞與撤銷。
func TestHabitsPronouns(t *testing.T) { checkRecorded(t, "basic", 231) }

// 提交、暫停、私密、失焦、撤銷與取消，逐次核對補標點呼叫數和學習結果。
func TestPunctCommit(t *testing.T) { checkRecorded(t, "basic", 58) }

// 大千、倚天與許氏的逐鍵組字、候選和存檔。
func TestSession(t *testing.T) { checkRecorded(t, "basic", 331) }

func checkCustomSave(t *testing.T, index int, got, want string) {
	t.Helper()
	v, err := vocab.Load(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := v.Save(&b); err != nil {
		t.Fatal(err)
	}
	if b.String() != want {
		i := 0
		for i < b.Len() && i < len(want) && b.Bytes()[i] == want[i] {
			i++
		}
		t.Fatalf("第 %d 筆詞庫差異 %d C %.280s Go %.280s", index, i, b.String()[max(0, i-60):], want[max(0, i-60):])
	}
}

type fixedReplay struct {
	t *testing.T
	recordedTrace
}

func newReplay(t *testing.T) *fixedReplay {
	return &fixedReplay{t: t, recordedTrace: recordedTrace{Files: map[string][]byte{}}}
}

func (r *fixedReplay) add(command, expected string) {
	r.Steps = append(r.Steps, [2]string{command, expected})
}

func (r *fixedReplay) run() {
	r.t.Helper()
	r.recordedTrace.run(r.t)
}

func customReplay(t *testing.T, entries []lexicon.Entry, uni map[string]float64, bi map[[2]string]float64) *fixedReplay {
	t.Helper()
	lex, err := lexicon.Build(entries)
	if err != nil {
		t.Fatal(err)
	}
	sys, err := lm.BuildCompact(uni, bi)
	if err != nil {
		t.Fatal(err)
	}
	r := newReplay(t)
	r.Files["lm"] = sys.Encode()
	r.Files["lex"] = lex.Encode()
	return r
}
