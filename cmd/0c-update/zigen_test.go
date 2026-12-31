//go:build zigen

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/releasenotes"
	"github.com/0c-biggo/0c-ime/internal/settings"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 靈犀字根有自己的版本號：靈犀注音「從某一版起才有」的更新方式，第一版就有。
func TestZigenHasEveryUpdateFeatureFromTheFirstVersion(t *testing.T) {
	for _, v := range []string{"0.1.0-dev.1", "0.1.0", "0.2.0"} {
		if !handsOver(v) {
			t.Errorf("%s 不交給新版安裝", v)
		}
		for name, since := range map[string]string{"引擎指標": pointerSince, "自我測試": selftestSince,
			"固定路徑的 TSF DLL": update.FixedSince, "更新內容的檢查": releasenotes.LintFrom} {
			if order, err := update.CompareVersion(v, since); err != nil || order < 0 {
				t.Errorf("%s 沒有%s", v, name)
			}
		}
	}
}

// fakeInputMethods 換掉平台函式：added 是使用者的清單，加入時把種類記到 calls，移除時前面多一個減號。
func fakeInputMethods(t *testing.T, added map[string]bool, note string, queryErr, addErr error) *[]string {
	t.Helper()
	query, add, remove := listInputMethodsFn, addInputMethodFn, removeInputMethodFn
	t.Cleanup(func() { listInputMethodsFn, addInputMethodFn, removeInputMethodFn = query, add, remove })
	calls := &[]string{}
	listInputMethodsFn = func() (map[string]bool, error) { return added, queryErr }
	addInputMethodFn = func(kind string) (string, error) {
		*calls = append(*calls, kind)
		if addErr != nil {
			return "", addErr
		}
		added[kind] = true
		return note, nil
	}
	removeInputMethodFn = func(kind string) (string, error) {
		*calls = append(*calls, "-"+kind)
		if addErr == nil {
			delete(added, kind)
		}
		return note, addErr
	}
	return calls
}

func runInputMethods(t *testing.T, args ...string) (map[string]any, error) {
	t.Helper()
	var out bytes.Buffer
	err := inputMethodsCommand(args, &out)
	var doc map[string]any
	if e := json.Unmarshal(out.Bytes(), &doc); e != nil {
		t.Fatalf("%v：輸出不是一份 JSON：%v %q", args, e, out.String())
	}
	return doc, err
}

func method(kind, name string, added bool) map[string]any {
	return map[string]any{"kind": kind, "name": name, "added": added}
}

func TestZigenInputMethodsList(t *testing.T) {
	calls := fakeInputMethods(t, map[string]bool{"quick": true}, "", nil, nil)
	doc, err := runInputMethods(t)
	want := map[string]any{"schema": 1.0, "ok": true, "note": "", "input_methods": []any{
		method("cangjie", "靈犀倉頡", false), method("quick", "靈犀速成", true),
		method("array", "靈犀行列", false), method("dayi", "靈犀大易", false),
		method("lingmi", "靈米", false), method("table", "靈犀自訂碼表", false)}}
	if err != nil || !reflect.DeepEqual(doc, want) {
		t.Fatalf("%v\n有 %v\n要 %v", err, doc, want)
	}
	if len(*calls) != 0 {
		t.Fatalf("查詢不該加入任何一種：%v", *calls)
	}
	// 查詢結果不能寫回共用的名稱表。
	for _, m := range inputMethodNames {
		if m.Added {
			t.Fatalf("名稱表被改了：%+v", m)
		}
	}
}

func TestZigenInputMethodsAdd(t *testing.T) {
	const note = "請在跳出的詢問按「允許」"
	calls := fakeInputMethods(t, map[string]bool{}, note, nil, nil)
	doc, err := runInputMethods(t, "add", "cangjie")
	if err != nil || doc["ok"] != true || doc["note"] != note {
		t.Fatalf("%v %v", err, doc)
	}
	if !reflect.DeepEqual(*calls, []string{"cangjie"}) {
		t.Fatalf("加入的種類：%v", *calls)
	}
	// 清單是加入之後才查的。
	if got := doc["input_methods"].([]any)[0]; !reflect.DeepEqual(got, method("cangjie", "靈犀倉頡", true)) {
		t.Fatalf("%v", got)
	}
}

