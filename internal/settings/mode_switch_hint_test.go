package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// #388：「切換中英時在游標旁提示」預設開啟，舊設定檔沒有欄位時也是開；可以關、改回，讀不懂的值退回預設並保留原文。
// 只有 macOS 有這一項（游標旁的「中」「英」是 macOS 外殼畫的）。
func TestModeSwitchHintDefaultsOnAndPersists(t *testing.T) {
	if !ModeSwitchHintSetting("darwin") || ModeSwitchHintSetting("windows") || ModeSwitchHintSetting("linux") {
		t.Fatal("只有 macOS 有這一項")
	}
	path := filepath.Join(t.TempDir(), FileName)
	if s, err := Load(path); err != nil || !s.ModeSwitchHint {
		t.Fatalf("預設開啟：%+v %v", s, err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"selection":"statistical","future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(path); err != nil || !s.ModeSwitchHint || s.ReadOnly() {
		t.Fatalf("舊設定檔沒有這個欄位時是開：%+v %v", s, err)
	}
	for _, on := range []bool{false, true, false} {
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		s.ModeSwitchHint = on
		s.forget("mode_switch_hint")
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.ModeSwitchHint != on || back.Selection != Statistical {
			t.Fatalf("重新讀取：%+v %v", back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"mode_switch_hint": `+map[bool]string{true: "true", false: "false"}[on]) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("settings.json：%s", b)
		}
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"mode_switch_hint":"no"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || !s.ModeSwitchHint {
		t.Fatalf("讀不懂的值退回預設：%+v %v", s, err)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"mode_switch_hint": "no"`) {
		t.Fatalf("讀不懂的原值應保留：%s", b)
	}
}

// 設定程式與 0c-update 只在 macOS 列出這一項，排在「記住我選的字詞」後面（0c-update 列出的順序與舊版相同）；
// 它不因其他設定停用，也不屬於輸入習慣風格。
func TestModeSwitchHintItemOnlyOnMac(t *testing.T) {
	for _, goos := range []string{"windows", "linux"} {
		for _, it := range Default().itemsOn(goos) {
			if it.Key == "mode-switch-hint" {
				t.Fatalf("%s 不該有這一項", goos)
			}
		}
	}
	s := Default()
	s.ToggleKey = ToggleNone // 不用 Shift 時 Caps Lock 仍會切換、仍有提示，所以不停用
	s.MixedInput = true
	items := s.itemsOn("darwin")
	for i, it := range items {
		if it.Key != "mode-switch-hint" {
			continue
		}
		if it.Value != "on" || it.Default != "on" || it.Label != "切換中英時在游標旁提示" || it.Disabled || it.Locked ||
			!strings.Contains(it.Description, "「中」或「英」") || items[i-1].Key != "personal-learning" ||
			it.HelpURL != HelpBase+"#mode-switch-hint" || len(it.Keywords) == 0 {
			t.Fatalf("設定程式的項目：%+v（前一項 %s）", it, items[i-1].Key)
		}
		return
	}
	t.Fatal("macOS 的設定程式看不到切換中英提示的開關")
}

// 在 macOS 上 0c-update set mode-switch-hint on|off 可用；其他平台回未知的設定（同 Caps Lock 那一項在 macOS）。
func TestModeSwitchHintSetOnThisPlatform(t *testing.T) {
	s := Default()
	err := s.Set("mode-switch-hint", "off")
	if !ModeSwitchHintSetting(runtime.GOOS) {
		if se, ok := err.(*SetError); !ok || se.Code != CodeUnknownKey {
			t.Fatalf("這個平台沒有這一項：%v", err)
		}
		return
	}
	if err != nil || s.ModeSwitchHint {
		t.Fatalf("關閉：%+v %v", s, err)
	}
	if v, _ := s.Value("mode-switch-hint"); v != "off" {
		t.Fatalf("命令列的值：%q", v)
	}
	if err := s.Set("mode-switch-hint", "maybe"); err == nil {
		t.Fatal("不認得的值應拒絕")
	}
	if err := s.Set("mode-switch-hint", "on"); err != nil || !s.ModeSwitchHint {
		t.Fatalf("打開：%+v %v", s, err)
	}
}
