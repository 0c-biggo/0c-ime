package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 「游標前的英數後也加空格」預設關閉，舊設定檔沒有欄位時也是關；可以開、關並存回 cjk_left_space。
// 補哪些跟著「自動加空格」，所以那一項關閉時這一項停用，原因指向 cjk-latin-space；值照舊保留。
func TestCJKLeftSpaceDefaultsOffAndFollowsAutoSpace(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s, err := Load(path)
	if err != nil || s.CJKLeftSpace {
		t.Fatalf("預設關閉：%+v %v", s, err)
	}
	if v, _ := Default().Value("cjk-left-space"); v != "off" {
		t.Fatalf("命令列預設值：%q", v)
	}
	for _, value := range []string{"on", "off", "on"} {
		if err := s.Set("cjk-left-space", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if v, _ := back.Value("cjk-left-space"); err != nil || v != value || back.CJKLeftSpace != (value == "on") {
			t.Fatalf("%s：%+v %v", value, back, err)
		}
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"cjk_left_space": `+map[string]string{"on": "true", "off": "false"}[value]) {
			t.Fatalf("%s：%s", value, b)
		}
	}
	if d := Default(); d.Set("cjk-left-space", "all") == nil {
		t.Fatal("只有 on、off")
	}
	find := func(s Settings) Item {
		for _, it := range s.Items() {
			if it.Key == "cjk-left-space" {
				return it
			}
		}
		t.Fatal("設定程式看不到這一項")
		return Item{}
	}
	if it := find(s); !it.Disabled || it.DisabledBy != "cjk-latin-space" || it.Value != "on" {
		t.Fatalf("自動加空格關閉時停用並保留值：%+v", it)
	}
	for _, auto := range []string{"on", "all"} {
		if err := s.Set("cjk-latin-space", auto); err != nil {
			t.Fatal(err)
		}
		if it := find(s); it.Disabled {
			t.Fatalf("自動加空格 %s 時可以設：%+v", auto, it)
		}
	}
}
