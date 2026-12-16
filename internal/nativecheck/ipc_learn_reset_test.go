//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func resetContextBox(t *testing.T) *sessionBox {
	t.Helper()
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, w := range []struct {
			word, reading string
			p             float64
		}{{"風", "ㄈㄥ", .005}, {"景", "ㄐㄧㄥˇ", .001}, {"井", "ㄐㄧㄥˇ", .005}} {
			lex.Add(lexicon.Entry{Surface: w.word, Reading: zhuyin.ParseReading(w.reading), PRW: 1})
			sys.SetUni(w.word, w.p)
		}
		sys.SetBi("風", "景", .9)
		return lex, sys
	}, 0)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}

// 清除學習紀錄（#301）：輸入框留著的前文是清除前打的字，清除後不再拿來選字，下一次送出也不跟它學成相鄰詞。
func TestForgetLearningDropsDocumentContext(t *testing.T) {
	s := resetContextBox(t)
	s.reading("ㄈㄥ")
	id := s.key(proto.KeyEnter).ContextID
	if id == 0 {
		t.Fatal("前文代號為零")
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
	if !s.engine.call(s.engine.conn, ipc.OpResetPersonal).OK {
		t.Fatal("清除學習紀錄失敗")
	}
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "井" {
		t.Fatalf("清除後仍以清除前的「風」當前文：%s", got)
	}
	s.key(proto.KeyEnter)
	st := s.learning()
	for k := range st.Bi {
		if k == "風\t井" || k == "風\t景" {
			t.Fatalf("清除前的前文被學成相鄰詞：%q", k)
		}
	}
	if st.Uni["井"] == 0 {
		t.Fatal("清除後新打的字要照常學")
	}
}

// 組字途中清除：畫面上那段照舊送出，但它是清除前打的（含清除前的手選），送出時不學；之後的組字照常學。
func TestForgetLearningWhileComposingSkipsThatComposition(t *testing.T) {
	s := resetContextBox(t)
	s.reading("ㄐㄧㄥˇ")
	if !s.engine.call(s.engine.conn, ipc.OpResetPersonal).OK {
		t.Fatal("清除學習紀錄失敗")
	}
	if got := s.key(proto.KeyEnter).Commit; got != "井" {
		t.Fatalf("組字照常送出：%q", got)
	}
	checkNoLearnedWords(t, s)
	s.reading("ㄈㄥ")
	s.key(proto.KeyEnter)
	if s.learning().Uni["風"] == 0 {
		t.Fatal("下一段組字要照常學")
	}
}

func TestPrivateCompositionNeverLearnsAfterLeavingField(t *testing.T) {
	s := learningSession(t)
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄇㄚˊ", Private: true})
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄈㄢˊ", Private: true})
	if snap := s.key(proto.KeyEnter); snap.Commit != "麻煩" {
		t.Fatalf("提交應不受影響：%+v", snap)
	}
	checkNoLearnedWords(t, s)
	s.reading("ㄇㄚˊ")
	s.reading("ㄈㄢˊ")
	s.key(proto.KeyEnter)
	if len(s.learning().EvidenceByWord["麻煩"]) == 0 {
		t.Fatal("下一次一般組字應正常學習")
	}
}

func checkNoLearnedWords(t *testing.T, s *sessionBox) {
	t.Helper()
	s.engine.advance(s.engine.conn)
	b, err := os.ReadFile(s.engine.user)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	st := fixedStore(t, string(b))
	for _, name := range []string{"Uni", "Bi", "EvidenceByContext", "EvidenceByWord", "Corrections"} {
		if len(tableOf(st, name)) != 0 {
			t.Fatalf("意外記入 %s：%s", name, b)
		}
	}
	if n, _ := st["Total"].(float64); n != 0 {
		t.Fatalf("意外增加學習次數：%s", b)
	}
}

func TestCompletionLearningKeepsSourceUntilCommit(t *testing.T) {
	s := learningSession(t)
	if snap := s.reading("ㄇㄚˊ"); snap.Suggestion != "煩" {
		t.Fatalf("測試需要麻煩的補全：%+v", snap)
	}
	s.key(proto.KeyTab)
	checkNoLearnedWords(t, s)
	s.key(proto.KeyEnter)
	if got := s.learning().Bi[lm.BOS+"\t麻煩"]; got != 0.5 {
		t.Fatalf("Tab 提交應保留補全權重：%g", got)
	}
	s = learningSession(t)
	s.reading("ㄇㄚˊ")
	s.key(proto.KeyTab)
	s.key(proto.KeyEscape)
	checkNoLearnedWords(t, s)
}
