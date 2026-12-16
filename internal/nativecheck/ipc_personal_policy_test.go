//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 自訂詞仍受私人欄位、暫停學習、英文補字開關約束。
func TestEnglishAutocompleteVocabRespectsGates(t *testing.T) {
	s := vocabAutocompleteSession(t, 0, "pCloud")
	if snap := s.send(proto.Request{Type: proto.Key, Key: "p", Private: true}); snap.Handled || snap.Candidates != nil {
		t.Errorf("私人欄位：%+v", snap)
	}
	s = vocabAutocompleteSession(t, 0, "pCloud")
	s.send(proto.Request{Type: proto.Pause, On: true})
	if snap := s.typeKeys("pc"); snap.Handled || snap.Candidates != nil {
		t.Errorf("暫停學習：%+v", snap)
	}
	s = englishModeBox(t, 0, autocompleteWords(), "")
	addEnglishVocab(t, s, "pCloud")
	if snap := s.typeKeys("pc"); snap.Handled || snap.Candidates != nil {
		t.Errorf("英文補字關閉：%+v", snap)
	}
}
