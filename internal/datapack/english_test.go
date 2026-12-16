package datapack_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func toyWithEnglish(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"lexicon.tsv", "lm.tsv"} {
		b, err := os.ReadFile(filepath.Join("../../testdata/toy", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// 桌面出貨的詞頻英文包（格式 2，#358）。
	if err := englishpack.CompileRanked("../../data/english", filepath.Join(dir, "english")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func keyboardPack(t testing.TB) string {
	t.Helper()
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行 C 鍵盤回歸")
	}
	return toyWithEnglish(t)
}

func openKeyboard(t testing.TB, dir string) *nativeinput.Evaluator {
	t.Helper()
	e, err := nativeinput.OpenEvaluator("", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	})
	return e
}

// 同一組測試換輸入框時保留已提交的學習，與桌面開新欄位相同。
func startSession(t *testing.T, e *nativeinput.Evaluator, mixed, autocomplete bool) func(proto.Request) proto.Snapshot {
	t.Helper()
	store, err := e.Store()
	if err != nil {
		t.Fatal(err)
	}
	opts := nativeinput.Options{Layout: "standard", MixedInput: mixed, EnglishAutocomplete: autocomplete}
	if err := e.RestoreKeyboard(opts, store); err != nil {
		t.Fatal(err)
	}
	return func(r proto.Request) proto.Snapshot {
		t.Helper()
		v := e.Do(r)
		if err := e.Err(); err != nil {
			t.Fatal(err)
		}
		return v
	}
}

var corrections = []struct{ typed, want string }{{"recieve", "receive"}, {"configuraton", "configuration"}, {"notifcation", "notification"}, {"zoolgoy", "zoology"}}

func TestFullEnglishPackValidSpellings(t *testing.T) {
	dir := toyWithEnglish(t)
	e, err := datapack.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if e.English.Len() < 80000 || e.EnglishPack == "" {
		t.Fatal("full English pack not loaded")
	}
	for _, word := range []string{"up", "color", "colour", "organize", "organise", "notification", "configuration", "zoology"} {
		if !e.English.Has(word) || len(e.English.Corrections(word, 3)) > 0 {
			t.Fatalf("valid spelling %s unrecognized", word)
		}
	}
	for _, tc := range corrections {
		got := e.English.Corrections(tc.typed, 3)
		if len(got) == 0 || got[0].Text != tc.want {
			t.Fatalf("%s: %+v", tc.typed, got)
		}
	}
}

func TestFullEnglishPackMixedInputAndValidSpellings(t *testing.T) {
	e := openKeyboard(t, keyboardPack(t))
	for _, tc := range []struct{ keys, want string }{{"ji3hellot ", "我hello吃"}, {"helloji3", "hello我"}, {"aji3", "a我"}, {"Iji3", "I我"}, {"a ", "a "}, {"I ", "I "}, {"t ", "吃"}, {"https://example.com/a?q=1", "https://example.com/a?q=1"}, {"foo_bar123", "foo_bar123"}} {
		do := startSession(t, e, true, false)
		for _, k := range tc.keys {
			do(proto.Request{Type: proto.Key, Key: string(k)})
		}
		if snap := do(proto.Request{Type: proto.Commit}); snap.Commit != tc.want {
			t.Fatalf("%q => %+v; want %s", tc.keys, snap, tc.want)
		}
	}
	for _, tc := range corrections {
		do := startSession(t, e, true, false)
		for _, k := range tc.typed {
			do(proto.Request{Type: proto.Key, Key: string(k)})
		}
		accepted := do(proto.Request{Type: proto.Key, Key: proto.KeyTab})
		if accepted.Text() != tc.want {
			t.Fatalf("full pack suggestion: %+v", accepted)
		}
		restored := do(proto.Request{Type: proto.Key, Key: proto.KeyBackspace})
		if restored.Text() != tc.typed {
			t.Fatalf("full pack undo: %+v", restored)
		}
		committed := do(proto.Request{Type: proto.Commit})
		if committed.Commit != tc.typed {
			t.Fatalf("raw spelling lost: %+v", committed)
		}
		store, err := e.Store()
		if err != nil {
			t.Fatal(err)
		}
		var st struct{ Uni map[string]float64 }
		if err := json.Unmarshal(store, &st); err != nil {
			t.Fatal(err)
		}
		if st.Uni[tc.typed] != 0 || st.Uni[tc.want] != 0 {
			t.Fatal("English contaminated Chinese learning")
		}
	}
	do := startSession(t, e, false, false)
	var last proto.Snapshot
	for _, k := range "hello" {
		last = do(proto.Request{Type: proto.Key, Key: string(k)})
	}
	if last.Text() != "ㄍㄟ" || do(proto.Request{Type: proto.Commit}).Commit != "" {
		t.Fatal("off switch ignored with full pack")
	}
}

func TestFullEnglishPackKeepsFirstToneChinese(t *testing.T) {
	e := openKeyboard(t, keyboardPack(t))
	for _, mixed := range []bool{false, true} {
		do := startSession(t, e, mixed, false)
		do(proto.Request{Type: proto.Key, Key: "u"})
		if snap := do(proto.Request{Type: proto.Key, Key: "p"}); snap.Text() != "ㄧㄣ" || snap.SuggestionEdit != nil {
			t.Fatalf("mixed=%v pending: %+v", mixed, snap)
		}
		do(proto.Request{Type: proto.Key, Key: " "})
		snap := do(proto.Request{Type: proto.Candidates, Length: 1})
		found := false
		if snap.Candidates != nil {
			for _, item := range snap.Candidates.Items {
				if item.Text == "音" {
					found = true
					do(proto.Request{Type: proto.Select, Index: item.ID})
					break
				}
			}
		}
		if !found {
			t.Fatalf("mixed=%v missing 音: %+v", mixed, snap)
		}
		if snap = do(proto.Request{Type: proto.Commit}); snap.Commit != "音" {
			t.Fatalf("mixed=%v commit: %+v", mixed, snap)
		}
		// A user-selected English spelling still resolves the identical keys.
		if mixed {
			do(proto.Request{Type: proto.Key, Key: "u"})
			do(proto.Request{Type: proto.Key, Key: "p"})
			snap = do(proto.Request{Type: proto.Candidates})
			if snap.Candidates == nil || snap.Candidates.Items[0].Text != "up" {
				t.Fatalf("missing raw English: %+v", snap)
			}
			do(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[0].ID})
			do(proto.Request{Type: proto.Key, Key: " "})
			if snap = do(proto.Request{Type: proto.Commit}); snap.Commit != "up " {
				t.Fatalf("explicit English commit: %+v", snap)
			}
		}
	}
}

func TestFullEnglishPackEnglishModeTabCompletionAndCorrection(t *testing.T) {
	e := openKeyboard(t, keyboardPack(t))
	for _, tc := range []struct{ typed, want string }{
		{"hel", "help"}, {"recieve", "receive"}, {"teh", "the"}, {"iphone", "iPhone"}, {"monday", "Monday"},
		{"configuraton", "configuration"}, {"notifcation", "notification"},
		{"RECIEVE", "RECEIVE"}, {"Recieve", "Receive"},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			do := startSession(t, e, true, true)
			do(proto.Request{Type: proto.Mode, On: true})
			var snap proto.Snapshot
			for _, k := range tc.typed {
				snap = do(proto.Request{Type: proto.Key, Key: string(k)})
			}
			if snap.Text() != tc.typed || snap.Candidates == nil || len(snap.Candidates.Items) > 6 {
				t.Fatalf("raw word or bounded candidates lost: %+v", snap)
			}
			// Some real-pack prefixes have valid longer completions. Move to the
			// correction with the same arrow-key protocol used by platform shells.
			index := -1
			for i, c := range snap.Candidates.Items {
				if c.Text == tc.want {
					index = i
					break
				}
			}
			if index < 0 {
				t.Fatalf("shipped pack has no requested suggestion %q: %+v", tc.want, snap.Candidates)
			}
			for range index {
				do(proto.Request{Type: proto.Key, Key: proto.KeyDown})
			}
			if snap = do(proto.Request{Type: proto.Key, Key: proto.KeyTab}); snap.Text() != tc.want || !snap.Handled {
				t.Fatalf("Tab acceptance: %+v", snap)
			}
			if snap = do(proto.Request{Type: proto.Key, Key: proto.KeyEscape}); snap.Text() != tc.typed {
				t.Fatalf("Escape undo: %+v", snap)
			}
			if snap = do(proto.Request{Type: proto.Key, Key: proto.KeyEnter}); snap.Commit != tc.typed || !snap.Handled {
				t.Fatalf("literal commit; Enter stays in the IME (#235): %+v", snap)
			}
		})
	}
}

