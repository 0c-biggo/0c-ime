//go:build zigen

package settings

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// 靈犀字根的設定：拿掉只對注音有作用的 13 項，其他項目的鍵與預設值不變，畫面上的文字不提注音。
func TestZigenItems(t *testing.T) {
	removed := []string{"selection", "punctuation", "mixed-input", "chinese-completion", "right-accepts-rewrite", "toneless", "personal-learning",
		"keyboard-layout", "style-shift-delete", "fuzzy-z-zh", "fuzzy-c-ch", "fuzzy-s-sh", "fuzzy-en-eng"}
	s := Default()
	for _, key := range removed {
		var se *SetError
		if err := s.Set(key, "on"); !errors.As(err, &se) || se.Code != "unknown_key" {
			t.Errorf("set %s：%v", key, err)
		}
		if _, ok := Keys()[key]; ok {
			t.Errorf("Keys 還有 %s", key)
		}
	}
	for goos, want := range map[string]int{"linux": 32, "windows": 33, "darwin": 33} {
		items := s.itemsOn(goos)
		if len(items) != want {
			t.Errorf("%s 有 %d 項，應為 %d", goos, len(items), want)
		}
		for _, it := range items {
			texts := []string{it.Label, it.Description, strings.Join(it.Keywords, " ")}
			for _, m := range []map[string]string{it.ValueLabels, it.ValueHints} {
				for _, text := range m {
					texts = append(texts, text)
				}
			}
			if text := strings.Join(texts, "\n"); strings.Contains(text, "注音") || strings.Contains(text, "聲調") {
				t.Errorf("%s %s：%s", goos, it.Key, text)
			}
			if it.Locked || it.HelpURL != "" {
				t.Errorf("%s %s 被鎖住或有說明連結：%+v", goos, it.Key, it)
			}
		}
	}
}

// 沒有輸入習慣，每一項都能直接改、存檔後讀回來。
func TestZigenEveryItemCanBeSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := Default()
	want := map[string]string{}
	for _, it := range s.Items() {
		value := it.Values[len(it.Values)-1]
		if value == it.Value {
			value = it.Values[0]
		}
		if err := s.Set(it.Key, value); err != nil {
			t.Fatalf("%s=%s：%v", it.Key, value, err)
		}
		want[it.Key] = value
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range loaded.Items() {
		if it.Value != want[it.Key] {
			t.Errorf("%s 讀回 %s，存的是 %s", it.Key, it.Value, want[it.Key])
		}
	}
}
