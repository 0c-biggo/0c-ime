//go:build linux

package linuxinstall

// #291「一版出錯不能讓之後更新不了」：安裝與回復在任何一步失敗都要回到操作前的樣子；行程在中途被殺掉（來不及復原）
// 時收據仍是舊版，下一次安裝照常完成；兩個安裝工具不會同時動同一個家目錄。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 測試裡失敗注入之後換回的真實作法。
var realAtomicCopy, realWriteFile = atomicCopy, writeFile

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// homeState 是家目錄裡備份以外的每個項目（含權限與連結）。
func homeState(t *testing.T, home string) map[string]string {
	out := tree(t, home)
	for k := range out {
		if strings.HasPrefix(k, ".local/share/zuin/backups") {
			delete(out, k)
		}
	}
	return out
}

// richUpgrade 建立一個已經裝過一次的家目錄，並把套件改成下一版（每個檔案都換過內容），回傳套件、家目錄。
func richUpgrade(t *testing.T) (string, string) {
	t.Helper()
	newFixture(t) // 換掉外部環境
	root := t.TempDir()
	bundle, home := richScenario(t, root)
	goOps(t, []any{"install", bundle, home})
	filepathWalkFiles(t, bundle, func(relative string) {
		if relative == "release.json" || relative == addonConfSrc || relative == kimpanelSpacing {
			return
		}
		p := filepath.Join(bundle, relative)
		fi, err := os.Stat(p)
		must(t, err)
		must(t, os.WriteFile(p, []byte("next "+relative), fi.Mode().Perm()))
	})
	resign(t, bundle)
	return bundle, home
}

func filepathWalkFiles(t *testing.T, root string, visit func(relative string)) {
	t.Helper()
	must(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			visit(rel(root, p))
		}
		return nil
	}))
}

// resign 依套件目前的內容重寫 release.json。
func resign(t *testing.T, bundle string) {
	t.Helper()
	files := map[string]string{}
	filepathWalkFiles(t, bundle, func(relative string) {
		if relative != "release.json" {
			h, err := digest(filepath.Join(bundle, relative))
			must(t, err)
			files[relative] = h
		}
	})
	raw, err := os.ReadFile(filepath.Join(bundle, "release.json"))
	must(t, err)
	var r Release
	must(t, jsonUnmarshal(raw, &r))
	r.Version = "0.2.20"
	r.Files = files
	body, err := pyJSON(r)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(bundle, "release.json"), body, 0o644))
}

// countingFailures 在第 n 次呼叫（從 1 算起）atomicCopy、rename、writeFile 其中之一時失敗；n 為 0 時只計數。
type countingFailures struct {
	n, calls int
	where    string
}

func (c *countingFailures) install(t *testing.T) {
	realCopy, realRename, realWrite := atomicCopy, rename, writeFile
	t.Cleanup(func() { atomicCopy, rename, writeFile = realCopy, realRename, realWrite })
	hit := func(what, path string) error {
		c.calls++
		if c.calls == c.n {
			c.where = what + " " + path
			return errors.New("disk full")
		}
		return nil
	}
	atomicCopy = func(src, dst string) error {
		if err := hit("copy", dst); err != nil {
			return err
		}
		return realCopy(src, dst)
	}
	rename = func(src, dst string) error {
		if err := hit("rename", dst); err != nil {
			return err
		}
		return realRename(src, dst)
	}
	writeFile = func(path string, data []byte) error {
		if err := hit("write", path); err != nil {
			return err
		}
		return realWrite(path, data)
	}
}

// 更新途中任何一次寫入失敗（磁碟滿、權限），家目錄都回到更新前：舊版照常可用，之後的更新從同一個起點再試。
func TestInstallFailureAtAnyStepLeavesPreviousInstall(t *testing.T) {
	bundle, home := richUpgrade(t)
	r, err := Verify(bundle)
	must(t, err)
	// 先數一次成功的安裝要寫幾次，再逐一讓每一次失敗。
	probe := &countingFailures{}
	probe.install(t)
	scratch := t.TempDir()
	must(t, copyTree(home, filepath.Join(scratch, "home")))
	if _, err := Install(bundle, filepath.Join(scratch, "home"), r); err != nil {
		t.Fatal(err)
	}
	total := probe.calls
	if total < 20 {
		t.Fatalf("安裝只寫了 %d 次，情境不夠完整", total)
	}
	for n := 1; n <= total; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			work := filepath.Join(t.TempDir(), "home")
			must(t, copyTree(home, work))
			want := homeState(t, work)
			c := &countingFailures{n: n}
			c.install(t)
			if _, err := Install(bundle, work, r); err == nil {
				t.Fatalf("第 %d 次寫入（%s）失敗卻回報成功", n, c.where)
			}
			got := homeState(t, work)
			diffTrees(t, "失敗於 "+c.where, want, got)
			// 之後的更新照常完成。
			atomicCopy, rename, writeFile = realAtomicCopy, os.Rename, realWriteFile
			if _, err := Install(bundle, work, r); err != nil {
				t.Fatalf("失敗之後再更新：%v", err)
			}
			if b, _ := os.ReadFile(filepath.Join(work, ".local/bin/0c-server")); string(b) != "next bin/0c-server" {
				t.Fatalf("再次更新後引擎是 %q", b)
			}
		})
	}
}

