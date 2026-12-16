//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestInsertAndDeleteInTheMiddle(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.reading("ㄔ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	snap := s.reading("ㄒㄧㄤˇ")
	if snap.Text() != "我想吃" || snap.Cursor.Rune != 2 || snap.Cursor.UTF16 != 2 {
		t.Fatalf("中段插入：%q 游標 %+v", snap.Text(), snap.Cursor)
	}
	snap = s.key(proto.KeyBackspace)
	if snap.Text() != "我吃" || snap.Cursor.Rune != 1 {
		t.Fatalf("中段刪除：%q 游標 %+v", snap.Text(), snap.Cursor)
	}
}

func TestPendingSymbolsShowAtCursor(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.reading("ㄔ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	snap := s.key("v") // ㄒ
	if snap.Text() != "我ㄒ吃" || len(snap.Preedit) < 2 || snap.Preedit[1].Style != proto.StylePending || snap.Cursor.Rune != 2 {
		t.Fatalf("未完成符號應顯示在游標處：%+v 游標 %+v", snap.Preedit, snap.Cursor)
	}
	// 音節打到一半時退格只刪符號，不刪前面的字
	if snap = s.key(proto.KeyBackspace); snap.Text() != "我吃" {
		t.Fatalf("退格應只移除符號：%q", snap.Text())
	}
}

func TestLocksFollowEdits(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.reading("ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Candidates, Length: 1})
	snap := s.key("2") // 候選開啟時數字鍵選字：第 2 項是 井
	if snap.Text() != "我井" || snap.Candidates != nil {
		t.Fatalf("數字鍵選字：%q", snap.Text())
	}
	// 在鎖定之前插入：鎖定右移，字不變
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	snap = s.reading("ㄒㄧㄤˇ")
	if snap.Text() != "我想井" || len(snap.Preedit) == 0 || snap.Preedit[len(snap.Preedit)-1].Style != proto.StyleLocked {
		t.Fatalf("鎖定應跟著平移：%+v", snap.Preedit)
	}
	// 刪掉被鎖定的音節：鎖定解除
	s.send(proto.Request{Type: proto.Cursor, To: 3})
	s.key(proto.KeyBackspace)
	if snap = s.reading("ㄐㄧㄥˇ"); snap.Text() != "我想景" {
		t.Fatalf("鎖定應已解除：%q", snap.Text())
	}
}

func TestCandidateWindowSwallowsKeys(t *testing.T) {
	s := newSession(t)
	s.reading("ㄐㄧㄥˇ")
	s.key(proto.KeyDown)
	snap := s.key("j") // 注音鍵在候選開啟時不得同時被解讀
	if !snap.Handled || snap.Text() != "景" || snap.Candidates == nil {
		t.Fatalf("候選開啟時應吃掉按鍵且不改變組字：%+v", snap)
	}
	if snap = s.key(proto.KeyEscape); snap.Candidates != nil || snap.Text() != "景" {
		t.Fatal("Esc 應只關閉候選、保留組字")
	}
	if snap = s.key(proto.KeyEscape); snap.Text() != "" {
		t.Fatal("第二次 Esc 應放棄組字")
	}
}

// 使用者回報：選字時上下鍵不能移動，只能按數字，像是卡死。
func TestCandidateHighlightMovesWithArrows(t *testing.T) {
	s := newSession(t)
	s.reading("ㄐㄧㄥˇ")
	snap := s.key(proto.KeyDown)
	at := func(want int, text string) {
		t.Helper()
		c := snap.Candidates
		if c == nil || c.Highlight != want || c.Highlight < 0 || c.Highlight >= len(c.Items) || c.Items[c.Highlight].Text != text {
			t.Fatalf("反白應在第 %d 項「%s」：%+v", want, text, c)
		}
	}
	at(0, "景")
	snap = s.key(proto.KeyDown)
	at(1, "井")
	snap = s.key(proto.KeyDown)
	at(2, "ㄐㄧㄥˇ")               // 漢字候選之後可選原樣注音
	snap = s.key(proto.KeyDown) // 只有一種詞長：走過尾端回到開頭，不停在原地
	at(0, "景")
	snap = s.key(proto.KeyUp)
	at(2, "ㄐㄧㄥˇ")
	snap = s.key(proto.KeyUp)
	at(1, "井")
	if snap = s.key(proto.KeyEnter); snap.Candidates != nil || snap.Text() != "井" || snap.Commit != "" {
		t.Fatalf("Enter 應選取反白的候選而不提交：%+v", snap)
	}
}

// 各詞長的候選由長到短接成一份清單：往下走過尾端接到較短的詞長，往上則回到較長的。
func TestCandidateHighlightCrossesWordLengths(t *testing.T) {
	s := newSession(t)
	s.reading("ㄈㄥ")
	s.reading("ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.key(proto.KeyDown)
	if c := snap.Candidates; c == nil || c.Length != 2 || c.Highlight < 0 || c.Highlight >= len(c.Items) || c.Items[c.Highlight].Text != "風景" {
		t.Fatalf("應先開最長的詞：%+v", c)
	}
	if c := s.key(proto.KeyDown).Candidates; c == nil || c.Length != 1 || c.Highlight < 0 || c.Highlight >= len(c.Items) || c.Items[c.Highlight].Text != "風" {
		t.Fatalf("往下應接到較短的詞長：%+v", c)
	}
	if c := s.key(proto.KeyUp).Candidates; c == nil || c.Length != 2 || c.Highlight < 0 || c.Highlight >= len(c.Items) || c.Items[c.Highlight].Text != "風景" {
		t.Fatalf("往上應回到較長的詞長：%+v", c)
	}
}

func TestCommitExactlyOnce(t *testing.T) {
	s := newSession(t)
	s.reading("ㄈㄥ")
	s.reading("ㄐㄧㄥˇ")
	snap := s.key(proto.KeyEnter)
	if snap.Commit != "風景" || snap.Text() != "" || !snap.Handled {
		t.Fatalf("提交：%+v", snap)
	}
	if snap = s.key(proto.KeyEnter); snap.Commit != "" || snap.Handled {
		t.Fatal("已無組字時 Enter 應交還應用程式，且不得再次提交")
	}
}

func TestPauseLearning(t *testing.T) {
	s := newSession(t)
	s.send(proto.Request{Type: proto.Pause, On: true})
	s.reading("ㄨㄛˇ")
	s.key(proto.KeyEnter)
	if s.learning().Total != 0 {
		t.Fatal("暫停學習時不應有任何學習紀錄")
	}
	s.send(proto.Request{Type: proto.Pause})
	s.reading("ㄨㄛˇ")
	s.key(proto.KeyEnter)
	if s.learning().Total == 0 {
		t.Fatal("恢復後應學習")
	}
}

func TestInvalidSelectIsReported(t *testing.T) {
	s := newSession(t)
	s.reading("ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Candidates})
	if snap := s.send(proto.Request{Type: proto.Select, Index: 99}); len(snap.Notices) == 0 {
		t.Fatal("無效的選取應回報")
	}
}

func TestPunctuation(t *testing.T) {
	s := newSession(t)
	if snap := s.key("<"); !snap.Handled || snap.Commit != "" || snap.Text() != "，" {
		t.Fatalf("標點應留在組字區：%+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "，" || snap.Text() != "" {
		t.Fatalf("Enter 才提交標點：%+v", snap)
	}
	s.reading("ㄨㄛˇ")
	if snap := s.key(">"); !snap.Handled || snap.Commit != "" || snap.Text() != "我。" {
		t.Fatalf("組字與標點一起保留：%+v", snap)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "我。" || snap.Text() != "" {
		t.Fatalf("提交應與顯示相同：%+v", snap)
	}
}

func TestVisibleCharactersStayInPreedit(t *testing.T) {
	for _, k := range []string{"3", "4", "6", "7", "A", "@", "#"} {
		t.Run(k, func(t *testing.T) {
			s := newSession(t)
			s.reading("ㄨㄛˇ")
			s.reading("ㄔ")
			s.key(proto.KeyLeft)
			snap := s.key(k)
			if !snap.Handled || snap.Commit != "" || snap.Text() != "我"+k+"吃" || snap.Cursor.Rune != 2 {
				t.Fatalf("字元應留在組字游標處：%+v", snap)
			}
			if snap = s.key(proto.KeyBackspace); !snap.Handled || snap.Text() != "我吃" {
				t.Fatalf("誤按字元應可單獨刪除：%+v", snap)
			}
		})
	}
}

func TestToggleEnglishMode(t *testing.T) {
	for _, mode := range []proto.Request{{Type: proto.Toggle}, {Type: proto.Mode, On: true}} {
		s := newSession(t)
		s.reading("ㄨㄛˇ")
		s.reading("ㄔ")
		s.key(proto.KeyLeft)
		s.key(proto.KeyDown)
		snap := s.send(mode)
		if snap.Commit != "" || snap.Text() != "我吃" || snap.Cursor.Rune != 1 || snap.Mode != proto.ModeEnglish || snap.Candidates != nil {
			t.Fatalf("切到英文應保留組字與游標並關閉候選：%+v", snap)
		}
		text := ""
		for _, k := range "aZ1234 <`@" {
			text += string(k)
			snap = s.key(string(k))
			if !snap.Handled || snap.Commit != "" || snap.Text() != "我"+text+"吃" || snap.Cursor.Rune != 1+len([]rune(text)) || snap.Candidates != nil {
				t.Fatalf("英文模式應在游標處原樣插入：%+v", snap)
			}
		}
		s.key(proto.KeyLeft)
		if snap = s.key(proto.KeyBackspace); snap.Text() != "我aZ1234 <@吃" {
			t.Fatalf("英文模式可移動並單獨刪除：%+v", snap)
		}
		if snap = s.send(proto.Request{Type: proto.Toggle}); snap.Mode != proto.ModeZhuyin || snap.Commit != "" {
			t.Fatalf("切回注音不應提交：%+v", snap)
		}
		if snap = s.reading("ㄒㄧㄤˇ"); snap.Text() != "我aZ1234 <想@吃" {
			t.Fatalf("切回注音可在原位置繼續組字：%+v", snap)
		}
		s.send(proto.Request{Type: proto.Mode, On: true})
		if snap = s.key(proto.KeyEnter); !snap.Handled || snap.Commit != "我aZ1234 <想@吃" || snap.Text() != "" {
			t.Fatalf("英文模式 Enter 應提交所見混合文字：%+v", snap)
		}
		for _, k := range []string{"j", "1", "<", " ", proto.KeyBackspace, proto.KeyLeft, proto.KeyEnter} {
			if snap = s.key(k); snap.Handled || snap.Mode != proto.ModeEnglish {
				t.Fatalf("英文模式無組字時 %q 應交還應用程式：%+v", k, snap)
			}
		}
		s.send(proto.Request{Type: proto.Mode})
		if !s.key("j").Handled {
			t.Fatal("Mode 不帶 On 應設回注音")
		}
	}
}

// #90：切到英文清掉句中未打完的注音，已組好的字與游標保留；之後的英數接在游標處。
func TestEnglishClearsPendingZhuyin(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.reading("ㄔ")
	s.key(proto.KeyLeft)
	s.key("v") // 尚未完成的 ㄒ
	snap := s.send(proto.Request{Type: proto.Toggle})
	if snap.Text() != "我吃" || snap.Commit != "" || unfinished(snap) != "" || snap.Cursor.Rune != 1 || snap.Mode != proto.ModeEnglish {
		t.Fatalf("切到英文應清掉未打完的注音、保留已組好的字與游標：%+v", snap)
	}
	if snap := s.key("1"); snap.Text() != "我1吃" || snap.Commit != "" || snap.Cursor.Rune != 2 {
		t.Fatalf("英數輸入應接在游標處：%+v", snap)
	}
	if snap := s.key(proto.KeyBackspace); snap.Text() != "我吃" {
		t.Fatalf("退格應只刪誤按數字：%+v", snap)
	}
	if snap := s.send(proto.Request{Type: proto.Toggle, Restore: true}); snap.Text() != "我吃" || unfinished(snap) != "" {
		t.Fatalf("切到英文後有過操作，切回注音不放回清掉的注音：%+v", snap)
	}
	s.send(proto.Request{Type: proto.Toggle})
	if snap := s.key(proto.KeyEscape); !snap.Handled || snap.Text() != "" || snap.Commit != "" {
		t.Fatalf("英文模式 Esc 可取消組字：%+v", snap)
	}
}

func learningSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Basic()
		sys.SetUni("麻煩", 0.01)
		return lex, sys
	}, 0)
}

func TestEnglishHidesChineseSuggestions(t *testing.T) {
	s := learningSession(t)
	if snap := s.reading("ㄇㄚˊ"); snap.Suggestion != "煩" {
		t.Fatalf("需有中文補全：%+v", snap)
	}
	if snap := s.send(proto.Request{Type: proto.Toggle}); snap.Suggestion != "" {
		t.Fatalf("英文模式不應顯示中文補全：%+v", snap)
	}
	if snap := s.key(proto.KeyTab); !snap.Handled || snap.Commit != "" || snap.Text() != "麻" { // 組字中吃掉不動作（#106）
		t.Fatalf("英文 Tab 不應接受中文補全：%+v", snap)
	}
	if snap := s.send(proto.Request{Type: proto.Toggle}); snap.Suggestion != "煩" {
		t.Fatalf("切回注音應恢復補全：%+v", snap)
	}
}

func TestCommitPreservesPendingPosition(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.reading("ㄔ")
	s.key(proto.KeyLeft)
	s.key("v")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我ㄒ吃" || snap.Text() != "" {
		t.Fatalf("提交不能把句中尚未完成注音移到句尾：%+v", snap)
	}
}

// 使用者回報：退格之後「輸入什麼字都無法顯示」。原因是收進了沒有任何字可讀的音節
// （候選關閉後數字鍵變回注音鍵，多按一下就組出 ㄅㄨㄛˇ 這類音節），解碼找不到路徑，整個組字區空白。
// #109 起這種音節連同聲調原樣留在組字區：看得到、可退格，刪掉聲調後注音回到未完成，可改打。
func TestUntypableSyllableStaysAsLiteral(t *testing.T) {
	s := newSession(t)
	s.reading("ㄒㄧㄤˇ")
	var snap proto.Snapshot
	for _, k := range "1ji3" { // ㄅ ㄨ ㄛ ˇ
		snap = s.key(string(k))
	}
	if !snap.Handled || snap.Text() != "想ㄅㄨㄛˇ" || unfinished(snap) != "" {
		t.Fatalf("沒有字可讀的音節應連同聲調原樣留在畫面上：%q 暫存 %q", snap.Text(), unfinished(snap))
	}
	if snap = s.key(proto.KeyBackspace); snap.Text() != "想ㄅㄨㄛ" || unfinished(snap) != "ㄅㄨㄛ" {
		t.Fatalf("退格先刪聲調，其餘注音回到未完成：%q 暫存 %q", snap.Text(), unfinished(snap))
	}
	for range 3 {
		snap = s.key(proto.KeyBackspace)
	}
	if snap = s.reading("ㄨㄛˇ"); snap.Text() != "想我" {
		t.Fatalf("退格改掉之後應能繼續輸入：%q", snap.Text())
	}
}

// 退格把片語切開、剩下沒有單字可讀的音節時，解碼沒有路徑：以注音原樣顯示與提交，不得空白，
// 也不得因此什麼都打不進去。
func TestOrphanSyllableShowsAsZhuyin(t *testing.T) {
	s := newSession(t)
	s.reading("ㄇㄚˊ")
	if snap := s.reading("ㄈㄢˊ"); snap.Text() != "麻煩" {
		t.Fatalf("接在 ㄇㄚˊ 後面解得出路徑，應該收：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	snap := s.key(proto.KeyBackspace)
	if snap.Text() != "ㄈㄢˊ" || snap.Cursor.Rune != 0 {
		t.Fatalf("孤兒音節應以注音原樣顯示：%q 游標 %+v", snap.Text(), snap.Cursor)
	}
	if snap = s.reading("ㄇㄚˊ"); snap.Text() != "麻煩" {
		t.Fatalf("補回去之後應恢復：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.key(proto.KeyBackspace)
	if snap = s.key(proto.KeyEnter); snap.Commit != "ㄈㄢˊ" {
		t.Fatalf("所見即所得：應提交畫面上的注音，得到 %q", snap.Commit)
	}
	if snap = s.reading("ㄈㄢˊ"); snap.Text() != "ㄈㄢˊ" || snap.Cursor.Rune != 3 || unfinished(snap) != "" {
		t.Fatalf("單獨的 ㄈㄢˊ 解不出路徑，應連同聲調原樣留下（#109），不收成音節：%q", snap.Text())
	}
}
