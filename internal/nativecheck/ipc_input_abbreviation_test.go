//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func abbreviationBox(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.Toneless, ipcToneOptional|ipcAbbreviation)
}

func TestAbbreviationInitialsOnly(t *testing.T) {
	s := abbreviationBox(t)
	s.bare("ㄋㄏ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好" {
		t.Fatalf("只打聲母 ㄋㄏ 是你好：%q", snap.Commit)
	}
	s = abbreviationBox(t)
	s.bare("ㄒㄗ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "現在" {
		t.Fatalf("ㄒㄗ 是現在：%q", snap.Commit)
	}
}

func TestAbbreviationMixesWithFullSyllables(t *testing.T) {
	s := abbreviationBox(t)
	s.bare("ㄋㄧㄏ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好" {
		t.Fatalf("ㄋㄧ＋ㄏ 是你好：%q", snap.Commit)
	}
	s = abbreviationBox(t)
	s.bare("ㄨㄇ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我們" {
		t.Fatalf("介音 ㄨ 也能簡拼：%q", snap.Commit)
	}
}

func TestAbbreviationWithTone(t *testing.T) {
	s := abbreviationBox(t)
	s.bare("ㄏˋㄧˋ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "會議" {
		t.Fatalf("ㄏˋ 只限四聲：%q", snap.Commit)
	}
	s = abbreviationBox(t)
	s.bare("ㄏˊㄧˋ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "回憶" {
		t.Fatalf("ㄏˊ 只限二聲：%q", snap.Commit)
	}
}

func TestAbbreviationKeepsTypedCompleteSyllables(t *testing.T) {
	// 打了聲調的完整音節照舊硬限制，不展開成同聲母的其他音節。
	s := abbreviationBox(t)
	s.bare("ㄋㄧˋㄏㄠˇ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "逆好" {
		t.Fatalf("ㄋㄧˋ 只能是逆：%q", snap.Commit)
	}
}

func TestAbbreviationDisplaysTypedSymbols(t *testing.T) {
	s := abbreviationBox(t)
	s.bare("ㄐˇ")
	snap := s.bare("ㄐ")
	if got := snap.Text(); got != "ㄐˇㄐ" {
		t.Fatalf("沒有字的簡拼照打的樣子顯示：%q", got)
	}
}

func TestAbbreviationOff(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	if snap := s.bare("ㄋㄏ"); snap.Text() != "ㄏ" {
		t.Fatalf("關閉時新聲母照舊取代舊聲母：%q", snap.Text())
	}
	s = openBox(t, sessiontest.Toneless, ipcAbbreviation)
	if snap := s.bare("ㄋㄏ"); snap.Text() != "ㄏ" {
		t.Fatalf("沒開聲調選填時簡拼不作用：%q", snap.Text())
	}
}

func TestAbbreviationLearnsLexiconReading(t *testing.T) {
	s := abbreviationBox(t)
	s.bare("ㄋㄏ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好" {
		t.Fatalf("ㄋㄏ：%q", snap.Commit)
	}
	s.engine.advance(s.engine.conn)
	b, err := os.ReadFile(s.engine.user)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(string(b), string([]rune{zhuyin.UntonedMark, zhuyin.AbbrevMark})) {
		t.Fatalf("個人資料不能有內部記號：%s", b)
	}
	if !strings.Contains(string(b), "你好") {
		t.Fatalf("簡拼打出的詞照常以詞庫讀音學習：%s", b)
	}
}

// 手機的注音鍵盤送 symbol、QWERTY 送 key：共存時前者走聲調選填與簡拼，後者走混打。
func symbolType(s *sessionBox, text string) proto.Snapshot {
	var snap proto.Snapshot
	for _, r := range text {
		snap = s.send(proto.Request{Type: proto.Symbol, Symbol: string(r)})
	}
	return snap
}

func coexistSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.Basic, ipcToneOptional|ipcCoexist|ipcMixedInput)
}

func TestMixedWithTonelessSymbolsUseToneless(t *testing.T) {
	s := coexistSession(t)
	symbolType(s, "ㄨㄛㄔ")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我吃" {
		t.Fatalf("注音鍵不打聲調也能選字：%q", snap.Commit)
	}
}

func TestMixedWithTonelessKeysUseMixed(t *testing.T) {
	s := coexistSession(t)
	s.typeKeys("hello ")
	if snap := s.send(proto.Request{Type: proto.Commit}); !strings.Contains(snap.Commit, "hello") {
		t.Fatalf("實體按鍵照混打判斷英文：%q", snap.Commit)
	}
	s = coexistSession(t)
	s.typeKeys("ji3")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我" {
		t.Fatalf("實體按鍵打聲調的注音照舊：%q", snap.Commit)
	}
}

func TestMixedWithTonelessSymbolsThenKeys(t *testing.T) {
	s := coexistSession(t)
	symbolType(s, "ㄨㄛˇ")
	s.typeKeys("hello")
	symbolType(s, "ㄨㄛˇ")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我hello我" {
		t.Fatalf("注音鍵與英文接著打：%q", snap.Commit)
	}
}

func TestMixedWithTonelessPendingSymbolsFinishBeforeKeys(t *testing.T) {
	s := coexistSession(t)
	symbolType(s, "ㄨㄛ")
	s.typeKeys("hello")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我hello" {
		t.Fatalf("注音鍵打到一半切到字母，字母不能接在注音後面：%q", snap.Commit)
	}
}

// 注音鍵打到一半按實體的編輯鍵：作用在未打完的注音上，不先把它收成音節。Backspace 刪一個注音、Esc 清掉未打完的注音，
// 之後接著用注音鍵打完同一個音節。
func TestMixedWithTonelessEditKeysActOnPendingSymbols(t *testing.T) {
	s := coexistSession(t)
	symbolType(s, "ㄨㄛ")
	s.key(proto.KeyBackspace)
	if unfinished(s.last) != "ㄨ" || s.last.Text() != "ㄨ" {
		t.Fatalf("Backspace 刪一個注音：%+v", s.last)
	}
	symbolType(s, "ㄛˇ")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我" {
		t.Fatalf("退格後接著打：%q", snap.Commit)
	}

	s = coexistSession(t)
	symbolType(s, "ㄨㄛˇㄔ")
	s.key(proto.KeyEscape)
	if unfinished(s.last) != "" || s.last.Text() != "我" {
		t.Fatalf("Esc 只清掉未打完的注音：%+v", s.last)
	}
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "我" {
		t.Fatalf("Esc 之後送出：%q", snap.Commit)
	}
}
