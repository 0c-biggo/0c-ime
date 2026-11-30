package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #83：鍵盤排列預設標準；舊設定檔沒有欄位時不變；選倚天 41 鍵、許氏（#183）可保存、改回。
func TestKeyboardLayoutDefaultsStandardAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if s, err := Load(path); err != nil || s.KeyboardLayout != LayoutStandard {
		t.Fatalf("預設標準排列：%+v %v", s, err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"mixed_input":true,"future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(path); err != nil || s.KeyboardLayout != LayoutStandard {
		t.Fatalf("舊設定檔：%+v %v", s, err)
	}
	for _, value := range []string{"eten", "standard", "hsu", "pinyin", "eten"} {
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set("keyboard-layout", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.KeyboardLayout != value || !back.MixedInput {
			t.Fatalf("重新讀取：%+v %v", back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"keyboard_layout": "`+value+`"`) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("settings.json：%s", b)
		}
	}
	var s Settings
	if err := s.Set("keyboard-layout", "eten26"); err == nil {
		t.Fatal("不認得的排列應拒絕")
	}
}

// 較新版本寫入本版不認得的排列：退回標準排列，存檔時原值保留。
func TestKeyboardLayoutUnknownValueKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"schema":1,"keyboard_layout":"eten26"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.KeyboardLayout != LayoutStandard {
		t.Fatalf("讀不懂的排列用標準：%+v %v", s, err)
	}
	if err := s.Set("esc-clear", "off"); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"keyboard_layout":"eten26"`) && !strings.Contains(string(b), `"keyboard_layout": "eten26"`) {
		t.Fatalf("原值應保留：%s", b)
	}
}

// 倚天 41 鍵時，中英混打與 Emoji 選單（含子選項）標為停用並附原因；值保留，切回標準排列就照舊可改。
func TestETenDisablesMixedAndEmojiItems(t *testing.T) {
	s := Default()
	s.CJKLatinSpace = true // 自動加空格關閉時「游標前的英數後也加空格」也停用；這裡只看排列
	s.MixedInput = true
	s.Set("toggle-key", ToggleRight) // macOS 預設不用 Shift，開始模式另外停用（#184）；這裡只看倚天
	disabled := func(s Settings) map[string]string {
		out := map[string]string{}
		for _, it := range s.Items() {
			if it.Disabled {
				out[it.Key] = it.DisabledReason
			}
		}
		return out
	}
	// 標準排列時混打起作用，只有空白鍵選字（#288）與打錯注音時提示（#300）停用；倚天時混打停用，兩者恢復。
	if d := disabled(s); len(d) != 2 || d["space-selects"] != mixedSpaceReason || d["zhuyin-error-hint"] != zhuyinHintMixedReason {
		t.Fatalf("標準排列只有空白鍵選字與打錯注音時提示因混打停用：%v", d)
	}
	if err := s.Set("keyboard-layout", "eten"); err != nil {
		t.Fatal(err)
	}
	d := disabled(s)
	// 不打聲調（#150）只在標準排列有效，倚天時也停用。
	if len(d) != 4 || d["mixed-input"] != "倚天 41 鍵時關閉" || d["emoji-shortcut"] != "倚天 41 鍵時關閉" || d["emoji-equals-first"] == "" || d["toneless"] != "倚天 41 鍵時關閉" {
		t.Fatalf("倚天停用混打與 Emoji：%v", d)
	}
	for _, it := range s.Items() {
		if it.Key == "mixed-input" && it.Value != "on" || it.Key == "emoji-shortcut" && it.Value != "equals" {
			t.Fatalf("停用時仍回報設定檔中的值：%+v", it)
		}
	}
	if err := s.Set("keyboard-layout", "standard"); err != nil {
		t.Fatal(err)
	}
	if d := disabled(s); len(d) != 2 || d["space-selects"] != mixedSpaceReason || d["zhuyin-error-hint"] != zhuyinHintMixedReason || !s.MixedInput || s.EmojiShortcut != "equals" {
		t.Fatalf("切回標準排列恢復原本的值：%v %+v", d, s)
	}
}

// #183：許氏只停用中英混打（聲調在字母鍵上）與只限標準排列的不打聲調（#150）；= 不是注音鍵，Emoji 選單照舊。值保留，切回標準排列照舊。
func TestHsuDisablesOnlyMixedInput(t *testing.T) {
	s := Default()
	s.CJKLatinSpace = true // 自動加空格關閉時「游標前的英數後也加空格」也停用；這裡只看排列
	s.MixedInput = true
	s.Set("toggle-key", ToggleRight)
	if err := s.Set("keyboard-layout", "hsu"); err != nil {
		t.Fatal(err)
	}
	var disabled []string
	for _, it := range s.Items() {
		if it.Disabled {
			disabled = append(disabled, it.Key+"："+it.DisabledReason)
		}
		if it.Key == "mixed-input" && it.Value != "on" {
			t.Fatalf("停用時仍回報設定檔中的值：%+v", it)
		}
		if it.Key == "keyboard-layout" && it.ValueLabels["hsu"] != "許氏" {
			t.Fatalf("排列的顯示名稱：%+v", it.ValueLabels)
		}
	}
	// 不打聲調（#150）只在標準排列有效，許氏時也停用。
	if strings.Join(disabled, "、") != "mixed-input：許氏排列時關閉、toneless：許氏排列時關閉" {
		t.Fatalf("許氏只停用混打：%v", disabled)
	}
}

// #324：漢語拼音只停用中英混打（字母都是拼音），原因指向鍵盤排列；不打聲調照常可設（拼音時它決定空白是一聲還是
// 不打聲調就完成），打錯注音時提示也照常（拼音的聲調收不成音節時用它提示）。值保留，切回標準排列照舊。
func TestPinyinDisablesOnlyMixedInput(t *testing.T) {
	s := Default()
	s.CJKLatinSpace = true // 自動加空格關閉時「游標前的英數後也加空格」也停用；這裡只看排列
	s.MixedInput, s.Toneless = true, true
	s.Set("toggle-key", ToggleRight)
	if err := s.Set("keyboard-layout", "pinyin"); err != nil {
		t.Fatal(err)
	}
	var disabled []string
	for _, it := range s.Items() {
		if it.Disabled {
			disabled = append(disabled, it.Key+"："+it.DisabledReason+"（"+it.DisabledBy+"）")
		}
		if it.Key == "keyboard-layout" && it.ValueLabels["pinyin"] != "漢語拼音" {
			t.Fatalf("排列的顯示名稱：%+v", it.ValueLabels)
		}
	}
	if strings.Join(disabled, "、") != "mixed-input：漢語拼音時關閉（keyboard-layout）" {
		t.Fatalf("漢語拼音只停用混打：%v", disabled)
	}
	if err := s.Set("keyboard-layout", "standard"); err != nil {
		t.Fatal(err)
	}
	if !s.MixedInput || !s.Toneless {
		t.Fatalf("切回標準排列值照舊：%+v", s)
	}
}

// #370：小鶴雙拼同漢語拼音，只停用中英混打，原因指向鍵盤排列；不打聲調照常可設（開啟時每兩鍵就換成字），
// 打錯注音時提示也照常。值存得回 settings.json，切回標準排列照舊。
func TestXiaoheDisablesOnlyMixedInput(t *testing.T) {
	s := Default()
	s.CJKLatinSpace = true // 自動加空格關閉時「游標前的英數後也加空格」也停用；這裡只看排列
	s.MixedInput, s.Toneless = true, true
	s.Set("toggle-key", ToggleRight)
	if err := s.Set("keyboard-layout", LayoutXiaohe); err != nil {
		t.Fatal(err)
	}
	var disabled []string
	for _, it := range s.Items() {
		if it.Disabled {
			disabled = append(disabled, it.Key+"："+it.DisabledReason+"（"+it.DisabledBy+"）")
		}
		if it.Key == "keyboard-layout" && it.ValueLabels[LayoutXiaohe] != "小鶴雙拼" {
			t.Fatalf("排列的顯示名稱：%+v", it.ValueLabels)
		}
	}
	if strings.Join(disabled, "、") != "mixed-input：小鶴雙拼時關閉（keyboard-layout）" {
		t.Fatalf("小鶴雙拼只停用混打：%v", disabled)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back Settings
	if err := json.Unmarshal(b, &back); err != nil || back.KeyboardLayout != LayoutXiaohe {
		t.Fatalf("settings.json 存回 xiaohe：%v %q", err, back.KeyboardLayout)
	}
	if err := s.Set("keyboard-layout", "standard"); err != nil {
		t.Fatal(err)
	}
	if !s.MixedInput || !s.Toneless {
		t.Fatalf("切回標準排列值照舊：%+v", s)
	}
}
