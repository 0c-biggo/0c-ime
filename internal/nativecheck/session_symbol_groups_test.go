//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 用編輯後留下的字面文字開啟 ↓，核對每一頁實際顯示的順序。
func probeAlternatives(t *testing.T, s *touchProbe, symbol string) []string {
	t.Helper()
	s.send(proto.Request{Type: proto.Cancel})
	s.fixture("literal", symbol)
	snap := s.key(proto.KeyDown)
	var result []string
	for page := 0; ; page++ {
		c := snap.Candidates
		if c == nil || c.Page != page || len(c.Items) == 0 {
			t.Fatalf("%q page %d: %+v", symbol, page, c)
		}
		for _, it := range c.Items {
			result = append(result, it.Text)
		}
		if page+1 >= c.Pages {
			return result
		}
		snap = s.send(proto.Request{Type: proto.Page, Index: page + 1})
	}
}

func symbolRunes(group string) []string {
	var out []string
	for _, r := range group {
		out = append(out, string(r))
	}
	return out
}

// 新增的各組排在最前面：同時列在舊組裡的符號，↓ 仍列原本那一組。
func TestSymbolHomesUnchangedByMicrosoftGroups(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0")
	for _, c := range []struct{ sym, mate, not string }{
		{"↑", "←", "｜"},
		{"↓", "→", "｜"},
		{"〈", "（", "＜"},
		{"》", "）", "＞"},
		{"︿", "……", "＜"},
		{"—", "——", "～"},
		{"×", "＊", ""},
		{"↖", "＼", ""},
	} {
		alts := probeAlternatives(t, s, c.sym)
		if alts[0] != c.sym || !slices.Contains(alts, c.mate) || c.not != "" && slices.Contains(alts, c.not) {
			t.Errorf("%q 的同組：%q", c.sym, alts)
		}
	}
}

// 0.2.17 的 symbolGroups 原文。#406 只能在既有清單尾端補字：每個原本就有同組的符號，
// 按 ↓ 的清單要以 0.2.17 的清單開頭，號碼才不會變（閘門發現「–」換了組，在 ～ 上選了 – 換不回 ～）。
var symbolGroups0217 = [][]string{
	symbolRunes("「『﹁﹃“‘"), symbolRunes("」』﹂﹄”’"),
	symbolRunes("（〔【〈《［｛"), symbolRunes("）〕】〉》］｝"),
	symbolRunes("，、﹐､"), symbolRunes("。．｡⋯…"), symbolRunes("？！﹖﹗／/"), symbolRunes("：；﹕﹔"), symbolRunes("～〜—–－"), symbolRunes("＆&﹠"),
	{"……", "⋯⋯", "…", "⋯", "︿", "^"},
	{"——", "—", "―", "─", "－", "＿", "←", "→", "_"},
	symbolRunes("←→↑↓"),
	symbolRunes("ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄐㄑㄒㄓㄔㄕㄖㄗㄘㄙㄧㄨㄩㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥㄦˉˊˇˋ˙"),
}

func TestSymbolListsKeep0217ListsAsPrefix(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0")
	seen := map[string]bool{}
	for _, g := range symbolGroups0217 {
		for _, sym := range g {
			if seen[sym] {
				continue
			}
			seen[sym] = true
			var home []string
			for i := len(symbolGroups0217) - 1; i >= 0; i-- {
				if slices.Contains(symbolGroups0217[i], sym) {
					home = symbolGroups0217[i]
					break
				}
			}
			old := []string{sym}
			for _, item := range home {
				if item != sym {
					old = append(old, item)
				}
			}
			if got := probeAlternatives(t, s, sym); len(got) < len(old) || !slices.Equal(got[:len(old)], old) {
				t.Errorf("%q 的清單要以 0.2.17 的 %q 開頭：%q", sym, old, got)
			}
		}
	}
}

// 每組取一個可開啟該組的符號，再逐一查所有成員是否都收在分頁選單。
func TestSymbolMenuKeepsEveryGroupSymbol(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0")
	for _, seed := range append(symbolRunes("＝＋＠＃＄％＊＼｜＜＞「」（），。？：～＆"), "——", "……", "←", "ㄅ") {
		if item := s.query("touch_probe\tsymbol_group_missing\t" + seed); item != "" {
			t.Errorf("符號選單少了 %q（%q 組）", item, seed)
		}
	}
}
