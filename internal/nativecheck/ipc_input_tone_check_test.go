//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #300「打錯注音時提示」：按聲調（含空白的一聲）時讀音沒有字，聲調不收，注音停在暫存等修改，快照的 Bell 要外殼提示。
// 緊接著在同一處再按同一個聲調就照舊原樣留下（#109）。

func TestToneWithoutCharactersIsRefused(t *testing.T) {
	s := openHintBox(t, sessiontest.LiteralSyllables)
	snap := s.press("c", "o", "6") // ㄏㄟˊ：沒有字
	if !snap.Handled || !snap.Bell || snap.Text() != "ㄏㄟ" || unfinished(s.last) != "ㄏㄟ" {
		t.Fatalf("聲調不收、注音停在暫存並提示：%q 暫存 %q bell %v", snap.Text(), unfinished(s.last), snap.Bell)
	}
	if len(snap.Preedit) != 1 || snap.Preedit[0].Style != proto.StylePending {
		t.Fatalf("停住的注音是 pending 那一段，外殼據此標示：%+v", snap.Preedit)
	}
	if snap = s.key(proto.KeyBackspace); snap.Bell || unfinished(s.last) != "ㄏ" {
		t.Fatalf("Bell 只在擋下的那次快照；退格照常刪注音：%q bell %v", unfinished(s.last), snap.Bell)
	}

	// 一聲（空白）也一樣：ㄅㄩ＋空白。
	s = openHintBox(t, sessiontest.LiteralSyllables)
	if snap = s.press("1", "m", " "); !snap.Bell || snap.Text() != "ㄅㄩ" || unfinished(s.last) != "ㄅㄩ" {
		t.Fatalf("ㄅㄩ＋空白：聲調不收、提示：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	// ㄅㄩˊ：兩個符號以上、讀音沒有字照樣擋下。
	s = openHintBox(t, sessiontest.LiteralSyllables)
	if snap = s.press("1", "m", "6"); !snap.Bell || snap.Text() != "ㄅㄩ" || unfinished(s.last) != "ㄅㄩ" {
		t.Fatalf("ㄅㄩˊ：聲調不收、提示：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}

	// 前面已有字：停在字後面的注音。
	s = openHintBox(t, sessiontest.LiteralSyllables)
	s.reading("ㄨㄛˇ")
	if snap = s.press("c", "o", "6"); !snap.Bell || snap.Text() != "我ㄏㄟ" || unfinished(s.last) != "ㄏㄟ" {
		t.Fatalf("我＋ㄏㄟˊ：%q 暫存 %q 組字 %v", snap.Text(), unfinished(s.last), s.last.Preedit)
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "我ㄏㄟ" {
		t.Fatalf("Enter 照常送出組字與未打完的注音：%q", snap.Commit)
	}
}

func TestBellReachesTheSnapshotJSON(t *testing.T) {
	s := openHintBox(t, sessiontest.LiteralSyllables)
	b, _ := json.Marshal(s.press("c", "o", "6"))
	if !strings.Contains(string(b), `"bell":true`) {
		t.Fatalf("快照要帶 bell：%s", b)
	}
	b, _ = json.Marshal(s.key(proto.KeyBackspace))
	if strings.Contains(string(b), `"bell"`) {
		t.Fatalf("沒擋下時不帶 bell：%s", b)
	}
}

// 退路：緊接著在同一處再按同一個聲調，照舊原樣留下（#109），注音文多按一次仍打得出來。
func TestSameToneAgainKeepsTheLiteral(t *testing.T) {
	s := openHintBox(t, sessiontest.LiteralSyllables)
	s.press("c", "o", "6")
	snap := s.key("6")
	if snap.Bell || snap.Text() != "ㄏㄟˊ" || unfinished(s.last) != "" {
		t.Fatalf("再按一次 ˊ 原樣留下 ㄏㄟˊ：%q 暫存 %q bell %v", snap.Text(), unfinished(s.last), snap.Bell)
	}
	if snap = s.reading("ㄨㄛˇ"); snap.Text() != "ㄏㄟˊ我" {
		t.Fatalf("接著打的字照常（ㄏㄟˊ我）：%q", snap.Text())
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄏㄟˊ我" {
		t.Fatalf("提交 %q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄏㄟˊ")

	s = openHintBox(t, sessiontest.LiteralSyllables)
	if snap = s.press("1", "m", " ", " "); snap.Bell || snap.Text() != "ㄅㄩ" || unfinished(s.last) != "" {
		t.Fatalf("ㄅㄩ＋空白＋空白原樣留下 ㄅㄩ：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	if snap = s.reading("ㄑㄧㄢˋ"); snap.Text() != "ㄅㄩ欠" {
		t.Fatalf("ㄅㄩ 欠：%q", snap.Text())
	}

	// 別的聲調也沒有字：再擋一次，按第二次那個聲調才收下。
	s = openHintBox(t, sessiontest.LiteralSyllables)
	s.press("c", "o", "6")
	if snap = s.key("3"); !snap.Bell || unfinished(s.last) != "ㄏㄟ" {
		t.Fatalf("換按 ˇ 也沒有字：照樣擋下 %q bell %v", unfinished(s.last), snap.Bell)
	}
	if snap = s.key("3"); snap.Bell || snap.Text() != "ㄏㄟˇ" {
		t.Fatalf("再按一次 ˇ 收下：%q", snap.Text())
	}
}

// 「馬上」：中間有別的按鍵或請求，再按聲調仍擋下。
func TestRetryMustFollowImmediately(t *testing.T) {
	for _, between := range [][]string{
		{proto.KeyBackspace, "o"},       // 刪掉再打回同一個注音
		{proto.KeyLeft, proto.KeyRight}, // 移動游標
	} {
		s := openHintBox(t, sessiontest.LiteralSyllables)
		s.reading("ㄨㄛˇ")
		s.press("c", "o", "6")
		s.press(between...)
		if snap := s.key("6"); !snap.Bell || unfinished(s.last) != "ㄏㄟ" {
			t.Errorf("%v 之後再按 ˊ 仍擋下：%q 暫存 %q", between, snap.Text(), unfinished(s.last))
		}
	}
	s := openHintBox(t, sessiontest.LiteralSyllables)
	s.press("c", "o", "6")
	s.send(proto.Request{Type: proto.Mode, On: false})
	if snap := s.key("6"); !snap.Bell {
		t.Errorf("中間有別的請求，再按 ˊ 仍擋下：%q", snap.Text())
	}
	// 欄數不是使用者操作，不打斷退路。
	s = openHintBox(t, sessiontest.LiteralSyllables)
	s.press("c", "o", "6")
	s.send(proto.Request{Type: proto.Display, Columns: 5})
	if snap := s.key("6"); snap.Bell || snap.Text() != "ㄏㄟˊ" {
		t.Errorf("欄數請求不打斷退路：%q", snap.Text())
	}
}

// 中英混打與聲調選填不作用：照舊原樣留下，不提示。
func TestToneCheckOffInMixedInputAndToneless(t *testing.T) {
	for _, k := range [][]string{{"c", "o", "6"}, {"1", " "}} {
		plain := openBox(t, sessiontest.LiteralSyllables, ipcMixedInput)
		want := plain.press(k...).Text()
		s := startBox(t, sessiontest.LiteralSyllables, ipcMixedInput, basicStyle())
		if snap := s.press(k...); snap.Bell || snap.Text() != want {
			t.Errorf("中英混打 %v 不擋，照舊 %q：%q", k, want, snap.Text())
		}
	}

	plain := openBox(t, sessiontest.LiteralSyllables, ipcToneOptional)
	want := plain.press("c", "o", "6").Text()
	s := startBox(t, sessiontest.LiteralSyllables, ipcToneOptional, basicStyle())
	if snap := s.press("c", "o", "6"); snap.Bell || snap.Text() != want {
		t.Fatalf("聲調選填不擋，照舊 %q：%q", want, snap.Text())
	}
	// 設定關閉（零值）時同沒有這個功能。
	if snap := openBox(t, sessiontest.LiteralSyllables, 0).press("c", "o", "6"); snap.Bell || snap.Text() != "ㄏㄟˊ" {
		t.Fatalf("關閉時照舊原樣留下：%q", snap.Text())
	}
}

// 許氏與倚天：聲調鍵依排列解讀，擋下與退路都看聲調，不看按鍵。
func TestToneCheckWithOtherLayouts(t *testing.T) {
	s := startBox(t, sessiontest.Hsu, ipcHsuLayout, basicStyle())
	hk := layout.Hsu.Keys(zhuyin.Syllable("ㄏㄟˊ"))
	snap := s.typeKeys(hk)
	if !snap.Bell || unfinished(s.last) != "ㄏㄟ" {
		t.Fatalf("許氏 %q：擋下 %q", hk, unfinished(s.last))
	}
	if snap = s.typeKeys(hk[len(hk)-1:]); snap.Bell || snap.Text() != "ㄏㄟˊ" {
		t.Fatalf("許氏再按一次 %q 收下：%q", hk[len(hk)-1:], snap.Text())
	}
	if snap = startBox(t, sessiontest.Hsu, ipcHsuLayout, basicStyle()).typeKeys("hnf"); snap.Bell || snap.Text() != "很" {
		t.Fatalf("許氏有字照常：%q", snap.Text())
	}
	// 許氏只打 ㄇ 按聲調是 ㄢ（收尾修正）：ㄢˊ 沒有字，但只有一個符號，不擋，照舊原樣留下 ㄢˊ。
	s = startBox(t, sessiontest.Hsu, ipcHsuLayout, basicStyle())
	if snap = s.typeKeys("md"); snap.Bell || snap.Text() != "ㄢˊ" || unfinished(s.last) != "" {
		t.Fatalf("許氏 ㄇ＋d 原樣留下 ㄢˊ：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	if snap = startBox(t, sessiontest.Hsu, ipcHsuLayout, basicStyle()).typeKeys("m "); snap.Bell || snap.Text() != "安" {
		t.Fatalf("許氏 ㄇ＋空白 是「安」：%q", snap.Text())
	}

	s = startBox(t, sessiontest.ETen, ipcEtenLayout, basicStyle())
	ek := layout.ETen.Keys(zhuyin.Syllable("ㄅㄧㄣˊ"))
	if snap = s.typeKeys(ek); !snap.Bell || unfinished(s.last) != "ㄅㄧㄣ" {
		t.Fatalf("倚天 %q：擋下 %q", ek, unfinished(s.last))
	}
	if snap = s.typeKeys(ek[len(ek)-1:]); snap.Bell || snap.Text() != "ㄅㄧㄣˊ" {
		t.Fatalf("倚天再按一次收下：%q", snap.Text())
	}
	if snap = startBox(t, sessiontest.ETen, ipcEtenLayout, basicStyle()).typeKeys(layout.ETen.Keys(zhuyin.Syllable("ㄑㄩˋ"))); snap.Bell || snap.Text() != "去" {
		t.Fatalf("倚天有字照常：%q", snap.Text())
	}
}

// 只有一個符號的注音（ㄟ、ㄏ＋聲調、ㄅ＋空白）不擋，照舊原樣留下（#109）：聊天常打的「ㄟ你在哪裡」，
// 擋下的話接著打的注音全疊到 ㄟ 上（ㄋㄧㄟ…最後成了「倆」）。
func TestSingleSymbolIsNotRefused(t *testing.T) {
	s := openHintBox(t, sessiontest.SingleSymbol)
	snap := s.press("o", " ")
	if snap.Bell || snap.Text() != "ㄟ" || unfinished(s.last) != "" {
		t.Fatalf("句首 ㄟ＋空白原樣留下、不提示：%q 暫存 %q bell %v", snap.Text(), unfinished(s.last), snap.Bell)
	}
	for _, syl := range []string{"ㄋㄧˇ", "ㄗㄞˋ", "ㄋㄚˇ", "ㄌㄧˇ"} {
		if snap = s.reading(syl); snap.Bell {
			t.Fatalf("%s 不提示：%q", syl, snap.Text())
		}
	}
	if snap.Text() != "ㄟ你在哪裡" {
		t.Fatalf("ㄟ你在哪裡：%q", snap.Text())
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄟ你在哪裡" {
		t.Fatalf("提交 %q", snap.Commit)
	}

	for _, c := range []struct {
		keys []string
		want string
	}{
		{[]string{"c", "6"}, "ㄏˊ"},
		{[]string{"c", "3"}, "ㄏˇ"},
		{[]string{"c", "4"}, "ㄏˋ"},
		{[]string{"c", "7"}, "ㄏ˙"},
		{[]string{"1", " "}, "ㄅ"},
		{[]string{"o", "6"}, "ㄟˊ"},
	} {
		s := openHintBox(t, sessiontest.LiteralSyllables)
		snap := s.press(c.keys...)
		if snap.Bell || snap.Text() != c.want || unfinished(s.last) != "" {
			t.Errorf("%v 原樣留下 %q、不提示：%q 暫存 %q bell %v", c.keys, c.want, snap.Text(), unfinished(s.last), snap.Bell)
		}
	}

	// 前面已有字也一樣：我＋ㄅ＋空白＋ㄑㄧㄢˋ。
	s = openHintBox(t, sessiontest.LiteralSyllables)
	s.reading("ㄨㄛˇ")
	if snap = s.press("1", " "); snap.Bell || snap.Text() != "我ㄅ" || unfinished(s.last) != "" {
		t.Fatalf("我＋ㄅ＋空白：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	if snap = s.reading("ㄑㄧㄢˋ"); snap.Text() != "我ㄅ欠" {
		t.Fatalf("我ㄅ欠：%q", snap.Text())
	}
}