// 行程在更新途中被殺掉（斷電、OOM），來不及復原：收據還是舊版，所以更新器會再試；再試的安裝照常完成，
// 回復那一次安裝也照常回到被殺掉時的樣子。
func TestInstallKilledMidwayCanBeRetried(t *testing.T) {
	bundle, home := richUpgrade(t)
	r, err := Verify(bundle)
	must(t, err)
	oldReceipt := readFile(t, filepath.Join(home, receiptPath))
	probe := &countingFailures{}
	probe.install(t)
	scratch := filepath.Join(t.TempDir(), "home")
	must(t, copyTree(home, scratch))
	if _, err := Install(bundle, scratch, r); err != nil {
		t.Fatal(err)
	}
	total := probe.calls
	for n := 1; n <= total; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			work := filepath.Join(t.TempDir(), "home")
			must(t, copyTree(home, work))
			c := &countingFailures{n: n}
			c.install(t)
			func() {
				defer func() { recover() }()
				killAt := atomicCopy
				atomicCopy = func(src, dst string) error {
					if err := killAt(src, dst); err != nil {
						panic("killed") // 不經過復原
					}
					return nil
				}
				innerRename, innerWrite := rename, writeFile
				rename = func(src, dst string) error {
					if err := innerRename(src, dst); err != nil {
						panic("killed")
					}
					return nil
				}
				writeFile = func(p string, data []byte) error {
					if err := innerWrite(p, data); err != nil {
						panic("killed")
					}
					return nil
				}
				Install(bundle, work, r)
			}()
			atomicCopy, rename, writeFile = realAtomicCopy, os.Rename, realWriteFile
			receipt := readFile(t, filepath.Join(work, receiptPath))
			if !strings.Contains(c.where, receiptPath) && !strings.Contains(c.where, "transaction.json") && receipt != oldReceipt {
				t.Fatalf("在 %s 被殺掉，收據卻已經是新版", c.where)
			}
			mid := homeState(t, work)
			backup, err := Install(bundle, work, r)
			if err != nil {
				t.Fatalf("在 %s 被殺掉後再更新：%v", c.where, err)
			}
			if !strings.Contains(readFile(t, filepath.Join(work, receiptPath)), `"version": "0.2.20"`) {
				t.Fatal("再更新後收據不是新版")
			}
			if _, err := Rollback(work, backup, false); err != nil {
				t.Fatalf("回復再更新的那一次：%v", err)
			}
			diffTrees(t, "回復到被殺掉時", mid, homeState(t, work))
		})
	}
}

// 回復途中任何一次寫入失敗，家目錄都留在回復前（新版照常可用）。
func TestRollbackFailureAtAnyStepLeavesCurrentInstall(t *testing.T) {
	bundle, home := richUpgrade(t)
	r, err := Verify(bundle)
	must(t, err)
	backup, err := Install(bundle, home, r)
	must(t, err)
	probe := &countingFailures{}
	probe.install(t)
	scratch := filepath.Join(t.TempDir(), "s")
	must(t, os.Mkdir(scratch, 0o755))
	must(t, copyTree(home, filepath.Join(scratch, "home")))
	if _, err := Rollback(filepath.Join(scratch, "home"), filepath.Join(scratch, "home", backupsDir, filepath.Base(backup)), false); err != nil {
		t.Fatal(err)
	}
	total := probe.calls
	if total < 10 {
		t.Fatalf("回復只寫了 %d 次，情境不夠完整", total)
	}
	for n := 1; n <= total; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			work := filepath.Join(t.TempDir(), "home")
			must(t, copyTree(home, work))
			want := homeState(t, work)
			c := &countingFailures{n: n}
			c.install(t)
			workBackup := filepath.Join(work, backupsDir, filepath.Base(backup))
			if _, err := Rollback(work, workBackup, false); err == nil {
				t.Fatalf("第 %d 次寫入（%s）失敗卻回報成功", n, c.where)
			}
			diffTrees(t, "回復失敗於 "+c.where, want, homeState(t, work))
			atomicCopy, rename, writeFile = realAtomicCopy, os.Rename, realWriteFile
			if _, err := Rollback(work, workBackup, false); err != nil {
				t.Fatalf("失敗之後再回復：%v", err)
			}
		})
	}
}

// 安裝工具之間互斥：另一個在跑時，安裝、回復、移除都不動手，並說明原因（#291）。
func TestSecondInstallerWaitsForTheFirst(t *testing.T) {
	f := newFixture(t)
	f.install()
	stubRuntimeCheck(f)
	unlock, err := lock(f.home)
	must(t, err)
	before := f.snapshot()
	defer unlock()
	for _, args := range [][]string{
		{"install", "--home", f.home, "--bundle", f.bundle},
		{"uninstall", "--home", f.home},
	} {
		f.out.Reset()
		f.errOut.Reset()
		if code := Command(args, f.bundle, "0c-update bundle", &f.out, &f.errOut); code == 0 {
			t.Fatalf("%v 在另一個安裝工具執行時成功了", args)
		}
		if !strings.Contains(f.errOut.String(), "另一個升級工具正在執行") {
			t.Fatalf("%v 的訊息：%q", args, f.errOut.String())
		}
	}
	f.assertSnapshot(before)
}
