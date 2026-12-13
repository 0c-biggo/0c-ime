package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/releasenotes"
)

// 測試用的官網清單：0.2.19 同時有通用、Windows、Linux、macOS 的項目。
const notesManifest = `{"schema":1,"product":"0c","channel":"public-beta","version":"0.2.19","changelog":[
 {"version":"0.2.19","date":"2026-12-15","items":["更新頁會列出新版的內容。","Windows：工作列圖示換了。","Linux（IBus）：候選窗不再閃一下。","macOS：選單列圖示換了。"]},
 {"version":"0.2.18","date":"2026-12-10","items":["符號按 ↓ 可以換的同組符號變多了。","macOS：安全輸入的提醒改了。","Windows、Linux：Caps Lock 的設定搬家了。"]},
 {"version":"0.2.17","date":"2026-12-04","items":["只打 ㄋㄚˇ 現在是「哪」。"]}]}`

// stubNotes 換掉取官網清單的函式，回傳呼叫紀錄。
func stubNotes(t *testing.T, body string, err error) *[]string {
	t.Helper()
	calls := &[]string{}
	old := notesFetcher
	notesFetcher = func(_ context.Context, url string) (io.ReadCloser, error) {
		*calls = append(*calls, url)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(strings.NewReader(body)), nil
	}
	t.Cleanup(func() { notesFetcher = old })
	return calls
}

