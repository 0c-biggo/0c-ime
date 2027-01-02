//go:build nativecheck && linux

package servercheck

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/models"
	"github.com/0c-biggo/0c-ime/internal/product"
)

// 用更新器寫出的配對狀態驗證服務端的讀取，兩端對目錄排序和雜湊必須一致。
func TestModelRemindSchedule(t *testing.T) {
	dir := t.TempDir()
	store := models.NewStore(dir)
	dict := strings.Repeat("a", 64)
	now := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	driver := filepath.Join(filepath.Dir(serverBinary(t)), "remind")
	check := func(at time.Time, want bool) {
		t.Helper()
		out, err := serverCommand(driver, store.Root, dict, strconv.FormatInt(at.Unix(), 10)).CombinedOutput()
		if err != nil || string(out) != map[bool]string{true: "yes\n", false: "no\n"}[want] {
			t.Fatalf("模型檢查 %s，預期 %v，收到 %s %v", at, want, out, err)
		}
	}
	save := func(r models.Remind) {
		t.Helper()
		if err := store.SaveRemind(r); err != nil {
			t.Fatal(err)
		}
	}
	check(now, true)
	save(models.Remind{NextAt: now.Add(time.Hour)})
	check(now, false)
	check(now.Add(time.Hour), true)
	r := models.Remind{}
	r.Stop(models.StopDismissed, now)
	save(r)
	check(now, false)
	for _, path := range []string{"weights/select/b", "weights/select/a", "weights/punct/c", dict + "/select", dict + "/punct"} {
		if err := os.MkdirAll(filepath.Join(store.Root, path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	check(now, true)
	for _, path := range []string{"manifest.json", "select/manifest.json", "select/model.qsel", "punct/manifest.json", "punct/model.qsel", "paired.json", "paired.json"} {
		r.Checked = store.EngineState(dict)
		save(r)
		check(now, false)
		if err := os.WriteFile(filepath.Join(store.PairDir(dict), path), []byte(r.Checked), 0600); err != nil {
			t.Fatal(err)
		}
		check(now, path != "manifest.json")
	}
}

func TestModelRemindUpdater(t *testing.T) {
	binary := serverBinary(t)
	// 短路徑供預設的新舊 socket 使用。
	home := t.TempDir()
	base := filepath.Join(home, product.LinuxData)
	dict := writeCompiledData(t, filepath.Join(base, "data"))
	if err := os.MkdirAll(filepath.Join(base, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + strconv.Quote(marker) + "\n"
	for _, name := range []string{"0c-update", product.ID + "-update"} {
		if err := os.WriteFile(filepath.Join(base, "bin", name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	test := func(want string, args ...string) {
		t.Helper()
		cmd := serverCommand(binary, append([]string{"-idle-exit", "300ms"}, args...)...)
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_RUNTIME_DIR="+home)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		b, err := os.ReadFile(marker)
		if (err != nil && !os.IsNotExist(err)) || string(b) != want {
			t.Fatalf("%q %v %v", b, err, args)
		}
		if err == nil {
			os.Remove(marker)
		}
	}
	if product.Zigen {
		test("") // 靈犀字根沒有模型，預設啟動也不呼叫更新器
		return
	}
	test("models remind\n")
	test("", "-socket", filepath.Join(home, "custom.sock"))
	test("", "-user", filepath.Join(base, "user.json"))
	test("", "-neural-package", filepath.Join(home, "custom"))
	bundle := filepath.Join(base, "neural/select")
	if err := os.MkdirAll(bundle, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "manifest.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	test("")
	if err := os.WriteFile(filepath.Join(base, "settings.json"), []byte("{\"selection\":\"statistical\"}"), 0600); err != nil {
		t.Fatal(err)
	}
	test("")
	driver := filepath.Join(filepath.Dir(binary), "remind")
	if out, err := serverCommand(driver, home, dict).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "models remind -committed\n" {
		t.Fatalf("%q %v", b, err)
	}
}
