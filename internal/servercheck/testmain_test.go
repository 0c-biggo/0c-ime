//go:build nativecheck && !windows

package servercheck

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/datapack"
)

var toyData string

// 子行程一律使用測試專屬家目錄。
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("/tmp", "sc-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Unix socket 路徑有長度限制，macOS 的預設暫存路徑可能太長。
	os.Setenv("TMPDIR", home)
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	toyData = filepath.Join(home, "data")
	if err := datapack.CompileTSV("../../testdata/toy", toyData); err != nil {
		os.RemoveAll(home)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