// #59: a complete English word keeps its space even when its last keys spell
// a first-tone syllable after a shorter English word (hell+o → ㄟ).
func TestFullEnglishPackKeepsCompleteWordSpace(t *testing.T) {
	dir := keyboardPack(t)
	f, err := os.OpenFile(filepath.Join(dir, "lexicon.tsv"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"欸\tㄟ\t1", "婀\tㄜ\t1", "斯\tㄙ\t1", "一\tㄧ\t1", "窩\tㄨㄛ\t1"} {
		if _, err = f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	e := openKeyboard(t, dir)
	for _, tc := range []struct{ keys, text, want string }{
		{"hello ", "hello ", "hello "}, {"thank you ", "thank you ", "thank you "},
		{"open the door ", "open the door ", "open the door "}, {"see you ", "see you ", "see you "},
		{"up ", "因", "因"}, {"helloji ", "hello窩", "hello窩"}, {"ji3helloji3", "我hello我", "我hello我"},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			do := startSession(t, e, true, false)
			var snap proto.Snapshot
			for _, k := range tc.keys {
				snap = do(proto.Request{Type: proto.Key, Key: string(k)})
			}
			if snap.Text() != tc.text {
				t.Fatalf("composition: %q want %q", snap.Text(), tc.text)
			}
			if snap = do(proto.Request{Type: proto.Key, Key: proto.KeyEnter}); snap.Commit != tc.want {
				t.Fatalf("Enter: %+v, want %q", snap, tc.want)
			}
		})
	}
}

