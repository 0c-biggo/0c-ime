//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/englishpack"
)

// 主程序必須保留唯讀檔案映射。更新器以 rename 換檔後，舊程序仍能從原 inode 重新讀取資料。
func TestDesktopReadOnlyMappings(t *testing.T) {
	dir, _ := dataFixture(t)
	if err := englishpack.Compile("../../data/english", filepath.Join(dir, "english")); err != nil {
		t.Fatal(err)
	}
	h := runHost(t, nativeHost(t), hostDir(t), dir, "-install-watch", "off")
	sid := h.op("open").Session
	h.keys(sid, "j")
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", h.cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lexicon.bin", "lm.bin", "english/words.bin"} {
		path := filepath.Join(dir, name)
		found := false
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasSuffix(line, " "+path) {
				if strings.Fields(line)[1] != "r--p" {
					t.Fatalf("unexpected mapping: %s", line)
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("missing mapping: %s", name)
		}
		if err := os.WriteFile(path+".new", []byte("replacement"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
	}
	if r := h.keys(sid, "i", "3", "Enter"); r.Commit != "我" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
}
