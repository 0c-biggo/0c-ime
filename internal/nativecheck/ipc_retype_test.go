//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #85：打錯注音、按下聲調才發現沒有字（ㄍㄨㄜˊ）時，音節原樣留下（#109）；緊接著打的同類
// 介音／韻母是在改這個讀音，不是新的音節：ㄛ 取代 ㄜ、音節回到注音暫存等聲調，和按聲調前
// 直接打 ㄛ 一樣。

func TestNextFinalCorrectsUntypableSyllable(t *testing.T) {
	s := openBox(t, sessiontest.Retype, 0)
	if snap := s.reading("ㄍㄨㄜˊ"); snap.Text() != "ㄍㄨㄜˊ" || unfinished(snap) != "" {
		t.Fatalf("沒有字的音節照舊原樣留下（#109）：%q 暫存 %q", snap.Text(), unfinished(snap))
	}
	snap := s.key("i") // ㄛ
	if snap.Text() != "ㄍㄨㄛ" || unfinished(snap) != "ㄍㄨㄛ" || len(snap.Preedit) != 1 || snap.Preedit[0].Style != proto.StylePending {
		t.Fatalf("ㄛ 取代 ㄜ，音節回到暫存等聲調，不是接在後面變成 ㄍㄨㄜˊㄛ：%q 暫存 %q", snap.Text(), unfinished(snap))
	}
	if snap = s.key("6"); snap.Text() != "國" {
		t.Fatalf("改好後照常按聲調成字：%q", snap.Text())
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "國" {
		t.Fatalf("提交 %q", snap.Commit)
	}
}

func TestNextMedialCorrectsUntypableSyllable(t *testing.T) {
	s := openBox(t, sessiontest.Retype, 0)
	if snap := s.reading("ㄉㄨˊ"); snap.Text() != "ㄉㄨˊ" {
		t.Fatalf("沒有字的音節應原樣留下，得到 %q", snap.Text())
	}
	if snap := s.key("u"); unfinished(snap) != "ㄉㄧ" || snap.Text() != "ㄉㄧ" {
		t.Fatalf("ㄧ 應取代 ㄨ，得到 %+v", snap)
	}
	if snap := s.key(" "); snap.Text() != "低" {
		t.Fatalf("按空白後應得到「低」，得到 %q", snap.Text())
	}
}

func TestCorrectedSyllableTakesAnyTone(t *testing.T) {
	s := openBox(t, sessiontest.Retype, 0)
	if snap := s.press("e", "j", "k", "6", "i", "3"); snap.Text() != "果" {
		t.Fatalf("改好後可以按別的聲調（ㄍㄨㄛˇ）：%q", snap.Text())
	}
	s = openBox(t, sessiontest.Retype, 0)
	if snap := s.press("e", "i", "6", "k", "6"); snap.Text() != "格" {
		t.Fatalf("ㄍㄛˊ 再打 ㄜ 改成 ㄍㄜ，按 ˊ 得「格」：%q", snap.Text())
	}
	s = openBox(t, sessiontest.Retype, 0)
	if snap := s.press("e", "j", "k", " ", "i", "6"); snap.Text() != "國" {
		t.Fatalf("空白（一聲）完成的錯音節同樣可改：%q", snap.Text())
	}
	s = openBox(t, sessiontest.Retype, 0)
	s.press("e", "j", "k", "6", "i")
	if snap := s.key(proto.KeyBackspace); unfinished(snap) != "ㄍㄨ" || snap.Text() != "ㄍㄨ" {
		t.Fatalf("改好後退格刪最後一個注音：%q 暫存 %q", snap.Text(), unfinished(snap))
	}
}

// 改讀音只限緊接著的一鍵，而且必須取代同類的介音／韻母、改完的讀音有字；其他情形照舊從新的音節
// 開始，刻意留下的原樣注音（ㄏㄟˊ、ㄅ、ㄉ）不會被後面的字吃掉。
func TestOtherKeysStillStartANewSyllable(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		want string
	}{
		{"聲母不取代（ㄏㄟˊ 後接 ㄏ）", []string{"c", "o", "6", "c"}, "ㄏㄟˊㄏ"},
		{"補上原本沒有的介音不算改（ㄏㄟˊ 我）", []string{"c", "o", "6", "j", "i", "3"}, "ㄏㄟˊ我"},
		{"單打聲母後的韻母是新音節（ㄉ 一）", []string{"2", " ", "u", " "}, "ㄉ一"},
		{"ㄍˇ 後的 ㄛ 不是取代", []string{"e", "3", "i"}, "ㄍˇㄛ"},
		{"改完仍沒有字就不改（ㄍㄧㄜ）", []string{"e", "j", "k", "6", "u"}, "ㄍㄨㄜˊㄧ"},
		{"同一個韻母再打一次不是改", []string{"e", "j", "k", "6", "k"}, "ㄍㄨㄜˊㄜ"},
		{"中間移過游標就不是緊接著", []string{"e", "j", "k", "6", proto.KeyLeft, proto.KeyRight, "i"}, "ㄍㄨㄜˊㄛ"},
		{"ㄅ 欠", []string{"1", " ", "f", "u", "0", "4"}, "ㄅ欠"},
	}
	for _, c := range cases {
		s := openBox(t, sessiontest.Retype, 0)
		if snap := s.press(c.keys...); snap.Text() != c.want {
			t.Errorf("%s：%q，想要 %q", c.name, snap.Text(), c.want)
		}
	}
}

