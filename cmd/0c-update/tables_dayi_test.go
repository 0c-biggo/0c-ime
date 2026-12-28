//go:build zigen

package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/installs"
	"github.com/0c-biggo/0c-ime/internal/tables"
	"github.com/0c-biggo/0c-ime/internal/zigen"
	"github.com/0c-biggo/0c-ime/internal/zigentest"
)

type dayiTransport func(*http.Request) (*http.Response, error)

func (fn dayiTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func dayiFixture(t *testing.T) *tablesFixture {
	t.Helper()
	f := newTablesFixture(t)
	setPackageManaged(t, true)
	old := installs.DataDir
	t.Cleanup(func() { installs.DataDir = old })
	installs.DataDir = t.TempDir()
	dir := filepath.Join(installs.Default().SystemData(), zigen.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := zigentest.DownloadManifest
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestZigenDayiOptIn(t *testing.T) {
	f := dayiFixture(t)
	tablesHTTPClient = func() *http.Client { t.Fatal("不應連線"); return nil }
	doc, err := f.run(t)
	if err != nil || doc["tables"].([]any)[2].(map[string]any)["state"] != "none" {
		t.Fatal(doc)
	}
	var b bytes.Buffer
	if err := inputMethodsCommand([]string{"add", "dayi"}, &b); err == nil || !strings.Contains(b.String(), "tables download dayi") {
		t.Fatal(b.String())
	}
	f.expectCalls(t)
	for _, args := range [][]string{{"download", "dayi", "--url", "https://example.org"}, {"import", "dayi", "--file", f.file}, {"download", "lingmi"}} {
		if doc, err := f.run(t, args...); err == nil {
			t.Fatal(doc)
		}
	}
	for _, managed := range []bool{false, true} {
		setPackageManaged(t, managed)
		if managed {
			if err := os.WriteFile(filepath.Join(installs.Default().SystemData(), zigen.Dir, "manifest.json"), []byte(`{"format":1}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		doc, _ = f.run(t)
		if len(doc["tables"].([]any)) != 2 {
			t.Fatal(doc)
		}
		if _, err := f.run(t, "delete", "dayi"); err == nil {
			t.Fatal("內附碼表不能刪除")
		}
		if _, err := f.run(t, "download", "dayi"); err == nil {
			t.Fatal("未標示可下載或內附碼表時不應啟用下載")
		}
	}
}

func TestZigenDayiOffline(t *testing.T) {
	f := dayiFixture(t)
	tablesHTTPClient = func() *http.Client {
		return &http.Client{Transport: dayiTransport(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("offline")
		})}
	}
	doc, err := f.run(t, "download", "dayi")
	if _, msg := message(doc); err == nil || !strings.Contains(msg, "GitHub") || dayiStatus(basePath()).State != tables.StateNone {
		t.Fatal(doc)
	}
	f.expectCalls(t)
}

func TestZigenDayiDownload(t *testing.T) {
	f := dayiFixture(t)
	before := []byte("損壞的碼表")
	if err := tables.Save(basePath(), "dayi", before); err != nil {
		t.Fatal(err)
	}
	if dayiStatus(basePath()).State != tables.StateBroken {
		t.Fatal("應該能重新下載")
	}
	dir := "../../data/zigen"
	if _, err := os.Stat(filepath.Join(dir, "dayi4.tsv")); os.IsNotExist(err) {
		t.Skip("這份原始碼不含大易")
	}
	var requests []string
	bad := true
	tablesHTTPClient = func() *http.Client {
		return &http.Client{Transport: dayiTransport(func(r *http.Request) (*http.Response, error) {
			name := filepath.Base(r.URL.Path)
			if r.URL.String() != dayiSource+name || (name != "dayi4.tsv" && name != "dayi-symbols.tsv") {
				t.Fatalf("非預期的來源 %s", r.URL)
			}
			requests = append(requests, name)
			raw, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if bad && name == "dayi-symbols.tsv" {
				raw = append(raw, ' ')
			}
			return &http.Response{Request: r, StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		})}
	}
	doc, err := f.run(t, "download", "dayi")
	if _, msg := message(doc); err == nil || !strings.Contains(msg, "驗證失敗") {
		t.Fatal(doc)
	}
	f.expectCalls(t)
	if b, err := os.ReadFile(tables.Path(basePath(), "dayi")); err != nil || !bytes.Equal(b, before) {
		t.Fatal("下載失敗時動到了原檔")
	}
	bad = false
	add := addInputMethodFn
	addInputMethodFn = func(string) (string, error) { return "", errors.New("加不進去") }
	doc, err = f.run(t, "download", "dayi")
	if err != nil || doc["add_error"] != "加不進去" || dayiStatus(basePath()).State != tables.StateReady {
		t.Fatal(doc)
	}
	f.expectCalls(t, "apply")
	addInputMethodFn = add
	if _, err := f.run(t, "download", "dayi"); err != nil {
		t.Fatal(err)
	}
	f.expectCalls(t, "add dayi")
	if strings.Join(requests, ",") != "dayi4.tsv,dayi-symbols.tsv,dayi4.tsv,dayi-symbols.tsv" {
		t.Fatal(requests)
	}
}

func TestZigenDayiWebsite(t *testing.T) {
	f := newTablesFixture(t)
	setPackageManaged(t, false)
	base := basePath()
	current := enginedir.Current{Directory: "versions/0.9.13", Version: "0.9.13"}
	dir := filepath.Join(base, current.Directory)
	put := func(name, content string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(enginedir.Executable(), "")
	put("data/manifest.json", "{}")
	if err := enginedir.Write(base, current); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"{}", `{"format":1,"dayi_download_sha256":"wrong"}`, zigentest.DownloadManifest} {
		put("data/zigen/manifest.json", m)
		doc, err := f.run(t)
		if err != nil || (len(doc["tables"].([]any)) == 3) != (m == zigentest.DownloadManifest) {
			t.Fatal(m, doc)
		}
	}
	put("data/zigen/dayi.bin", "invalid")
	next := filepath.Join(base, "versions/next/data")
	if err := os.MkdirAll(filepath.Join(next, zigen.Dir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(next, zigen.Dir, "manifest.json"), []byte(zigentest.DownloadManifest), 0600); err != nil {
		t.Fatal(err)
	}
	zigen.PreserveDayi(base, "", next)
	if dayiStatus(base).State != tables.StateNone {
		t.Fatal("沿用了損壞的碼表")
	}
	t.Run("SwitchCore", func(t *testing.T) {
		put("data/zigen/manifest.json", "{}")
		put("data/zigen/dayi.bin", string(zigentest.OldDayi(t)))
		dir = filepath.Dir(next)
		put(enginedir.Executable(), "")
		put("data/manifest.json", "{}")
		p := system{base: base}
		if err := p.SwitchCore("versions/next", "0.9.14"); err != nil || dayiStatus(base).State != tables.StateReady {
			t.Fatal("切換核心時沒有沿用碼表", err)
		}
	})
}

func TestZigenDayiDelete(t *testing.T) {
	f := dayiFixture(t)
	if err := tables.Save(basePath(), "dayi", []byte("broken")); err != nil {
		t.Fatal(err)
	}
	f.added["dayi"] = true
	if doc, err := f.run(t, "delete", "dayi"); err != nil || f.added["dayi"] || dayiStatus(basePath()).State != tables.StateNone {
		t.Fatal(doc, err)
	}
	f.expectCalls(t, "remove dayi broken", "apply")
}
