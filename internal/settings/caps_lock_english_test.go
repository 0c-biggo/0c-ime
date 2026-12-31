package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// #173：「Caps Lock 開著時直接打英文」預設關閉，舊設定檔沒有欄位時也是關；可以開、改回，讀不懂的值退回預設並保留原文。
// 只有 Windows、Linux 有這一項，macOS 一律打大寫英文（#84）。
func TestCapsLockEnglishDefaultsOffAndPersists(t *testing.T) {
	if !CapsLockEnglishSetting("windows") || !CapsLockEnglishSetting("linux") || CapsLockEnglishSetting("darwin") {
		t.Fatal("只有 Windows、Linux 有這一項")
	}
	if !CapsLockEnglishSetting(runtime.GOOS) {
		t.Skip("macOS 沒有這一項")
	}
	path := filepath.Join(t.TempDir(), FileName)
	if s, err := Load(path); err != nil || s.CapsLockEnglish {
		t.Fatalf("預設關閉：%+v %v", s, err)
	}
	if v, _ := Default().Value("caps-lock-english"); v != "off" {
		t.Fatalf("命令列預設值：%q", v)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"selection":"statistical","future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"on", "off", "on"} {
		s, err := Load(path)
		if err != nil || (value == "on") == s.CapsLockEnglish {
			t.Fatalf("改之前：%+v %v", s, err)
		}
		if err := s.Set("caps-lock-english", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.CapsLockEnglish != (value == "on") || back.Selection != Statistical {
			t.Fatalf("重新讀取：%+v %v", back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"caps_lock_english": `+map[string]string{"on": "true", "off": "false"}[value]) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("settings.json：%s", b)
		}
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"caps_lock_english":"yes"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.CapsLockEnglish {
		t.Fatalf("讀不懂的值退回預設：%+v %v", s, err)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"caps_lock_english": "yes"`) {
		t.Fatalf("讀不懂的原值應保留：%s", b)
	}
	if d := Default(); d.Set("caps-lock-english", "maybe") == nil {
		t.Fatal("不認得的值應拒絕")
	}
	items := Default().Items()
	for i, it := range items {
		if it.Key == "caps-lock-english" {
			if it.Value != "off" || it.Default != "off" || !strings.Contains(it.Description, "Caps Lock 開著時暫時打英文") || items[i-1].Key != "ctrl-punctuation" {
				t.Fatalf("設定程式的項目：%+v", it)
			}
			return
		}
	}
	t.Fatal("設定程式看不到 Caps Lock 的開關")
}

// #477 解除系統鎖定是獨立的偏好，不能因更換輸入習慣而開啟，也不改變 #173。
func TestCapsLockOffOnZhuyin(t *testing.T) {
	const key = "caps-lock-off-on-zhuyin"
	path := filepath.Join(t.TempDir(), FileName)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := s.Value(key); !ok || v != "off" {
		t.Fatalf("新安裝應預設關閉，得到 %q", v)
	}
	before := s.ProfileFingerprint()
	for _, value := range []string{"on", "off"} {
		if err := s.Set(key, value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		s, err = Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Value(key); got != value || s.ProfileFingerprint() != before || s.CapsLockEnglish {
			t.Fatalf("重讀得到 %q 或改動了輸入習慣", got)
		}
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"caps_lock_english":true,"caps_lock_off_on_zhuyin":"future"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Value(key); got != "off" || !s.CapsLockEnglish {
		t.Fatalf("不認得的值應用關閉，保留舊的英文開關，得到 %q", got)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"caps_lock_off_on_zhuyin": "future"`) {
		t.Fatalf("未知值未保留：%s %v", b, err)
	}
}

func TestCapsLockOffOnZhuyinNeedsShiftOnlyOnMac(t *testing.T) {
	s := Default()
	s.ToggleKey = ToggleNone
	const key = "caps-lock-off-on-zhuyin"
	for _, platform := range []string{"linux", "windows", "darwin"} {
		reason := s.disabledReasonOn(platform, key)
		if (reason != "") != (platform == "darwin") || reason != "" && disabledBy(reason) != "toggle-key" {
			t.Errorf("%s 不用 Shift 的停用原因 %q", platform, reason)
		}
	}
	s.ToggleKey = ToggleLeft
	if reason := s.disabledReasonOn("darwin", key); reason != "" {
		t.Errorf("macOS 可使用左 Shift 時不應停用：%s", reason)
	}
}
