package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/update"
)

// 隔離安裝。替身只接受唯讀查詢，任何呼叫都會留下記號。
func TestInputSourceExport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	app := installedApp()
	tool := filepath.Join(app, "Contents/MacOS/0c")
	for _, dir := range []string{filepath.Dir(tool), basePath()} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(t.TempDir(), "called")
	t.Setenv("QUERY_MARKER", marker)
	t.Setenv("TEST_APP", app)
	data, _ := json.Marshal(healthy())
	write(tool, []byte(`#!/bin/sh
echo "$1" >> "$QUERY_MARKER"
[ "$#" -eq 2 ] && [ "$1" = --inspect-input-source ] && [ "$2" = "$TEST_APP" ] || exit 1
echo '`+string(data)+`'
`))
	install := func(version string) {
		t.Helper()
		write(filepath.Join(app, "Contents/Info.plist"), []byte(`<plist version="1.0"><dict><key>ZCBuildVersion</key><string>`+version+`</string></dict></plist>`))
		r := update.MacReceipt{Schema: 1, Product: "0c", App: update.MacApp, Active: true, Version: version, Files: map[string]string{}}
		for _, file := range []string{"Contents/MacOS/0c", "Contents/Info.plist"} {
			hash, err := update.Hash(filepath.Join(app, file))
			if err != nil {
				t.Fatal(err)
			}
			r.Files[file] = hash
		}
		b, _ := json.Marshal(r)
		write(receiptPath(), b)
	}
	previous := inputSourceCheck{Key: "0.2.18/12", Version: "0.2.18", Outcome: "ok"}
	saveInputSourceCheck(basePath(), previous)
	install("0.2.20")
	out := shellDiagnostics()
	live, _ := out["input_source_live"].(map[string]any)
	if live["version"] != "0.2.20" || !reflect.DeepEqual(live["sources"], healthy().Sources) ||
		!reflect.DeepEqual(out["input_source_check"], &previous) || !reflect.DeepEqual(loadInputSourceCheck(basePath()), &previous) {
		t.Fatalf("匯出應保留舊紀錄並另查目前的來源：%v %v %v", live, out["input_source_check"], out["app_check"])
	}
	write(tool, []byte("#!/bin/sh\necho modified >> \"$QUERY_MARKER\"\n"))
	if shellDiagnostics()["input_source_live"] != nil {
		t.Fatal("不可執行與收據不符的程式")
	}
	install("0.2.14")
	if shellDiagnostics()["input_source_live"] != nil {
		t.Fatal("舊版不認得查詢參數")
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "--inspect-input-source\n" {
		t.Fatalf("預期只查詢一次，得到 %q %v", b, err)
	}
}