func TestZigenInputMethodsRemove(t *testing.T) {
	calls := fakeInputMethods(t, map[string]bool{"cangjie": true, "lingmi": true}, "", nil, nil)
	doc, err := runInputMethods(t, "remove", "lingmi")
	want := []any{method("cangjie", "靈犀倉頡", true), method("quick", "靈犀速成", false),
		method("array", "靈犀行列", false), method("dayi", "靈犀大易", false),
		method("lingmi", "靈米", false), method("table", "靈犀自訂碼表", false)}
	if err != nil || doc["ok"] != true || doc["note"] != "" || !reflect.DeepEqual(doc["input_methods"], want) {
		t.Fatalf("%v %v", err, doc)
	}
	if !reflect.DeepEqual(*calls, []string{"-lingmi"}) {
		t.Fatalf("移除的種類：%v", *calls)
	}
}

func TestZigenInputMethodsErrors(t *testing.T) {
	boom := errors.New("壞了")
	for _, c := range []struct {
		name             string
		args             []string
		queryErr, addErr error
		code             string
		calls            int
	}{
		{"查不到清單", nil, boom, nil, codeIO, 0},
		{"加入失敗", []string{"add", "quick"}, nil, boom, codeIO, 1},
		{"加入後查不到清單", []string{"add", "quick"}, boom, nil, codeIO, 1},
		{"沒有種類", []string{"add"}, nil, nil, codeUsage, 0},
		{"不認得的種類", []string{"add", "zhuyin"}, nil, nil, codeUsage, 0},
		{"多餘的參數", []string{"add", "quick", "cangjie"}, nil, nil, codeUsage, 0},
		{"不認得的動作", []string{"delete", "quick"}, nil, nil, codeUsage, 0},
		{"移除失敗", []string{"remove", "quick"}, nil, boom, codeIO, 1},
		{"移除時沒有種類", []string{"remove"}, nil, nil, codeUsage, 0},
		{"移除不認得的種類", []string{"remove", "zhuyin"}, nil, nil, codeUsage, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			calls := fakeInputMethods(t, map[string]bool{}, "", c.queryErr, c.addErr)
			doc, err := runInputMethods(t, c.args...)
			detail, _ := doc["error"].(map[string]any)
			if !errors.Is(err, errReported) || doc["ok"] != false || detail["code"] != c.code || detail["message"] == "" {
				t.Fatalf("%v %v", err, doc)
			}
			if c.code == codeUsage && !strings.HasSuffix(fmt.Sprint(detail["message"]), "input-methods [add|remove cangjie|quick|array|dayi|lingmi|table]") {
				t.Fatalf("用法：%v", detail)
			}
			if c.code == codeIO && detail["message"] != boom.Error() {
				t.Fatalf("原因要原樣帶出：%v", detail)
			}
			if len(*calls) != c.calls {
				t.Fatalf("呼叫了 %d 次：%v", len(*calls), *calls)
			}
		})
	}
}

// 系統套件安裝（#181）也要能加入：從 run 進去，經過 refusePackageManaged。
func TestZigenPackageManagedAllowsInputMethods(t *testing.T) {
	setPackageManaged(t, true)
	calls := fakeInputMethods(t, map[string]bool{}, "", nil, nil)
	for _, args := range [][]string{{"input-methods"}, {"input-methods", "add", "quick"}, {"input-methods", "remove", "quick"}} {
		out, err := captureStdout(t, func() error { return run(args) })
		var doc inputMethodsDoc
		if err != nil || json.Unmarshal([]byte(out), &doc) != nil || !doc.OK || len(doc.InputMethods) != 6 {
			t.Fatalf("%v：%v %s", args, err, out)
		}
	}
	if !reflect.DeepEqual(*calls, []string{"quick", "-quick"}) {
		t.Fatalf("%v", *calls)
	}
}

