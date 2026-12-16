package neural

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

func TestSelectManifestCases(t *testing.T) {
	neuraltest.PackageCases(t, false, func(t *testing.T, dir, dict, want string) {
		data, err := os.ReadFile(dict)
		if err != nil {
			t.Fatal(err)
		}
		config := Config{Package: dir, Threads: 2, Timeout: 50 * time.Millisecond, DictionarySHA256: neuraltest.Digest(data)}
		if _, err := loadManifest(config); (err == nil) != strings.HasPrefix(want, "select ") {
			t.Fatalf("Go 套件檢查和預期不同 %v", err)
		}
	})
}