func TestEnglishPackIntegrityAndSealedLoading(t *testing.T) {
	dir := toyWithEnglish(t)
	manifest, _ := os.ReadFile(filepath.Join(dir, "english/manifest.json"))
	plain, _ := os.ReadFile(filepath.Join(dir, "english/words.bin"))
	sealed, err := datapack.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "english/words.bin"), sealed, 0600)
	e, err := datapack.Open(dir)
	if err != nil || !e.English.Has("configuration") {
		t.Fatalf("sealed English load: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "english/manifest.json")); !bytes.Equal(manifest, after) {
		t.Fatal("English manifest changed at runtime")
	}
	sealed[len(sealed)-1] ^= 1
	os.WriteFile(filepath.Join(dir, "english/words.bin"), sealed, 0600)
	if _, err := datapack.Open(dir); err == nil {
		t.Fatal("corrupt English pack silently accepted")
	}
	os.RemoveAll(filepath.Join(dir, "english"))
	e, err = datapack.Open(dir)
	if err != nil || e.English.Len() != 104 || e.EnglishPack != "" {
		t.Fatalf("legacy pack fallback: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "english"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := datapack.Open(dir); err != nil {
		t.Fatalf("empty directory after rollback must be compatible: %v", err)
	}
}

func TestFullEnglishStoreRestore(t *testing.T) {
	e := openKeyboard(t, keyboardPack(t))
	opts := nativeinput.Options{Layout: "standard", MixedInput: true, EnglishAutocomplete: true}
	if err := e.RestoreKeyboard(opts, fullEnglishStore(t)); err != nil {
		t.Fatal(err)
	}
	raw, err := e.Store()
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Time    int64
		English map[string]struct {
			Text    string
			Updated int64
		}
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if st.Time != 103*86400 || len(st.English) != 1024 {
		t.Fatalf("時鐘 %d，英文 %d 筆", st.Time, len(st.English))
	}
	for key, v := range st.English {
		if key != v.Text || v.Updated != 102*86400 {
			t.Fatalf("%s %+v", key, v)
		}
	}
	if _, _, err := e.Timed(proto.Request{Type: proto.Mode, On: true}); err != nil {
		t.Fatal(err)
	}
	for _, k := range "project" {
		e.Do(proto.Request{Type: proto.Key, Key: string(k)})
	}
	snap := e.Do(proto.Request{Type: proto.Key, Key: proto.KeyTab})
	if e.Err() != nil || snap.Text() != "project_0000" {
		t.Fatalf("未使用個人補全 %+v %v", snap, e.Err())
	}
}
