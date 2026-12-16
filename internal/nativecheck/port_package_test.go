//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

func TestPortPackage(t *testing.T) {
	for _, punct := range []bool{false, true} {
		neuraltest.PackageCases(t, punct, func(t *testing.T, dir, dict, want string) {
			args := []string{"package", dir}
			if !punct {
				args = append(args, dict)
			}
			neuraltest.Check(t, nil, nil, []byte(want), args...)
		})
	}
}

func TestPortPunctPackageSettings(t *testing.T) {
	dir := os.Getenv("ZUIN_TEST_PUNCT_PACKAGE")
	if dir == "" {
		t.Skip("未指定補標點套件")
	}
	var m struct {
		Window, Stride int
		Threshold      float64
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("punct %d %d %.6g\n", m.Window, m.Stride, m.Threshold)
	neuraltest.Check(t, nil, nil, []byte(want), "package", dir)
}