// isolatedHome 讓 run 讀寫暫存的家目錄，連不到這台電腦正在執行的引擎。
func isolatedHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
}

// 設定、狀態帶出產品與有哪些功能；沒有輸入習慣與只對注音有作用的欄位。
func TestZigenContractDocuments(t *testing.T) {
	isolatedHome(t)
	b, err := json.Marshal(buildSettingsDoc(basePath(), noEngine))
	var doc map[string]any
	if err != nil || json.Unmarshal(b, &doc) != nil {
		t.Fatal(err)
	}
	wantProduct := map[string]any{"id": "0c-zigen", "name": "靈犀字根", "settings": "靈犀字根設定"}
	wantFeatures := map[string]any{"vocab": true, "personal_reset": true, "models": false, "profiles": false, "input_methods": true, "tables": true, "update_mode": true, "update_notes": true}
	if _, has := doc["profiles"]; has || !reflect.DeepEqual(doc["product"], wantProduct) || !reflect.DeepEqual(doc["features"], wantFeatures) {
		t.Fatalf("%s", b)
	}
	if n := len(doc["items"].([]any)); n != len(settings.Default().Items()) || n == 0 {
		t.Fatalf("%d 項", n)
	}
	out, err := captureStdout(t, func() error { return run([]string{"status", "-json"}) })
	var status map[string]any
	if err != nil || json.Unmarshal([]byte(out), &status) != nil || !reflect.DeepEqual(status["product"], wantProduct) {
		t.Fatalf("%v %s", err, out)
	}
	for name, want := range wantFeatures { // status 另外還有引擎服務的欄位
		if got := status["features"].(map[string]any)[name]; got != want {
			t.Errorf("status 的 features.%s 是 %v", name, got)
		}
	}
	if got := status["settings"].(map[string]any)["personal_learning"]; got != true {
		t.Errorf("個人學習預設值 = %v", got)
	}
	if got := status["settings"].(map[string]any)["chinese_completion"]; got != true {
		t.Errorf("中文補全預設值 = %v", got)
	}
	for _, key := range []string{"selection", "punctuation", "mixed_input", "toneless", "fuzzy", "auto_candidates", "right_accepts_rewrite", "caps_lock_off_on_zhuyin", "halfwidth_backslash", "halfwidth_underscore", "halfwidth_double_quote"} {
		if _, has := status["settings"].(map[string]any)[key]; has {
			t.Errorf("status 還有 %s", key)
		}
	}
}

// 靈犀字根沒有的命令與打錯字一樣；用法與說明文字不提。
func TestZigenCommands(t *testing.T) {
	for _, name := range []string{"profile", "models", "api"} {
		if err := run([]string{name}); err == nil || err.Error() != "未知命令："+name {
			t.Errorf("%s：%v", name, err)
		}
		if strings.Contains(usage(), name) {
			t.Errorf("用法還有 %s：%s", name, usage())
		}
	}
	if !strings.Contains(usage(), "|input-methods|") {
		t.Error(usage())
	}
}

// set 寫得進設定檔、拿掉的項目回一般的錯誤，文字輸出不提注音。
func TestZigenSettingsCommand(t *testing.T) {
	isolatedHome(t)
	args := []string{"set", "-json", "style-shift-letter", "lower", "candidate-layout", "grid", "chinese-completion", "off"}
	if out, err := captureStdout(t, func() error { return run(args) }); err != nil || !strings.Contains(out, `"ok":true`) {
		t.Fatalf("%v %s", err, out)
	}
	if b, err := os.ReadFile(filepath.Join(basePath(), settings.FileName)); err != nil || !strings.Contains(string(b), `"grid"`) {
		t.Fatalf("%v %s", err, b)
	}
	out, err := captureStdout(t, func() error { return run([]string{"set", "-json", "selection", "neural"}) })
	if !errors.Is(err, errReported) || !strings.Contains(out, `"unknown_key"`) {
		t.Fatalf("%v %s", err, out)
	}
	text, err := captureStdout(t, func() error { return run([]string{"settings"}) })
	if err != nil || strings.Contains(text, "注音") || !strings.Contains(text, "style-shift-letter=lower（") || !strings.Contains(text, "chinese-completion=off（") {
		t.Fatalf("%v\n%s", err, text)
	}
	if u := itemsUsage(); strings.Contains(u, "fuzzy") || !slices.ContainsFunc(strings.Split(u, "、"), func(s string) bool { return strings.HasSuffix(s, "set candidate-layout vertical|grid|horizontal") }) {
		t.Fatal(u)
	}
}

