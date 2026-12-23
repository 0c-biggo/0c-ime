//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// englishContextSession 模擬真實資料包：句首的「以下」比「一下」常見（書面語的「以下是」），單看頻率是「一下」。
func englishContextSession(t *testing.T, context bool) *touchProbe {
	t.Helper()
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"以下", "ㄧˇ ㄒㄧㄚˋ", 1e-4}, {"一下", "ㄧˊ ㄒㄧㄚˋ", 3e-4}, {"我", "ㄨㄛˇ", 1e-2},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	sys.SetUni(lm.BOS, lm.Unseen)
	sys.SetBi(lm.BOS, "以下", 0.05)
	sys.SetBi(lm.BOS, "一下", 1e-3)
	sys.SetUni("update", 1e-3)
	sys.SetBi("update", "以下", 0.1)
	mode := "s-touch"
	if context {
		mode = "s-english"
	}
	return openProbe(t, func() (*lexicon.Mem, *lm.Mem) { return lex, sys }, fmt.Sprintf("%s\t0\t%d", mode, 2|4|1<<27))
}

// 點進組字的英文字後面，中文照句子中間解（APP#33）：check一下，不是句首的「以下」。沒打開時照舊從句首算。
func TestEnglishContextAfterAWord(t *testing.T) {
	for _, c := range []struct {
		context bool
		word    string
		want    string
	}{
		{true, "check", "check一下"},
		{false, "check", "check以下"},
		{true, "", "以下"},
		{true, "update", "update以下"}, // 詞庫中的英文前詞有自己的詞對。
	} {
		s := englishContextSession(t, c.context)
		if c.word != "" {
			s.symbols("ㄏㄘㄍㄏㄜ") // 收完三個音節，另有未完成的 ㄏㄜ
			s.send(proto.Request{Type: proto.Literal, Length: 3, Word: c.word})
		}
		s.symbols("ㄧㄒㄧㄚ")
		if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != c.want {
			t.Errorf("context=%v %q：送出 %q，要 %q", c.context, c.word, got, c.want)
		}
	}
}

// 用字面替換建立英文詞。中文則保留實際輸入的音節，確認前詞在此停止。
func TestEnglishContextLeft(t *testing.T) {
	s := englishContextSession(t, true)
	for _, c := range []struct{ word, want string }{
		{"check", "check"}, {"check ", "check"}, {"I'm", "I'm"}, {"'ok'", "ok"}, {"''", ""},
		{"A4", ""}, {"4A", ""}, {"，", ""}, {"ok，", ""}, {"app", "app"}, {"app  ", ""},
	} {
		s.symbols("ㄨㄛˇ")
		s.symbols("ㄏ")
		if got := s.send(proto.Request{Type: proto.Literal, Word: c.word}).Text(); got != "我"+c.word {
			t.Fatalf("字面替換 %q 得到 %q", c.word, got)
		}
		if got := s.state("english_left"); got != c.want {
			t.Errorf("%q：%q，要 %q", c.word, got, c.want)
		}
		s.send(proto.Request{Type: proto.Cancel})
	}
}
