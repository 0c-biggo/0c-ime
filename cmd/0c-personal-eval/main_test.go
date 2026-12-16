package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestPersonalEval(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行個人化評測")
	}
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(path(name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write("lexicon.tsv", "在\tㄗㄞˋ\t1\n式\tㄕˋ\t1\n是\tㄕˋ\t1\n")
	write("lm.tsv", "在\t0.2\n式\t0.01\n是\t0.1\n")
	if err := datapack.CompileTSV(dir, path("data")); err != nil {
		t.Fatal(err)
	}
	const initial = `{"Format":8,"Time":86400,"TimeSet":true,"Bi":{"在\t式":0.25},"Ctx":{"在":0.25}}`
	write("user", initial)
	write("later", `{"Format":8,"EvidenceByContext":{"<s>\t在":{"Updated":86401},"在\t是":{"Updated":86402},"在\t式":{"Updated":86400},"A\t是":{"Updated":86403}}}`)
	write("cases", "詞對\t在式\n重播\t在是\n略過\t無詞\n")
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"base", "在式", nil},
		{"prior", "在是", []string{"-type-prior", "100"}},
		{"decay", "在是", []string{"-advance-days", "120"}},
		{"prune", "在是", []string{"-prune", "-prune-share", "100", "-stats"}},
	} {
		args := []string{"-data", path("data"), "-user", path("user"), "-cases", path("cases"), "-future", path("user") + "," + path("later"), "-workers", "2", "-details", path(tc.name)}
		if err := run(append(args, tc.args...)); err != nil {
			t.Fatal(err)
		}
		d := json.NewDecoder(bytes.NewReader(read(tc.name)))
		for _, r := range []result{{Cat: "詞對", Want: "在式", Got: tc.want}, {Cat: "重播", Want: "在是", Got: tc.want}, {Cat: "future-pair", Want: "在是", Got: tc.want}, {Cat: "future-start", Want: "在", Got: "在"}} {
			var got result
			if err := d.Decode(&got); err != nil || got.Cat != r.Cat || got.Want != r.Want || got.Got != r.Got || got.Keys == 0 {
				t.Fatalf("%s 得到 %+v，預期 %+v %v", tc.name, got, r, err)
			}
		}
		if d.More() {
			t.Fatal("包含不可標音、非漢字或未更新的詞")
		}
	}
	if string(read("user")) != initial {
		t.Fatal("評測寫回個人資料")
	}
}

func TestRestoreWithoutClock(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行個人化評測")
	}
	e, err := nativeinput.OpenEvaluator("", "../../testdata/toy")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now, err := e.Restore([]byte(`{"Format":1}`), -1)
	if err != nil || now != 0 {
		t.Fatalf("未設定時間的存檔 %d %v", now, err)
	}
	data, err := e.Store()
	if err != nil || !bytes.Contains(data, []byte(`"TimeSet":false`)) {
		t.Fatalf("不應補入模擬時間 %v", err)
	}
}
