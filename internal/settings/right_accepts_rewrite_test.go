package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 「→ 也接受改字建議」預設關閉，可開可關，存檔時不動其他欄位。
func TestRightAcceptsRewriteDefaultsOffAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if s, err := Load(path); err != nil || s.RightAcceptsRewrite {
		t.Fatalf("missing file: %+v %v", s, err)
	}
	if v, _ := Default().Value("right-accepts-rewrite"); v != "off" {
		t.Fatalf("default %q", v)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"on", "off"} {
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set("right-accepts-rewrite", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.RightAcceptsRewrite != (value == "on") {
			t.Fatalf("%s: %+v %v", value, back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"right_accepts_rewrite": `+map[string]string{"on": "true", "off": "false"}[value]) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("%s: %s", value, b)
		}
	}
	d := Default()
	if err := d.Set("right-accepts-rewrite", "maybe"); err == nil {
		t.Fatal("accepted an unknown value")
	}
}
