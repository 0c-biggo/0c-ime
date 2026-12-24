package autoupdate

import (
	"os"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/robustio"
)

// Windows 的防毒會短暫開著剛寫好的檔案，改名被拒絕時要重試，不能讓這次檢查更新失敗。
func TestStateWritesSurviveBriefDenial(t *testing.T) {
	denied := 0
	restore := robustio.SetForTest(func(from, to string) error {
		if denied++; denied%3 != 0 { // 每次寫入前兩次被拒絕
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: robustio.AccessDenied}
		}
		return os.Rename(from, to)
	}, nil)
	defer restore()
	base := t.TempDir()
	if err := Save(base, &State{}); err != nil {
		t.Fatalf("狀態檔：%v", err)
	}
	if _, err := os.Stat(Path(base)); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntime(base, "progress.json", map[string]int{"a": 1}); err != nil {
		t.Fatalf("進度檔：%v", err)
	}
	if denied != 6 {
		t.Fatalf("改名 %d 次，應為 6", denied)
	}
}