// DLL 以這兩個名稱與 profile 登記，錯誤訊息與 Win＋空白的清單才對得起來。
func TestZigenTipsMatchTSFRegistration(t *testing.T) {
	reg, err := os.ReadFile("../../platforms/windows/tsf/src/register.rs")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range inputMethodNames {
		if tipProfiles[m.Kind] == "" || !strings.Contains(string(reg), "GUID_PROFILE_"+strings.ToUpper(m.Kind)+", \""+m.Name+"\"") {
			t.Errorf("register.rs 沒有以 %s 註冊 %s", m.Name, m.Kind)
		}
	}
}

// 沒有輸入習慣可選，style-* 仍然可以改，改了之後引擎還沒套用時看得出來。
func TestZigenStyleRulesAreEditable(t *testing.T) {
	base := t.TempDir()
	engine := &fakeEngine{composing: "0", info: map[string]string{"input_profile_fingerprint": settings.Default().ProfileFingerprint()}}
	if doc := buildSettingsDoc(base, engine.dial); doc.PendingRestart || slices.ContainsFunc(doc.Items, func(it settingsItem) bool { return it.Locked }) {
		t.Fatalf("全新安裝不該有鎖住或待套用的項目：%+v", doc)
	}
	if _, err := runSet(base, engine.dial, setOptions{pairs: [][2]string{{"style-shift-space", "space"}}}, nop); err != nil {
		t.Fatal(err)
	}
	if !buildSettingsDoc(base, engine.dial).PendingRestart {
		t.Fatal("改了 style-shift-space，引擎還是舊的")
	}
}

// 官網的更新紀錄只有靈犀注音的：命令列給的是靈犀字根自己的。
func TestZigenNotesLinkToItsOwnHistory(t *testing.T) {
	var buf bytes.Buffer
	printNotes(&buf, nil)
	if !strings.Contains(buf.String(), "0c-zigen/releases") || strings.Contains(buf.String(), "0c.biggo.com") {
		t.Fatal(buf.String())
	}
}

func TestZigenVocabOffline(t *testing.T) {
	isolatedHome(t)
	nativeVocabHome(t)
	call := func(args ...string) string {
		t.Helper()
		out, err := captureStdout(t, func() error { return runVocabCommand(append([]string{"-json"}, args...), noEngine) })
		if err != nil || !strings.Contains(out, `"ok":true`) {
			t.Fatalf("%v %v %s", args, err, out)
		}
		return out
	}
	call("add", "靈犀字根", "靈犀科技")
	if got := call("status"); !strings.Contains(got, `"count":2`) || !strings.Contains(got, `"limit":200`) {
		t.Fatal(got)
	}
	if got := call("list"); !strings.Contains(got, "靈犀字根") {
		t.Fatal(got)
	}
	call("remove", "1")
	if got := call("list"); strings.Contains(got, "靈犀字根") || !strings.Contains(got, "靈犀科技") {
		t.Fatal(got)
	}
	for _, bad := range []string{"字", "開 發", "Test", strings.Repeat("名", 33)} {
		if err := runVocabCommand([]string{"add", bad}, noEngine); err == nil {
			t.Fatalf("接受了 %q", bad)
		}
	}
}