// 從 ↓ 明確選入的原樣音節是使用者要的字，不是打錯，不會被下一鍵改掉。
func TestChosenSyllableLiteralIsNotRetyped(t *testing.T) {
	s := openBox(t, sessiontest.Retype, 0)
	s.press("c", "o", "6")
	s.key(proto.KeyDown)
	s.key(proto.KeyEnter)
	if snap := s.key("8"); snap.Text() != "ㄏㄟˊㄚ" {
		t.Fatalf("選入的原樣音節後的 ㄚ 是新音節：%q", snap.Text())
	}
}

// #85：擋下之後直接改韻母就好；用退路留下的錯音節，緊接著的同類韻母照舊改它。
func TestRefusedToneThenCorrectFinal(t *testing.T) {
	s := openHintBox(t, sessiontest.Retype)
	if snap := s.reading("ㄍㄨㄜˊ"); !snap.Bell || unfinished(snap) != "ㄍㄨㄜ" {
		t.Fatalf("ㄍㄨㄜˊ 擋下：%q", unfinished(snap))
	}
	if snap := s.press("i", "6"); snap.Text() != "國" {
		t.Fatalf("ㄛ 取代 ㄜ 再按 ˊ 是「國」：%q", snap.Text())
	}
	s = openHintBox(t, sessiontest.Retype)
	s.press("e", "j", "k", "6", "6")
	if snap := s.press("i"); snap.Text() != "ㄍㄨㄛ" || unfinished(snap) != "ㄍㄨㄛ" {
		t.Fatalf("退路留下的 ㄍㄨㄜˊ 緊接 ㄛ 照舊改讀音（#85）：%q", snap.Text())
	}
	if snap := s.key("6"); snap.Text() != "國" {
		t.Fatalf("國：%q", snap.Text())
	}
	// #85 的其他規則照舊（用退路留下錯音節之後）。
	for _, c := range []struct {
		keys []string
		want string
	}{
		{[]string{"c", "o", "6", "6", "c"}, "ㄏㄟˊㄏ"},
		{[]string{"c", "o", "6", "6", "j", "i", "3"}, "ㄏㄟˊ我"},
		{[]string{"2", " ", "u", " "}, "ㄉ一"}, // 單一符號不擋（ㄉ、ㄍˇ），不必再按一次
		{[]string{"e", "3", "i"}, "ㄍˇㄛ"},
	} {
		s := openHintBox(t, sessiontest.Retype)
		if snap := s.press(c.keys...); snap.Text() != c.want {
			t.Errorf("%v：%q，想要 %q", c.keys, snap.Text(), c.want)
		}
	}
}
