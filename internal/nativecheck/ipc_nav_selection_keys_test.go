//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import "testing"

// 英文模式的自動補字候選只能用 Tab 接受，數字是文字：不標鍵。
func TestSelectionKeysEnglishAutocompleteUnlabeled(t *testing.T) {
	s := autocompleteSession(t, ipcAltKeys)
	snap := s.typeKeys("hel")
	if snap.Candidates == nil {
		t.Fatal("要有補字候選")
	}
	if got := itemKeys(snap); got != "" {
		t.Fatalf("英文補字不標鍵：%q", got)
	}
}