// notesInstall 在隔離的個人資料目錄放一份安裝收據與更新狀態。
func notesInstall(t *testing.T, installed string, target *autoupdate.Target, stage string) string {
	t.Helper()
	setPackageManaged(t, false)
	base := isolatedBase(t)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receiptPath(), []byte(`{"version":"`+installed+`","active":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := autoupdate.EditState(base, func(s *autoupdate.State) error {
		s.Stage, s.Target = stage, target
		s.LastCheck, s.LastSuccess = time.Now(), time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return base
}

type notesDoc struct {
	Schema int
	OK     bool
	Notes  *releasenotes.View
	Error  *contractError
}

func runNotes(t *testing.T, args ...string) notesDoc {
	t.Helper()
	out, err := captureStdout(t, func() error { return run(append([]string{"notes"}, args...)) })
	if err != nil {
		t.Fatalf("notes %v：%v（%s）", args, err, out)
	}
	var doc notesDoc
	if err = json.Unmarshal([]byte(out), &doc); err != nil || !doc.OK || doc.Schema != contractSchema {
		t.Fatalf("notes %v 輸出：%q（%v）", args, out, err)
	}
	// null 與空陣列要分清楚：畫面看 notes 是不是 null 決定整塊顯不顯示。
	if doc.Notes == nil && !strings.Contains(out, `"notes":null`) {
		t.Fatalf("沒有內容時 notes 要是 null：%q", out)
	}
	return doc
}

// 設定程式看 features.update_notes 才呼叫 notes -json（舊版 0c-update 沒有這個命令）。
func TestFeaturesReportUpdateNotes(t *testing.T) {
	if !featuresOf().UpdateNotes {
		t.Fatal("status／settings -json 要回報 features.update_notes")
	}
	b, _ := json.Marshal(featuresOf())
	if !strings.Contains(string(b), `"update_notes":true`) {
		t.Fatalf("features：%s", b)
	}
}

// 有新版：列目前版本之後到待更新版本為止的每一版，分「所有系統」與「這個系統」兩組；第二次不再連線。
func TestNotesJSONListsVersionsUpToTheTarget(t *testing.T) {
	target := &autoupdate.Target{Version: "0.2.19", Kind: "shell", SHA256: strings.Repeat("a", 64), Size: 1}
	base := notesInstall(t, "0.2.17", target, autoupdate.StageFound)
	calls := stubNotes(t, notesManifest, nil)
	doc := runNotes(t, "-json")
	if doc.Notes == nil || doc.Notes.Kind != releasenotes.KindUpdate || doc.Notes.From != "0.2.17" || doc.Notes.To != "0.2.19" || len(doc.Notes.Versions) != 2 {
		t.Fatalf("%+v", doc.Notes)
	}
	if doc.Notes.System != releasenotes.SystemName(runtime.GOOS) {
		t.Errorf("組名 %q", doc.Notes.System)
	}
	newest, older := doc.Notes.Versions[0], doc.Notes.Versions[1]
	if newest.Version != "0.2.19" || newest.Date != "2026-12-15" || older.Version != "0.2.18" || len(newest.All) != 1 || newest.All[0] != "更新頁會列出新版的內容。" {
		t.Errorf("%+v", doc.Notes.Versions)
	}
	wantSystem := map[string][2]string{
		"linux":   {"IBus：候選窗不再閃一下。", "Caps Lock 的設定搬家了。"},
		"windows": {"工作列圖示換了。", "Caps Lock 的設定搬家了。"},
	}[runtime.GOOS]
	if len(newest.System) != 1 || newest.System[0] != wantSystem[0] || len(older.System) != 1 || older.System[0] != wantSystem[1] {
		t.Errorf("這個系統的項目：%q %q，應該是 %q", newest.System, older.System, wantSystem)
	}
	if len(*calls) != 1 || (*calls)[0] != "https://s3.biggo.com/0c-releases/feeds/public-beta-site.json" {
		t.Errorf("要向索引旁的官網清單取一次：%v", *calls)
	}
	if _, err := os.Stat(filepath.Join(base, "update", "release-notes.json")); err != nil {
		t.Errorf("快取要放在更新狀態目錄：%v", err)
	}
	runNotes(t, "-json")
	runNotes(t, "-json", "-offline")
	if len(*calls) != 1 {
		t.Errorf("快取有要列的版本就不再連線：%v", *calls)
	}
	// 文字輸出給命令列的人看。
	out, err := captureStdout(t, func() error { return run([]string{"notes"}) })
	if err != nil || !strings.Contains(out, "0.2.19（2026-12-15）") || !strings.Contains(out, "所有系統") || !strings.Contains(out, notesMoreURL) || strings.Contains(out, "macOS：選單列") && runtime.GOOS != "darwin" {
		t.Errorf("文字輸出（%v）：\n%s", err, out)
	}
}

// 沒有新版：列目前這一版。已經裝好、等重新登入的那一版（待辦版本等於已安裝版本）也算目前這一版。
func TestNotesJSONShowsTheCurrentVersion(t *testing.T) {
	notesInstall(t, "0.2.18", nil, autoupdate.StageIdle)
	calls := stubNotes(t, notesManifest, nil)
	doc := runNotes(t, "-json")
	if doc.Notes == nil || doc.Notes.Kind != releasenotes.KindCurrent || doc.Notes.To != "0.2.18" || len(doc.Notes.Versions) != 1 || doc.Notes.Versions[0].Version != "0.2.18" {
		t.Fatalf("%+v", doc.Notes)
	}
	if len(*calls) != 1 {
		t.Errorf("%v", *calls)
	}
	target := &autoupdate.Target{Version: "0.2.18", Kind: "shell", SHA256: strings.Repeat("a", 64), Size: 1}
	notesInstall(t, "0.2.18", target, autoupdate.StagePending)
	stubNotes(t, notesManifest, nil)
	if doc = runNotes(t, "-json"); doc.Notes == nil || doc.Notes.Kind != releasenotes.KindCurrent || doc.Notes.Versions[0].Version != "0.2.18" {
		t.Fatalf("待重新登入：%+v", doc.Notes)
	}
}

// 離線、壞資料、清單沒有這一版、開發建置：ok 仍是 true、notes 是 null，命令不失敗；同一版在重試間隔內不再連線。
func TestNotesJSONIsQuietWhenThereIsNothingToShow(t *testing.T) {
	target := &autoupdate.Target{Version: "0.2.19", Kind: "shell", SHA256: strings.Repeat("a", 64), Size: 1}
	for name, c := range map[string]struct {
		body string
		err  error
	}{
		"離線":      {"", errors.New("dial tcp: lookup s3.biggo.com: no such host")},
		"不是 JSON": {"<html>502 Bad Gateway</html>", nil},
		"沒有這一版":   {`{"changelog":[{"version":"0.2.16","items":["舊的。"]}]}`, nil},
		"項目不是文字":  {`{"changelog":[{"version":"0.2.19","items":[1,2,{"html":"<script>"}]}]}`, nil},
		"超大的垃圾":   {`{"junk":"` + strings.Repeat("x", releasenotes.MaxBytes) + `"}`, nil},
	} {
		notesInstall(t, "0.2.18", target, autoupdate.StageFound)
		calls := stubNotes(t, c.body, c.err)
		if doc := runNotes(t, "-json"); doc.Notes != nil {
			t.Errorf("%s：不該有內容 %+v", name, doc.Notes)
		}
		runNotes(t, "-json")
		if len(*calls) != 1 {
			t.Errorf("%s：同一版在重試間隔內只試一次，試了 %d 次", name, len(*calls))
		}
	}
	// 開發建置（版本號不是正式版本）、沒有安裝收據：不連線。
	setPackageManaged(t, false)
	isolatedBase(t)
	calls := stubNotes(t, notesManifest, nil)
	if doc := runNotes(t, "-json"); doc.Notes != nil || len(*calls) != 0 {
		t.Errorf("沒有安裝：%+v %v", doc.Notes, *calls)
	}
}

// 不認得的參數是用法錯誤；由套件管理員更新時（#181）這個命令不能用，設定程式的更新頁也不顯示這一塊。
func TestNotesRejectsUnknownArgumentsAndPackageManaged(t *testing.T) {
	notesInstall(t, "0.2.18", nil, autoupdate.StageIdle)
	calls := stubNotes(t, notesManifest, nil)
	out, err := captureStdout(t, func() error { return run([]string{"notes", "-json", "-refresh"}) })
	if !errors.Is(err, errReported) || !strings.Contains(out, codeUsage) {
		t.Errorf("%v %q", err, out)
	}
	setPackageManaged(t, true)
	out, err = captureStdout(t, func() error { return run([]string{"notes", "-json"}) })
	if !errors.Is(err, errReported) || !strings.Contains(out, codePackageManaged) {
		t.Errorf("%v %q", err, out)
	}
	if len(*calls) != 0 {
		t.Errorf("不該連線：%v", *calls)
	}
}

// 查詢索引之後順便取：索引上的版本不在快取裡才連線，取不到也不回報錯誤；有了就不再連。
func TestRefreshNotesAfterTheFeedOnlyWhenTheVersionIsNew(t *testing.T) {
	base := notesInstall(t, "0.2.18", nil, autoupdate.StageIdle)
	calls := stubNotes(t, "", errors.New("timeout"))
	if c := refreshNotes(base, DefaultFeed, "0.2.19", notesBackgroundRetry); c == nil || c.Has("0.2.19") {
		t.Fatalf("%+v", c)
	}
	refreshNotes(base, DefaultFeed, "0.2.19", notesBackgroundRetry)
	if len(*calls) != 1 {
		t.Errorf("失敗後 6 小時內不再試：%v", *calls)
	}
	calls = stubNotes(t, notesManifest, nil)
	if c := refreshNotes(base, DefaultFeed, "0.2.19", 0); !c.Has("0.2.19") {
		t.Fatalf("%+v", c)
	}
	for i := 0; i < 3; i++ { // 之後每 6 小時的查詢：索引還是 0.2.19，不再連線
		refreshNotes(base, DefaultFeed, "0.2.19", notesBackgroundRetry)
	}
	if len(*calls) != 1 {
		t.Errorf("同一版取到之後不再連線：%v", *calls)
	}
	// 測試用的索引（不是 .json 結尾）沒有對應的清單：不連線。
	refreshNotes(base, "https://127.0.0.1:1/feed", "0.2.20", 0)
	if len(*calls) != 1 {
		t.Errorf("%v", *calls)
	}
	var buf bytes.Buffer
	printNotes(&buf, nil)
	if !strings.Contains(buf.String(), notesMoreURL) {
		t.Errorf("沒有內容時文字輸出仍給官網網址：%q", buf.String())
	}
}
