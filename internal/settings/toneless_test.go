package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #150：「不打聲調也能選字」預設關閉，舊設定檔沒有欄位時也是關；可以開、改回，讀不懂的值退回預設並保留原文。
// 開著時設定程式的中英混打反灰（與混打二選一），已儲存的 mixed_input 不動。
func TestTonelessDefaultsOffAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if s, err := Load(path); err != nil || s.Toneless {
		t.Fatalf("預設關閉：%+v %v", s, err)
	}
	if v, _ := Default().Value("toneless"); v != "off" {
		t.Fatalf("命令列預設值：%q", v)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"mixed_input":true,"future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"on", "off", "on"} {
		s, err := Load(path)
		if err != nil || (value == "on") == s.Toneless {
			t.Fatalf("改之前：%+v %v", s, err)
		}
		if err := s.Set("toneless", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.Toneless != (value == "on") || !back.MixedInput {
			t.Fatalf("重新讀取（混打的值不動）：%+v %v", back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"toneless": `+map[string]string{"on": "true", "off": "false"}[value]) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("settings.json：%s", b)
		}
		var mixed Item
		for _, it := range back.Items() {
			if it.Key == "mixed-input" {
				mixed = it
			}
		}
		if mixed.Disabled != (value == "on") || (value == "on") != (mixed.DisabledReason == "不打聲調時關閉") {
			t.Fatalf("不打聲調時混打反灰：%+v", mixed)
		}
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"toneless":"yes"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.Toneless {
		t.Fatalf("讀不懂的值退回預設：%+v %v", s, err)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"toneless": "yes"`) {
		t.Fatalf("讀不懂的原值應保留：%s", b)
	}
	if d := Default(); d.Set("toneless", "maybe") == nil {
		t.Fatal("不認得的值應拒絕")
	}
	for _, it := range Default().Items() {
		if it.Key == "toneless" {
			if it.Value != "off" || it.Default != "off" || !strings.Contains(it.Description, "聲調可打可不打") ||
				!strings.Contains(settingsReference(t), "送出請按 Enter") || !strings.Contains(settingsReference(t), "開啟時中英混打不能用") { // 細節在設定參考文件（#362）
				t.Fatalf("設定程式的項目：%+v", it)
			}
			return
		}
	}
	t.Fatal("設定程式看不到不打聲調的開關")
}

// #207：不打聲調時反灰的中英混打指向「不打聲調也能選字」，設定程式據此連到「選字」頁；排列造成的停用照舊指向鍵盤排列。
func TestTonelessDisabledMixedInputNamesItsCause(t *testing.T) {
	s := Default()
	s.Toneless, s.MixedInput = true, true
	for _, it := range s.Items() {
		if it.Key == "mixed-input" && (it.DisabledBy != "toneless" || it.DisabledReason != "不打聲調時關閉") {
			t.Fatalf("混打指向不打聲調：%+v", it)
		}
	}
	s.KeyboardLayout = LayoutHsu
	for _, it := range s.Items() {
		if (it.Key == "mixed-input" || it.Key == "toneless") && it.DisabledBy != "keyboard-layout" {
			t.Fatalf("許氏時指向鍵盤排列：%+v", it)
		}
	}
}

// 倚天與標準排列都能開聲調選填，許氏停用，設定值保留。
func TestTonelessByLayout(t *testing.T) {
	for _, tc := range []struct{ layout, reason, mixedReason string }{
		{LayoutETen, "", "倚天 41 鍵時關閉"},
		{LayoutHsu, "許氏排列時關閉", "許氏排列時關閉"},
		{LayoutStandard, "", "不打聲調時關閉"},
	} {
		s := Default()
		s.Toneless, s.MixedInput = true, true
		if err := s.Set("keyboard-layout", tc.layout); err != nil {
			t.Fatal(err)
		}
		for _, it := range s.Items() {
			if it.Key == "toneless" && (it.DisabledReason != tc.reason || it.Disabled != (tc.reason != "") || it.Value != "on") {
				t.Fatalf("%s：%+v", tc.layout, it)
			}
			if it.Key == "mixed-input" && it.DisabledReason != tc.mixedReason {
				t.Fatalf("%s 混打的原因以排列為準：%+v", tc.layout, it)
			}
		}
	}
}
