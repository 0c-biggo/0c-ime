//go:build zigen

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/tables"
)

const sampleTable = "%cname 測試碼表\n%chardef begin\na 天\nab 地\nab 人\nabc 山\nc 水\n%chardef end\n"

// tablesFixture 換掉平台函式與引擎交接，calls 依序記下做了哪些事。
type tablesFixture struct {
	calls []string
	added map[string]bool
	file  string // 可以匯入的碼表
}

func newTablesFixture(t *testing.T) *tablesFixture {
	t.Helper()
	isolatedHome(t)
	f := &tablesFixture{added: map[string]bool{}, file: filepath.Join(t.TempDir(), "my.cin")}
	if err := os.WriteFile(f.file, []byte(sampleTable), 0o600); err != nil {
		t.Fatal(err)
	}
	list, add, remove, apply, installed, client := listInputMethodsFn, addInputMethodFn, removeInputMethodFn, applyTablesFn, installedTableFn, tablesHTTPClient
	t.Cleanup(func() {
		listInputMethodsFn, addInputMethodFn, removeInputMethodFn, applyTablesFn, installedTableFn, tablesHTTPClient = list, add, remove, apply, installed, client
	})
	listInputMethodsFn = func() (map[string]bool, error) { return f.added, nil }
	addInputMethodFn = func(kind string) (string, error) {
		f.calls = append(f.calls, "add "+kind)
		f.added[kind] = true
		return "請按「允許」", nil
	}
	removeInputMethodFn = func(kind string) (string, error) {
		f.calls = append(f.calls, "remove "+kind+" "+tables.Read(basePath(), kind).State)
		delete(f.added, kind)
		return "", nil
	}
	applyTablesFn = func(string) applyView {
		f.calls = append(f.calls, "apply")
		return applyView{Requested: true, State: applyApplied}
	}
	installedTableFn = func() installedTable { return installedTable{} }
	return f
}

func (f *tablesFixture) run(t *testing.T, args ...string) (map[string]any, error) {
	t.Helper()
	f.calls = nil
	out, err := captureStdout(t, func() error { return run(append([]string{"tables"}, args...)) })
	var doc map[string]any
	if e := json.Unmarshal([]byte(out), &doc); e != nil {
		t.Fatalf("%v：輸出不是一份 JSON：%v %q", args, e, out)
	}
	if (err == nil) != (doc["ok"] == true) || err != nil && !errors.Is(err, errReported) {
		t.Fatalf("%v：%v %v", args, err, doc)
	}
	return doc, err
}

func (f *tablesFixture) expectCalls(t *testing.T, want ...string) {
	t.Helper()
	if strings.Join(f.calls, "，") != strings.Join(want, "，") {
		t.Fatalf("做了 %q，要 %q", f.calls, want)
	}
}

func message(doc map[string]any) (code, text string) {
	e, _ := doc["error"].(map[string]any)
	code, _ = e["code"].(string)
	text, _ = e["message"].(string)
	return code, text
}

func TestZigenTablesQuery(t *testing.T) {
	f := newTablesFixture(t)
	doc, _ := f.run(t)
	want := map[string]any{"schema": 1.0, "ok": true, "installed": map[string]any{"supported": false},
		"tables": []any{map[string]any{"kind": "lingmi", "state": "none"}, map[string]any{"kind": "table", "state": "none"}}}
	if !reflect.DeepEqual(doc, want) {
		t.Fatalf("有 %v\n要 %v", doc, want)
	}
	if err := tables.Save(basePath(), "table", []byte("壞掉")); err != nil {
		t.Fatal(err)
	}
	doc, _ = f.run(t)
	if got := doc["tables"].([]any)[1].(map[string]any); got["state"] != "broken" || got["detail"] == "" {
		t.Fatal(got)
	}
	f.expectCalls(t)
}

