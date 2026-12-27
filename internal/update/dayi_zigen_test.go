//go:build zigen

package update

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/tables"
	"github.com/0c-biggo/0c-ime/internal/zigentest"
)

// 用真實的舊版碼表驗證完整安裝與回復，兩次切換都不應依賴網路。
func TestZigenDayiUpgrade(t *testing.T) {
	for _, tc := range []struct {
		platform string
		linked   bool
	}{{"windows", false}, {"windows", true}, {"darwin", false}, {"darwin", true}} {
		platform, linked := tc.platform, tc.linked
		name := platform + "/regular"
		if linked {
			name = platform + "/symlink"
		}
		t.Run(name, func(t *testing.T) {
			old := zigentest.OldDayi(t)
			base := t.TempDir()
			cache := tables.Path(base, "dayi")
			reg := &fakeRegistrar{}
			p := MacPaths{InputMethods: t.TempDir(), Support: base}
			install := func(version string, bundled bool) {
				t.Helper()
				var bundle string
				dir := "data/zigen/"
				if platform == "darwin" {
					bundle = macBundle(t, version)
					dir = MacApp + "/Contents/Resources/" + dir
				} else {
					bundle = bundleFixture(t, version)
				}
				path := func(name string) string { return filepath.Join(bundle, filepath.FromSlash(name)) }
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				var r Release
				b, err := os.ReadFile(path("release.json"))
				must(err)
				must(json.Unmarshal(b, &r))
				put := func(name string, data []byte) {
					must(os.MkdirAll(filepath.Dir(path(name)), 0700))
					must(os.WriteFile(path(name), data, 0600))
					r.Files[name], err = Hash(path(name))
					must(err)
				}
				if platform == "windows" {
					r.Product = product.ID
					must(os.Remove(path("0c-update.exe")))
					delete(r.Files, "0c-update.exe")
					put(product.ID+"-update.exe", []byte(version))
					for _, name := range []string{"quick.bin", "cangjie.bin", "array.bin"} {
						put(dir+name, []byte(name))
					}
				}
				if bundled {
					put(dir+"manifest.json", []byte(`{"format":1}`))
					put(dir+"dayi.bin", old)
				} else {
					put(dir+"manifest.json", []byte(zigentest.DownloadManifest))
					if _, ok := r.Files[dir+"dayi.bin"]; ok {
						must(os.Remove(path(dir + "dayi.bin")))
						delete(r.Files, dir+"dayi.bin")
					}
				}
				must(writeJSON(path("release.json"), r))
				if platform == "windows" {
					_, _, err = InstallWindows(bundle, base, "amd64", reg)
				} else {
					_, _, err = InstallMac(bundle, "arm64", p)
				}
				must(err)
			}
			check := func() {
				t.Helper()
				if linked {
					if _, err := os.Stat(cache); !os.IsNotExist(err) {
						t.Fatal("不能透過符號連結寫入大易碼表", err)
					}
					return
				}
				b, err := os.ReadFile(cache)
				if err != nil || !bytes.Equal(b, old) {
					t.Fatal("個人碼表與舊版不符", err)
				}
			}
			install("0.9.12", true)
			if _, err := os.Stat(cache); !os.IsNotExist(err) {
				t.Fatal("舊版不必建立個人碼表")
			}
			if linked {
				if err := os.Symlink(t.TempDir(), filepath.Dir(cache)); err != nil {
					t.Skipf("無法建立目錄連結：%v", err)
				}
			}
			install("0.9.13", false)
			check()
			var err error
			if platform == "windows" {
				_, err = RollbackWindows(base, reg, false)
			} else {
				_, err = RollbackMac(p)
			}
			if err != nil {
				t.Fatal(err)
			}
			check()
		})
	}
}
