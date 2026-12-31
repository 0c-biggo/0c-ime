//go:build nativecheck || nativegolden

package nativecheck

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
)

// #278、#282：Windows 的 TestKeyDown 依據 idle_keys 或 idle_keys_full_width
// 決定哪些鍵要送進核心。每一組設定都以全新的輸入框逐一按下 94 個可見 ASCII 鍵。
type idleCase struct {
	layout                                               int
	style, letter                                        string
	mixed, toneless, shift, all, emoji, wide, individual bool
}

func (c idleCase) command(t *testing.T) string {
	t.Helper()
	var rules []byte
	if c.style != "" {
		p, ok := inputstyle.Get(c.style)
		if !ok {
			t.Fatal(c.style)
		}
		if c.wide {
			p.Rules.ShiftSpace = "fullwidth"
		}
		if c.letter != "" {
			p.Rules.ShiftLetter = c.letter
		}
		var err error
		rules, err = json.Marshal(p.Rules)
		if err != nil {
			t.Fatal(err)
		}
	}
	return fmt.Sprintf("idle\t%d,%d,%d,%d,%d,%d,%d,%d\t%s", c.layout, btoi(c.mixed), btoi(c.toneless), btoi(c.shift), btoi(c.all), btoi(c.emoji), btoi(c.wide), btoi(c.individual), rules)
}

func checkIdle(t *testing.T, cases []idleCase) map[idleCase]string {
	t.Helper()
	var commands []string
	for _, c := range cases {
		commands = append(commands, c.command(t))
	}
	lines := decodeLines(t, modelFiles(t, t.TempDir()), commands)[1:]
	keys := make(map[idleCase]string, len(cases))
	for i, c := range cases {
		fields := strings.Split(lines[i], "\t")
		if len(fields) != 2+btoi(c.wide) {
			t.Fatalf("%+v 回覆 %q", c, lines[i])
		}
		if _, dup := keys[c]; dup {
			t.Fatalf("重複設定 %+v", c)
		}
		keys[c] = fields[0]
		for k := '!'; k <= '~'; k++ {
			got := strings.ContainsRune(fields[1], k)
			if got != strings.ContainsRune(keys[c], k) {
				t.Fatalf("%+v 按鍵 %q 實際 handled=%v，清單 %q", c, k, got, keys[c])
			}
			if c.wide && !got {
				t.Fatalf("%+v 全形應處理 %q", c, k)
			}
		}
		if c.wide && fields[2] != "0123456789*+-./" {
			t.Fatalf("%+v 全形數字鍵盤只處理了 %q", c, fields[2])
		}
	}
	return keys
}

var idleStyles = []string{"0c", "microsoft", "chewing", "mcbopomofo", "macos"}

func TestIdleKeysFullWidthMatchSession(t *testing.T) {
	var cases []idleCase
	for l := range 5 {
		for _, style := range idleStyles {
			for _, letter := range []string{"", "inline", "commit", "lower"} {
				for _, opts := range []idleCase{
					{}, {mixed: true}, {mixed: true, toneless: true}, {shift: true},
					{mixed: true, shift: true}, {shift: true, all: true}, {mixed: true, shift: true, all: true},
				} {
					opts.layout, opts.style, opts.letter, opts.wide = l, style, letter, true
					for _, emoji := range []bool{false, true} {
						opts.emoji = emoji
						cases = append(cases, opts)
					}
				}
			}
		}
	}
	checkIdle(t, cases)
}

func TestAllSymbolsHalfwidthReachesSessionsAndIdleKeys(t *testing.T) {
	var cases []idleCase
	for l := range 5 {
		for _, style := range idleStyles {
			for _, mixed := range []bool{false, true} {
				for _, emoji := range []bool{false, true} {
					cases = append(cases, idleCase{layout: l, style: style, mixed: mixed, shift: true, all: true, emoji: emoji})
				}
			}
		}
	}
	for c, keys := range checkIdle(t, cases) {
		if c.layout == 0 && strings.ContainsAny(keys, "_(){}[]<>?:\"'\\!~&^") || !strings.Contains(keys, "`") {
			t.Fatalf("%+v 閒置符號鍵 %q", c, keys)
		}
	}
}

func TestShiftSymbolHalfwidthMicrosoftIdleKeys(t *testing.T) {
	c := idleCase{style: "microsoft", shift: true, emoji: true}
	keys := checkIdle(t, []idleCase{c})[c]
	if strings.ContainsAny(keys, "\\'\"<>?(){}:") || !strings.Contains(keys, "[") {
		t.Fatalf("微軟風格＋Shift＋符號打半形的閒置按鍵 %q", keys)
	}
}

func plainIdle(t *testing.T, shift, all bool) map[idleCase]string {
	t.Helper()
	var cases []idleCase
	for l := range 5 {
		for _, mixed := range []bool{false, true} {
			for _, emoji := range []bool{false, true} {
				cases = append(cases, idleCase{layout: l, mixed: mixed, emoji: emoji, shift: shift, all: all})
			}
		}
	}
	return checkIdle(t, cases)
}

func TestIdleKeysMatchSession(t *testing.T) {
	keys := plainIdle(t, false, false)
	if got := keys[idleCase{layout: 2, emoji: true}]; strings.ContainsAny(got, "0123456789-/ q") || !strings.Contains(got, "abcdefghijklmnoprstuvwxyz") || !strings.ContainsAny(got, "=,.;'`") {
		t.Fatalf("許氏的閒置按鍵 %q", got)
	}
}

func TestShiftSymbolHalfwidthIdleKeysMatchSession(t *testing.T) {
	standard := idleCase{emoji: true}
	plain := checkIdle(t, []idleCase{standard})[standard]
	shift := plainIdle(t, true, false)[idleCase{shift: true, emoji: true}]
	for k := '!'; k <= '~'; k++ {
		dropped := strings.ContainsRune(plain, k) && !strings.ContainsRune(shift, k)
		if dropped != strings.ContainsRune("?:!~{}()&^_", k) {
			t.Errorf("標準排列交還應用程式的 Shift 鍵 %q 不符，原清單 %q，開啟後 %q", k, plain, shift)
		}
	}
}

func TestAllSymbolsHalfwidthIdleKeysMatchSession(t *testing.T) {
	plainIdle(t, true, true)
}

func TestIndividualHalfwidthIdleKeys(t *testing.T) {
	var cases []idleCase
	for l := range 5 {
		for _, style := range idleStyles {
			for _, tc := range []idleCase{{}, {mixed: true}, {toneless: true}, {shift: true}, {wide: true}} {
				tc.layout, tc.style, tc.individual = l, style, true
				cases = append(cases, tc)
			}
		}
	}
	for c, keys := range checkIdle(t, cases) {
		if !c.wide && strings.ContainsAny(keys, `\_"`) {
			t.Fatalf("%+v 閒置按鍵不應攔截指定鍵：%q", c, keys)
		}
	}
}
