//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

const ipcEnglishAutocomplete = 4

// 模擬跨日學習。這個位元只傳給 style，避免同時啟用 flags 的十分鐘時鐘。
const ipcDailyClock = 1 << 11

// 混打會依英文詞是否存在、詞頻和中文讀音決定一串按鍵如何切分。
// 沿用各案例的小詞表。未指定英文詞表時載入服務內建的詞典。
func mixedData(t *testing.T, lex *lexicon.Mem, sys *lm.Mem, words []english.Word) string {
	t.Helper()
	dir := sessionData(t, func() (*lexicon.Mem, *lm.Mem) { return lex, sys })
	if len(words) > 0 {
		dict := english.New(words)
		src := englishpack.Source{Name: "fixture", Version: "1", URL: "local", Attribution: "fixture", License: "fixture", SHA256: englishpack.Sum(dict.Encode())}
		m := englishpack.Manifest{Ranking: "fixture", Sources: []englishpack.Source{src}}
		if err := englishpack.Write(filepath.Join(dir, "english"), dict, m, []byte("fixture")); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func openMixed(t *testing.T, data func(*testing.T) string) *sessionBox {
	t.Helper()
	return mixedDataBox(t, data(t), ipcMixedInput, false, "")
}

func mixedDataBox(t *testing.T, data string, flags int, ctrl bool, seed string) *sessionBox {
	t.Helper()
	dir := t.TempDir()
	if seed != "" {
		dataWrite(t, dir, "user.json", []byte(seed))
	}
	return startDataBox(t, data, filepath.Join(dir, "user.json"), flags, ctrl)
}

func startDataBox(t *testing.T, data, user string, flags int, ctrl bool) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.CtrlPunctuation = ctrl
	bits := styleBits(p.Behavior, flags) | (flags & ipcDailyClock)
	flags = (flags &^ ipcDailyClock) | ipcNoErrorHint
	e := connectEngine(t, startStyledIPC(t, data, flags, user, p, bits))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

func ctrlBox(t *testing.T, flags int) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.CtrlPunctuation = true
	return openStyledBox(t, sessiontest.Basic, flags, p)
}

func escapeBox(t *testing.T, keep bool) *sessionBox {
	t.Helper()
	p := basicStyle()
	p.Behavior.EscClear = !keep
	return openStyledBox(t, sessiontest.Basic, 0, p)
}

func knownToken(key, word string) string {
	return fmt.Sprintf(`{"Format":8,"Time":1700000000,"TimeSet":true,"English":{%q:{"Text":%q,"Confirmed":3,"Days":2,"Updated":1700000000,"Day":19675}}}`, key, word)
}

func knownSpelling(t *testing.T, st learningFile, key, word string) bool {
	t.Helper()
	var record struct {
		Text            string
		Confirmed, Days float64
		Suspicious      bool
	}
	if err := json.Unmarshal(st.English[key], &record); err != nil {
		t.Fatalf("%s 英文紀錄 %v %s", key, err, st.English[key])
	}
	return record.Text == word && !st.Tombstones[key] && !record.Suspicious && record.Confirmed >= 2.5 && record.Days >= 1.5
}

func assertNoZhuyinLearned(t *testing.T, s *sessionBox, literal string) {
	t.Helper()
	s.engine.advance(s.engine.conn)
	b := dataRead(t, filepath.Dir(s.engine.user), "user.json")
	if strings.ContainsAny(string(b), literal) {
		t.Fatalf("原樣注音不得進個人資料 %s", b)
	}
}
