package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSequencesNative(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("請以 make test-native 執行更正操作序列測試")
	}
	path := filepath.Join(t.TempDir(), "cases.json")
	cases := `[
        {"id":"learn","steps":[
            {"reading":"ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ","want":"親子景"},
            {"select":{"at":2,"text":"丼"},"want":"親子丼"},
            {"request":{"type":"commit"},"want":"親子丼"},
            {"reading":"ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ","want":"親子丼"}
        ]},
        {"id":"cancel","no_learning":true,"steps":[
            {"reading":"ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ","want":"親子景"},
            {"select":{"at":2,"text":"丼"},"want":"親子丼"},
            {"request":{"type":"cancel"}}
        ]}
    ]`
	if err := os.WriteFile(path, []byte(cases), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runSequences("", "../../testdata/toy", path); err != nil {
		t.Fatal(err)
	}
}