func TestZigenTablesImportFile(t *testing.T) {
	f := newTablesFixture(t)
	doc, _ := f.run(t, "import", "table", "--file", f.file)
	f.expectCalls(t, "apply", "add table") // 引擎先讀得到新的碼表，才加入清單
	got := doc["tables"].([]any)[1].(map[string]any)
	if got["state"] != "ready" || got["title"] != "測試碼表" || got["file"] != "my.cin" || got["chars"] != 5.0 || got["source"] != "file" || got["imported_at"] == "" {
		t.Fatal(got)
	}
	if doc["note"] != "請按「允許」" || doc["add_error"] != nil || !reflect.DeepEqual(doc["apply"], map[string]any{"requested": true, "state": "applied"}) {
		t.Fatal(doc)
	}
	if m := doc["input_methods"].([]any)[5]; !reflect.DeepEqual(m, method("table", "靈犀自訂碼表", true)) {
		t.Fatal(m)
	}

	// 已經有碼表：換掉就好，不再加入。使用者可能自己從清單拿掉了。
	doc, _ = f.run(t, "import", "table", "--file", f.file)
	f.expectCalls(t, "apply")
	if doc["input_methods"] != nil || doc["note"] != nil || doc["apply"] == nil {
		t.Fatal(doc)
	}

	// 失敗時原有的碼表、清單與引擎都不動。
	bad := filepath.Join(t.TempDir(), "bad.cin")
	if err := os.WriteFile(bad, []byte("不是碼表"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := tables.Read(basePath(), "table")
	doc, _ = f.run(t, "import", "table", "--file", bad)
	if code, text := message(doc); code != codeIO || text != "讀不懂這個檔案，請選 .cin。" {
		t.Fatal(doc)
	}
	f.expectCalls(t)
	if after := tables.Read(basePath(), "table"); after != before {
		t.Fatalf("%+v", after)
	}

	// 壞掉的碼表等於沒有。
	if err := tables.Save(basePath(), "table", nil); err != nil {
		t.Fatal(err)
	}
	f.run(t, "import", "table", "--file", f.file)
	f.expectCalls(t, "apply", "add table")
}

// 加入清單失敗、或加入後查不到清單，都不算匯入失敗。
func TestZigenTablesImportAddError(t *testing.T) {
	f := newTablesFixture(t)
	addInputMethodFn = func(string) (string, error) { return "", errors.New("加不進去") }
	doc, _ := f.run(t, "import", "lingmi", "--file", f.file)
	if doc["add_error"] != "加不進去" || doc["note"] != nil || len(doc["input_methods"].([]any)) != 6 || tables.Read(basePath(), "lingmi").State != "ready" {
		t.Fatal(doc)
	}
	if err := tables.Delete(basePath(), "lingmi"); err != nil {
		t.Fatal(err)
	}
	addInputMethodFn = func(string) (string, error) { return "", nil }
	listInputMethodsFn = func() (map[string]bool, error) { return nil, errors.New("查不到") }
	doc, _ = f.run(t, "import", "lingmi", "--file", f.file)
	if doc["add_error"] != "查不到" || doc["note"] != "" || doc["input_methods"] != nil {
		t.Fatal(doc)
	}
}

func TestZigenTablesImportURL(t *testing.T) {
	f := newTablesFixture(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.UserAgent(), "0c-zigen-update/") {
			t.Errorf("User-Agent：%q", r.UserAgent())
		}
		if r.URL.Path != "/private/my.cin" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(sampleTable))
	}))
	defer server.Close()
	tablesHTTPClient = server.Client
	doc, _ := f.run(t, "import", "lingmi", "--url", server.URL+"/private/my.cin?key=秘密")
	got := doc["tables"].([]any)[0].(map[string]any)
	if got["state"] != "ready" || got["source"] != "url" || got["file"] != "my.cin" {
		t.Fatal(got)
	}
	// 網址不留在碼表檔裡。
	if b, err := os.ReadFile(tables.Path(basePath(), "lingmi")); err != nil || strings.Contains(string(b), "private") || strings.Contains(string(b), "127.0.0.1") {
		t.Fatal(err)
	}
	doc, _ = f.run(t, "import", "lingmi", "--url", server.URL+"/secret")
	if code, text := message(doc); code != codeIO || text != "這個網址沒有檔案（404），請檢查網址。" {
		t.Fatal(doc)
	}
}

