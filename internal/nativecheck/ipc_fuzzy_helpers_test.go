//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func allPairs() fuzzy.Config {
	var c fuzzy.Config
	for _, p := range fuzzy.Pairs() {
		c = c.With(p, fuzzy.Select)
	}
	return c
}

func autoConfig(pairs ...fuzzy.Pair) fuzzy.Config {
	var c fuzzy.Config
	for _, p := range pairs {
		c = c.With(p, fuzzy.Auto)
	}
	return c
}

type fzWord = sessiontest.FuzzyWord

// 配對位元與 core/native/zhuyin.h 的 zc_expand 相同。兩組遮罩各占四位，
// 由測試服務設定，引擎照實際輸入框的流程決定展開哪些近音。
func fuzzyBox(t *testing.T, cfg fuzzy.Config, lex *lexicon.Mem, sys *lm.Mem) *sessionBox {
	t.Helper()
	p := basicStyle()
	bits := styleBits(p.Behavior, 0)
	for _, pair := range fuzzy.Pairs() {
		switch cfg.Mode(pair) {
		case fuzzy.Select:
			bits |= 1 << (12 + pair)
		case fuzzy.Auto:
			bits |= 1 << (16 + pair)
		}
	}
	data := sessionData(t, func() (*lexicon.Mem, *lm.Mem) { return lex, sys })
	user := filepath.Join(t.TempDir(), "user.json")
	e := connectEngine(t, startStyledIPC(t, data, ipcNoErrorHint, user, p, bits))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

func fuzzySession(t *testing.T, cfg fuzzy.Config, extra ...fzWord) *sessionBox {
	t.Helper()
	lex, sys := sessiontest.FuzzyLexicon(extra...)
	return fuzzyBox(t, cfg, lex, sys)
}

func autoSession(t *testing.T, cfg fuzzy.Config, typed string, extra ...fzWord) *sessionBox {
	t.Helper()
	return fuzzySession(t, cfg, append(sessiontest.FuzzyFillers(typed), extra...)...)
}

const fzPageSize = 10

func fzStyled(snap proto.Snapshot, style string) string {
	var text strings.Builder
	for _, seg := range snap.Preedit {
		if seg.Style == style {
			text.WriteString(seg.Text)
		}
	}
	return text.String()
}

type fuzzyStore struct {
	PhraseOrder []string
	Readings    map[string]bool
	Picked      map[string][]string
	Phrases     map[string]string
	Uni, Uses   map[string]float64
	Rejects     map[string]int
	Corrections map[string]json.RawMessage
}

func fzLearning(t *testing.T, s *sessionBox) fuzzyStore {
	t.Helper()
	e := s.engine
	e.advance(e.conn)
	var st fuzzyStore
	b, err := os.ReadFile(e.user)
	// 私密欄位、暫停學習或整句都是輔助修正時可能完全沒有寫檔。
	if os.IsNotExist(err) {
		return st
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func fzType(s *sessionBox, syls string) proto.Snapshot {
	var snap proto.Snapshot
	for _, y := range strings.Fields(syls) {
		snap = s.reading(y)
	}
	return snap
}

// fzList 在 from 開啟長度為 length 的候選並收集所有頁；視窗停在最後一頁。
func fzList(s *sessionBox, from, length int) []proto.CandidateItem {
	s.send(proto.Request{Type: proto.Cursor, To: from})
	snap := s.send(proto.Request{Type: proto.Candidates, Length: length})
	if snap.Candidates == nil {
		return nil
	}
	items := slices.Clone(snap.Candidates.Items)
	for p := 1; p < snap.Candidates.Pages; p++ {
		items = append(items, s.send(proto.Request{Type: proto.Page, Index: p}).Candidates.Items...)
	}
	if length > 1 {
		// 混合清單的單字排在多字詞之後，最後可能還有原樣注音。
		for i, it := range items {
			if it.Label == proto.CandidateReading || utf8.RuneCountInString(it.Text) == 1 {
				return items[:i]
			}
		}
	}
	return items
}

func fzFind(items []proto.CandidateItem, text string) (proto.CandidateItem, bool) {
	for _, it := range items {
		if it.Text == text {
			return it, true
		}
	}
	return proto.CandidateItem{}, false
}

func exactOnly(items []proto.CandidateItem) []string {
	var out []string
	for _, it := range items {
		if it.Note == "" {
			out = append(out, it.Text)
		}
	}
	return out
}

func fzSelect(t *testing.T, s *sessionBox, from, length int, text string) proto.CandidateItem {
	t.Helper()
	items := fzList(s, from, length)
	it, ok := fzFind(items, text)
	if !ok {
		t.Fatalf("位置 %d 長度 %d 的候選沒有 %q：%+v", from, length, text, items)
	}
	if snap := s.send(proto.Request{Type: proto.Select, Index: it.ID}); snap.Candidates != nil || snap.Commit != "" {
		t.Fatalf("選取 %q 後應關閉候選並保留組字：%+v", text, snap)
	}
	s.key(proto.KeyEnd) // 回到句尾繼續輸入
	return it
}

// fzLiteral 在目前位置插入一個英數字面符號（切英文、打字、切回注音），與使用者實際操作相同。
func fzLiteral(s *sessionBox, text string) {
	s.send(proto.Request{Type: proto.Toggle})
	s.typeKeys(text)
	s.send(proto.Request{Type: proto.Toggle})
}
