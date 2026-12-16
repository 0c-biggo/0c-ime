//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #109、#107 第 2 點：沒有字可讀、由聲調鍵（含空白＝一聲）完成的音節，連同聲調原樣留在組字區。

func TestToneKeepsSyllableWithoutCharacters(t *testing.T) {
	s := openBox(t, sessiontest.LiteralSyllables, 0)
	snap := s.press("c", "o", "6") // ㄏㄟˊ：沒有字
	if !snap.Handled || snap.Text() != "ㄏㄟˊ" || unfinished(s.last) != "" || snap.Cursor.Rune != 3 {
		t.Fatalf("聲調不得被吞掉，整個音節原樣留在游標處：%q 暫存 %q 游標 %+v", snap.Text(), unfinished(s.last), snap.Cursor)
	}
	if snap = s.key("c"); snap.Text() != "ㄏㄟˊㄏ" {
		t.Fatalf("接著打的注音從新的音節開始：%q", snap.Text())
	}
	s.key(proto.KeyBackspace)
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄏㄟˊ" {
		t.Fatalf("Enter 送出原樣注音連同聲調：%q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄏㄟˊ")
}

func TestFirstToneSyllableIsNotOverwrittenByNextInitial(t *testing.T) {
	s := openBox(t, sessiontest.LiteralSyllables, 0)
	if snap := s.press("1", " "); snap.Text() != "ㄅ" || unfinished(s.last) != "" {
		t.Fatalf("ㄅ＋空白（一聲）原樣留下，一聲不加符號：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	if snap := s.reading("ㄑㄧㄢˋ"); snap.Text() != "ㄅ欠" {
		t.Fatalf("接著的聲母不得蓋掉 ㄅ：%q", snap.Text())
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "ㄅ欠" {
		t.Fatalf("提交 %q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄅ")
}

func TestBackspaceOnSyllableLiteral(t *testing.T) {
	s := openBox(t, sessiontest.LiteralSyllables, 0)
	s.press("c", "o", "6")
	snap := s.key(proto.KeyBackspace)
	if snap.Text() != "ㄏㄟ" || unfinished(s.last) != "ㄏㄟ" {
		t.Fatalf("退格刪掉聲調，其餘注音回到未完成：%q 暫存 %q 組字 %v", snap.Text(), unfinished(s.last), s.last.Preedit)
	}
	if snap = s.key("3"); snap.Text() != "ㄏㄟˇ" {
		t.Fatalf("改打別的聲調：%q", snap.Text())
	}
	for _, want := range []string{"ㄏㄟ", "ㄏ", ""} {
		if snap = s.key(proto.KeyBackspace); snap.Text() != want {
			t.Fatalf("逐字退格應得 %q，實際 %q", want, snap.Text())
		}
	}
	// 一聲沒有聲調符號：退格照字面文字的規則刪掉注音本身，不會變回未完成注音而看似沒反應。
	s = openBox(t, sessiontest.LiteralSyllables, 0)
	s.reading("ㄨㄛˇ")
	s.press("1", " ")
	if snap = s.key(proto.KeyBackspace); snap.Text() != "我" || unfinished(s.last) != "" {
		t.Fatalf("一聲原樣注音退格：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	// 游標移到注音與聲調之間時照字面文字編輯，不會把前面的注音拉回暫存。
	s = openBox(t, sessiontest.LiteralSyllables, 0)
	s.press("c", "o", "6", proto.KeyLeft)
	if snap = s.key("a"); snap.Text() != "ㄏㄟㄇˊ" || unfinished(s.last) != "ㄇ" {
		t.Fatalf("聲調前插入新注音：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
}

func TestDownOnSyllableLiteralOffersTonedReading(t *testing.T) {
	s := openBox(t, sessiontest.LiteralSyllables, 0)
	s.press("c", "o", "6")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatal("↓ 應開候選")
	}
	var got []string
	for _, it := range snap.Candidates.Items {
		got = append(got, it.Text)
	}
	if strings.Join(got, " ") != "ㄏㄟˊ ㄏㄟ ㄏㄟˇ ㄏㄟˋ ㄏㄟ˙" {
		t.Fatalf("原樣候選帶聲調，其後是同讀音的其他聲調：%q", got)
	}
	snap = s.send(proto.Request{Type: proto.Select, Index: 2})
	if snap.Text() != "ㄏㄟˇ" || snap.Cursor.Rune != 3 || snap.Candidates != nil {
		t.Fatalf("選其他聲調換掉整個音節：%q 游標 %+v", snap.Text(), snap.Cursor)
	}
	if snap = s.key(proto.KeyBackspace); snap.Text() != "ㄏㄟ" || unfinished(s.last) != "ㄏㄟ" {
		t.Fatalf("選入的仍是原樣音節，退格同樣先刪聲調：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	if snap = s.press("6", proto.KeyEnter); snap.Commit != "ㄏㄟˊ" {
		t.Fatalf("提交 %q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄏㄟˊˇ")
}

// 中英混打：既有混打規則優先。開頭的數字鍵＋空白維持數字；組不成中文的聲調按鍵照字面顯示原按鍵，
// ↓ 另提供帶聲調的原樣注音。
func TestMixedInputSyllableLiteral(t *testing.T) {
	s := openBox(t, sessiontest.LiteralSyllables, ipcMixedInput)
	if snap := s.press("1", " "); snap.Text() != "1 " {
		t.Fatalf("開頭數字鍵＋空白維持數字：%q", snap.Text())
	}
	s.key(proto.KeyEscape)

	s = openBox(t, sessiontest.LiteralSyllables, ipcMixedInput)
	if snap := s.press("c", "o", "6"); snap.Text() != "co6" {
		t.Fatalf("混打照字面顯示原按鍵：%q", snap.Text())
	}
	snap := s.key(proto.KeyDown)
	id := -1
	for _, it := range snap.Candidates.Items {
		if it.Text == "ㄏㄟˊ" {
			id = it.ID
		}
	}
	if id < 0 {
		t.Fatalf("↓ 應提供帶聲調的原樣注音：%+v", snap.Candidates.Items)
	}
	s.send(proto.Request{Type: proto.Select, Index: id})
	if snap = s.reading("ㄑㄧㄢˋ"); snap.Text() != "ㄏㄟˊ欠" {
		t.Fatalf("選入後接著打中文：%q", snap.Text())
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄏㄟˊ欠" {
		t.Fatalf("提交 %q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄏㄟˊ")
}

// #107 客戶回報：ㄟ 自己沒有字，詞庫只有「工口」讀 ㄟ ㄌㄨㄛˊ。ㄟ＋空白曾顯示成「工」（更長的詞的開頭），
// 接著打 ㄋㄧˇ 接不上，結果卡成「工ㄋㄧˇ」。只能當詞頭、自己沒有字的音節同樣原樣留下注音，
// 下一個音節能和它成詞時再收回解碼。

func TestPrefixOnlySyllableStaysZhuyin(t *testing.T) {
	s := openBox(t, sessiontest.PrefixOnly, 0)
	snap := s.press("o", " ")
	if snap.Text() != "ㄟ" || unfinished(s.last) != "" {
		t.Fatalf("ㄟ＋空白原樣留下注音，不顯示成「工」：%q 暫存 %q", snap.Text(), unfinished(s.last))
	}
	if snap = s.reading("ㄋㄧˇ"); snap.Text() != "ㄟ你" {
		t.Fatalf("接著打的 ㄋㄧˇ 自成一個字，不併進前一個音節也不卡成原樣注音：%q", snap.Text())
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄟ你" {
		t.Fatalf("提交 %q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄟ")

	// 不按空白直接打聲母：同一個音節照一般注音規則組成 ㄋㄧㄟ（各家注音輸入法相同），不受影響。
	s = openBox(t, sessiontest.PrefixOnly, 0)
	if snap = s.press("o", "s", "u"); snap.Text() != "ㄋㄧㄟ" {
		t.Fatalf("同一音節內的組音規則不變：%q", snap.Text())
	}
}

func TestPrefixOnlySyllableJoinsFollowingWord(t *testing.T) {
	for _, c := range []struct{ syls, want string }{
		{"ㄟ ㄌㄨㄛˊ", "工口"},
		{"ㄋㄧ ㄗ˙", "妮子"},
		{"ㄋㄧ ㄨㄟˊ ㄧㄚˇ", "妮維雅"},
	} {
		s := openBox(t, sessiontest.PrefixOnly, 0)
		var snap proto.Snapshot
		for _, y := range strings.Fields(c.syls) {
			snap = s.reading(y)
		}
		if snap.Text() != c.want || unfinished(s.last) != "" {
			t.Fatalf("%s：下一個音節能成詞時收回解碼：%q 組字 %v", c.syls, snap.Text(), s.last.Preedit)
		}
	}
	// 打到一半（還只是詞頭）時也看得到：ㄋㄧ＋ㄨㄟˊ 顯示「妮維」的前綴。
	s := openBox(t, sessiontest.PrefixOnly, 0)
	s.reading("ㄋㄧ")
	if snap := s.reading("ㄨㄟˊ"); snap.Text() != "妮維" || unfinished(s.last) != "" {
		t.Fatalf("詞頭兩音節收回解碼：%q", snap.Text())
	}
}

// 使用者從 ↓ 明確選入的原樣音節是字面文字，下一個音節不得把它收回去變成漢字。
func TestChosenSyllableLiteralIsNotJoined(t *testing.T) {
	s := openBox(t, sessiontest.PrefixOnly, 0)
	s.press("o", " ")
	snap := s.key(proto.KeyDown)
	id := -1
	for _, it := range snap.Candidates.Items {
		if it.Text == "ㄟˋ" {
			id = it.ID
		}
	}
	if id < 0 {
		t.Fatalf("↓ 應提供其他聲調：%+v", snap.Candidates.Items)
	}
	if snap = s.send(proto.Request{Type: proto.Select, Index: id}); snap.Text() != "ㄟˋ" {
		t.Fatalf("選入原樣 ㄟˋ：%q", snap.Text())
	}
	if snap = s.reading("ㄋㄧˇ"); snap.Text() != "ㄟˋ你" {
		t.Fatalf("明確選的原樣音節維持字面：%q", snap.Text())
	}
}

// 中英混打同樣：o＋空白是 ㄟ，接著 su3 是「你」，不是 ㄟㄋㄧˇ 的保底注音；詞頭接得上時照樣成詞。
func TestMixedInputPrefixOnlySyllable(t *testing.T) {
	s := openBox(t, sessiontest.PrefixOnly, ipcMixedInput)
	if snap := s.press("o", " "); snap.Text() != "ㄟ" {
		t.Fatalf("混打 ㄟ＋空白原樣留下注音：%q", snap.Text())
	}
	if snap := s.press("s", "u", "3"); snap.Text() != "ㄟ你" {
		t.Fatalf("混打接著打的 ㄋㄧˇ 成字：%q", snap.Text())
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "ㄟ你" {
		t.Fatalf("提交 %q", snap.Commit)
	}

	s = openBox(t, sessiontest.PrefixOnly, ipcMixedInput)
	if snap := s.press("s", "u", " ", "y", "7"); snap.Text() != "妮子" {
		t.Fatalf("混打詞頭接得上時收回成詞：%q", snap.Text())
	}
}