func TestZigenTablesImportInstalled(t *testing.T) {
	f := newTablesFixture(t)
	doc, _ := f.run(t, "import", "lingmi", "--installed")
	if code, text := message(doc); code != codeIO || !strings.Contains(text, "找不到已安裝") {
		t.Fatal(doc)
	}
	installedTableFn = func() installedTable { return installedTable{Supported: true, Path: f.file} }
	doc, _ = f.run(t, "import", "lingmi", "--installed")
	if got := doc["tables"].([]any)[0].(map[string]any); got["source"] != "installed" || got["file"] != "liu-uni.tab" {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(doc["installed"], map[string]any{"supported": true, "path": f.file}) {
		t.Fatal(doc["installed"])
	}
}

func TestZigenTablesFindInstalled(t *testing.T) {
	root := t.TempDir() + string(filepath.Separator)
	env := map[string]string{"ProgramFiles": root + "pf", "ProgramFiles(x86)": root + "x86", "WINDIR": root + "win"}
	getenv := func(name string) string { return env[name] }
	if got := findInstalledTable("windows", getenv); got != (installedTable{Supported: true}) {
		t.Fatal(got)
	}
	// 後面的先放：每次都要換成順序更前面的。
	for _, path := range []string{`win\System32\`, `win\SysWOW64\`, `x86\BoshiamyTIP\`, `pf\BoshiamyTIP\`} {
		path = root + path + "liu-uni.tab"
		if runtime.GOOS == "windows" { // 其他平台上「\」只是檔名的一部分
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := findInstalledTable("windows", getenv); got != (installedTable{Supported: true, Path: path}) {
			t.Fatalf("%+v，要 %s", got, path)
		}
	}
	if got := findInstalledTable("linux", getenv); got != (installedTable{}) {
		t.Fatal(got)
	}
	// 這台 Mac 可能真的裝了，只看有沒有支援。
	if got := findInstalledTable("darwin", getenv); !got.Supported {
		t.Fatal(got)
	}
}

func TestZigenTablesFindInstalledMac(t *testing.T) {
	system, home := t.TempDir(), t.TempDir()
	dirs := []string{system, filepath.Join(home, "Library/Input Methods")}
	const inside = "Contents/Resources/Modules/IMBoshiamy.bundle/Contents/Resources/liu-uni.tab"
	put := func(parts ...string) string {
		t.Helper()
		path := filepath.Join(parts...)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	expect := func(step, want string) {
		t.Helper()
		if got := findMacTable(dirs); got != want {
			t.Fatalf("%s：找到 %q，要 %q", step, got, want)
		}
	}
	expect("都沒有", "")
	// 別的輸入法、同名的檔案、App 裡同名的目錄與太深的都不算。
	put(system, "Other.app", inside)
	put(system, "liu-uni.tab")
	put(system, "Boshiamy.txt")
	put(system, "Boshiamy.app/Contents/Resources/liu-uni.tab/readme")
	put(system, "Boshiamy.app", strings.Repeat("d/", macTableDepth), "liu-uni.tab")
	expect("不是碼表", "")
	// 連到 App 外面的不跟著走。
	outside := t.TempDir()
	target := put(outside, "Boshiamy.app", inside)
	for link, to := range map[string]string{
		"Boshiamy Link.app":                    filepath.Join(outside, "Boshiamy.app"),
		"Boshiamy.app/Contents/Resources/link": filepath.Dir(target),
		"Boshiamy.app/Contents/liu-uni.tab":    target,
	} {
		if err := os.Symlink(to, filepath.Join(system, link)); err != nil {
			t.Skip(err) // Windows 沒有權限建立連結
		}
	}
	expect("符號連結", "")

	path := put(dirs[1], "Boshiamy X2.app/Contents/Resources/liu-uni.tab")
	expect("裝在使用者目錄、位置改過", path)
	if got := findInstalledTable("darwin", func(string) string { return home }); !got.Supported || got.Path == "" {
		t.Fatal(got)
	}
	path = put(system, "Boshiamy.app", inside)
	expect("所有使用者共用的先", path)
}

func TestZigenTablesDelete(t *testing.T) {
	f := newTablesFixture(t)
	f.run(t, "import", "table", "--file", f.file)
	removed := removeInputMethodFn
	removeInputMethodFn = func(string) (string, error) { return "", errors.New("移不掉") }
	doc, _ := f.run(t, "delete", "table")
	if _, text := message(doc); text != "移不掉" || tables.Read(basePath(), "table").State != "ready" {
		t.Fatal("移不出清單時不能先刪碼表：", doc)
	}
	removeInputMethodFn = removed
	doc, _ = f.run(t, "delete", "table")
	f.expectCalls(t, "remove table ready", "apply")
	if got := doc["tables"].([]any)[1]; !reflect.DeepEqual(got, map[string]any{"kind": "table", "state": "none"}) || f.added["table"] {
		t.Fatal(doc)
	}
	// 沒有碼表時也能移出清單，不報錯、不動引擎。
	f.run(t, "delete", "table")
	f.expectCalls(t, "remove table none")

	// 要使用者自己移出清單（macOS）：碼表照樣刪掉，說明帶在 note。
	f.run(t, "import", "table", "--file", f.file)
	f.calls = nil
	removeInputMethodFn = func(string) (string, error) { return "請按「−」", nil }
	doc, _ = f.run(t, "delete", "table")
	f.expectCalls(t, "apply")
	if doc["ok"] != true || doc["note"] != "請按「−」" || tables.Read(basePath(), "table").State != tables.StateNone {
		t.Fatal(doc)
	}
}

func TestZigenTablesUsage(t *testing.T) {
	f := newTablesFixture(t)
	for _, args := range [][]string{
		{"-json"}, {"list"}, {"import"}, {"import", "lingmi"}, {"import", "cangjie", "--file", f.file}, {"import", "table", f.file}, {"import", "table", "--file"},
		{"import", "table", "--file", f.file, "--url", "https://example.org/a.cin"}, {"import", "table", "--file", f.file, "x"}, {"import", "table", "--file", ""},
		{"import", "table", "--installed"}, {"import", "lingmi", "--installed=false"}, {"import", "lingmi", "--bogus"}, {"delete"}, {"delete", "quick"}, {"delete", "table", "x"},
	} {
		doc, _ := f.run(t, args...)
		if code, text := message(doc); code != codeUsage || !strings.Contains(text, "tables") {
			t.Errorf("%v：%v", args, doc)
		}
		f.expectCalls(t)
	}
}

// 引擎沒在執行時真的跑一次交接；系統套件安裝（#181）也能用；設定程式看 features.tables。
func TestZigenTablesPackageManaged(t *testing.T) {
	real := applyTablesFn
	f := newTablesFixture(t)
	applyTablesFn = real
	setPackageManaged(t, true)
	doc, _ := f.run(t, "import", "table", "--file", f.file)
	if apply := doc["apply"].(map[string]any); apply["state"] != applyEngineStopped {
		t.Fatal(doc)
	}
	if !featuresOf().Tables || !strings.Contains(usage(), "|input-methods|tables|") {
		t.Fatal(usage())
	}
}
