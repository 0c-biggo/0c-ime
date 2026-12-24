//go:build nativecheck || nativegolden

package nativecheck

import (
	"debug/elf"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// 出貨的 Linux 引擎只能依賴 C 函式庫：其他函式庫的 soname 各發行版不同，缺了引擎就起不來
// （#455：Fedora 45 是 libcrypto.so.4，沒有 libcrypto.so.3）。
func TestServerNeedsOnlyLibc(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("只檢查 Linux 的 ELF")
	}
	f, err := elf.Open(nativeBinary(t, "0c-server"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	libs, err := f.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	allowed := []string{"libc.so.6", "libm.so.6", "libpthread.so.0", "libdl.so.2"}
	for _, lib := range libs {
		// make test-native-asan 的建置另外連結 sanitizer 執行期。
		if strings.HasPrefix(lib, "libasan.") || strings.HasPrefix(lib, "libubsan.") || lib == "libgcc_s.so.1" || strings.HasPrefix(lib, "ld-linux") {
			continue
		}
		if !slices.Contains(allowed, lib) {
			t.Errorf("0c-server 依賴 %s；只能依賴 %v", lib, allowed)
		}
	}
}
