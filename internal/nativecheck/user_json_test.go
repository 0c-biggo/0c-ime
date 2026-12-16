//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// 個人檔的更正序號超過 2^53，連巢狀欄位也要保留整數精度。
// 只正規化省略的空欄位與兩種編碼器對整數值的 0 / 0.0 表示。
func storeSnapshot(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if !json.Valid([]byte(raw)) || d.Decode(&m) != nil || m == nil {
		t.Fatalf("無效的個人檔 %.160s", raw)
	}
	normalizeStore(m)
	var normalize func(map[string]any)
	normalize = func(obj map[string]any) {
		for k, v := range obj {
			switch x := v.(type) {
			case json.Number:
				obj[k] = json.Number(strings.TrimSuffix(x.String(), ".0"))
			case map[string]any:
				if x["Cues"] == nil {
					delete(x, "Cues")
				}
				normalize(x)
			}
		}
	}
	normalize(m)
	return m
}

// 讀取 Go 舊檔，交錯執行學習、衰減、遺忘、復原與重載。
// 每次 W 都由驅動程式核對實際存檔，再比對完整內容。
func TestUserJSON(t *testing.T) {
	var trace struct {
		Files map[string][]byte
		Extra string
		Steps [][2]string
	}
	if err := loadRecorded("user", &trace); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "個人 資料'𠀀")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	args := modelFiles(t, dir)
	for name, data := range trace.Files {
		if !filepath.IsLocal(name) || name != filepath.Base(name) {
			t.Fatalf("測資檔名無效 %q", name)
		}
		dataWrite(t, dir, name, data)
	}
	commands := make([]string, len(trace.Steps))
	protected := map[string][]byte{}
	for i, step := range trace.Steps {
		fields := strings.Split(step[0], "\t")
		if len(fields) != 3 {
			t.Fatalf("指令格式錯誤 %q", step[0])
		}
		switch fields[0] {
		case "J":
			if fields[2] == "1" || fields[2] == "2" {
				file := strings.TrimPrefix(fields[1], "$DIR/")
				protected[file] = trace.Files[file]
			}
		case "!":
			protected[strings.TrimPrefix(fields[2], "$DIR/")] = trace.Files[strings.TrimPrefix(fields[1], "$DIR/")]
		}
		commands[i] = strings.ReplaceAll(step[0], "$DIR/", dir+string(filepath.Separator))
		commands[i] = strings.ReplaceAll(commands[i], "$DIR\t", dir+"\t")
	}
	lines := decodeLines(t, args, commands)
	stores := 0
	for i, step := range trace.Steps {
		if !strings.HasPrefix(step[0], "W\t") {
			if lines[i+1] != step[1] {
				t.Fatalf("%q 收到 %q", step[0], lines[i+1])
			}
			continue
		}
		stores++
		got, want := storeSnapshot(t, lines[i+1]), storeSnapshot(t, step[1])
		if !reflect.DeepEqual(got, want) {
			for k, v := range want {
				if !reflect.DeepEqual(v, got[k]) {
					t.Fatalf("第 %d 筆 %q 的 %s，預期 %v，收到 %v", i, commands[i-1], k, v, got[k])
				}
			}
			t.Fatalf("第 %d 筆多出欄位 %v", i, got)
		}
	}
	if len(commands) != 102 || stores != 44 || len(protected) != 11 {
		t.Fatalf("指令 %d、存檔 %d、保護檔 %d", len(commands), stores, len(protected))
	}
	raw := dataRead(t, dir, trace.Extra)
	var extra struct{ FutureExtra struct{ List []any } }
	if json.Unmarshal(raw, &extra) != nil || !reflect.DeepEqual(extra.FutureExtra.List, []any{float64(1), "保留", false}) {
		t.Fatalf("未保留其他欄位 %s", raw)
	}
	for name, raw := range protected {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(b, raw) {
			t.Fatalf("受保護檔案 %s 被改寫 %v", name, err)
		}
	}
	entriesOnDisk, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entriesOnDisk {
		if strings.Contains(e.Name(), ".json.") {
			t.Fatalf("未清理暫存檔 %s", e.Name())
		}
		if strings.HasSuffix(e.Name(), ".json") && runtime.GOOS != "windows" {
			info, err := e.Info()
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("檔案權限錯誤 %s %v", e.Name(), err)
			}
		}
	}
}
