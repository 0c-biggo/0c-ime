//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func autocompleteWords() []english.Word {
	return []english.Word{{Text: "hello", Weight: 100}, {Text: "help", Weight: 50}, {Text: "world", Weight: 10}}
}

func autocompleteSession(t *testing.T, flags int) *sessionBox {
	t.Helper()
	return englishModeBox(t, flags|ipcAutocomplete, autocompleteWords(), "")
}

func englishModeBox(t *testing.T, flags int, words []english.Word, seed string) *sessionBox {
	t.Helper()
	lex, sys := sessiontest.Basic()
	s := mixedDataBox(t, mixedData(t, lex, sys, words), flags, false, seed)
	s.send(proto.Request{Type: proto.Mode, On: true})
	return s
}

func mixedDays(t *testing.T) *sessionBox {
	t.Helper()
	return mixedDataBox(t, sessionData(t, sessiontest.Basic), ipcMixedInput|ipcDailyClock, false, "")
}

type englishEvidence struct {
	Text                   string
	Confirmed, Days, Usage float64
	DayConfirmed           int
	Suspicious             bool
}

type englishRecords struct {
	Format     int
	English    map[string]englishEvidence
	Uni        map[string]float64
	Tombstones map[string]bool
}

func (st englishRecords) known(word string) bool {
	key := strings.ToLower(word)
	e := st.English[key]
	if st.Tombstones[key] {
		return false
	}
	if e.Suspicious {
		return e.Confirmed >= 7.5 && e.Days >= 3.5
	}
	return e.Confirmed >= 2.5 && e.Days >= 1.5
}

// 等待 C 服務的延遲存檔。私人欄位、未送出或暫停學習等案例可能完全沒有寫入。
// 使用 ipcDailyClock 的案例每次觸發存檔也會讓下一次按鍵落在隔天。
func (s *sessionBox) englishRecords() englishRecords {
	e := s.engine
	e.Helper()
	e.advance(e.conn)
	var st englishRecords
	b, err := os.ReadFile(e.user)
	if os.IsNotExist(err) {
		return st
	}
	if err != nil {
		e.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil || st.Format != 8 {
		e.Fatalf("個人檔格式 %d，讀取錯誤 %v", st.Format, err)
	}
	return st
}

func snapCandidates(snap proto.Snapshot) []string {
	if snap.Candidates == nil {
		return nil
	}
	return itemTexts(snap)
}
