package english_test

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// alnum.tsv 的格式與收錄原則：照字面的詞不能照順序打就是一個音節（a8 媽、g9 篩、m3 與），要用 keys 或不收。
func TestAlnumTokensAreNotInOrderSyllables(t *testing.T) {
	tokens := english.AlnumTokens()
	if len(tokens) < 100 {
		t.Fatalf("alnum.tsv 只有 %d 個詞", len(tokens))
	}
	for tok, kind := range tokens {
		if kind != english.AlnumLiteral {
			continue
		}
		body := tok
		if sym, ok := layout.Standard.Symbol(rune(tok[len(tok)-1])); ok && zhuyin.ClassOf(sym) == zhuyin.Tone {
			body = tok[:len(tok)-1]
		}
		ordered := body != ""
		last := zhuyin.None
		for _, k := range body {
			sym, ok := layout.Standard.Symbol(k)
			class := zhuyin.ClassOf(sym)
			if !ok || class <= last || class == zhuyin.Tone {
				ordered = false
				break
			}
			last = class
		}
		if ordered {
			switch tok {
			case "a3", "a4", "q3", "q4", "r3", "r7", "r9", "am4": // ㄇˇ、ㄇˋ、ㄆˇ、ㄆˋ、ㄐˇ、ㄐ˙、ㄐㄞ、ㄇㄩˋ 沒有字
				continue
			case "x86": // ㄌㄚˊ 只有罕用字（#249）
				continue
			}
			t.Errorf("%q 照順序打就是注音 %q，不能是 literal", tok, body)
		}
	}
}

func TestParseAlnumRejectsBadLines(t *testing.T) {
	for _, src := range []string{"win10\tliteral\n", "win10\tliteral\t\n", "Win10\tliteral\tx\n", "win\tliteral\tx\n", "10\tliteral\tx\n",
		"win10\tbogus\tx\n", "win10\tliteral\tx\nwin10\tkeys\ty\n"} {
		if _, err := english.ParseAlnum(src); err == nil {
			t.Errorf("%q 應該是格式錯誤", src)
		}
	}
}
