//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 關閉學習仍要照常推論、使用前文，神經選字的結果也不寫入個人資料。
func TestNoLearningKeepsNeuralSelectionAndContext(t *testing.T) {
	s := scoringBox(t, sessiontest.Basic, ipcNoLearning, 0)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	if snap := s.reading("ㄨㄛˇ ㄐㄧㄥˇ"); snap.Text() != "我井" || scoreTrace(s) != "N" {
		t.Fatalf("關閉學習時神經選字照常：%q 呼叫紀錄 %q", snap.Text(), scoreTrace(s))
	}
	c := s.key(proto.KeyEnter)
	if c.Commit != "我井" || c.ContextID == 0 {
		t.Fatalf("關閉學習仍記錄前文：%+v", c)
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: c.ContextID})
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	if got := scoreTrace(s); !strings.HasSuffix(got, "C") {
		t.Fatalf("神經選字未收到前文：%q", got)
	}
	checkNoLearnedWords(t, s)
}

func TestCandidateNoteForCustomWord(t *testing.T) {
	lex, sys := markWords()
	s := fuzzyBox(t, fuzzy.Config{}.With(fuzzy.SSh, fuzzy.Select), lex, sys)
	addMarkWord(t, s)
	s.reading("ㄕˋ ㄐㄧㄝˊ")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 || snap.Candidates.Items[0].Text != "世傑" || snap.Candidates.Items[0].Note != "我的詞彙" {
		t.Fatalf("模糊音的附註蓋掉自訂詞標示：%+v", snap.Candidates)
	}
}

// 0.2.0 Linux .13：預設提交的「是傑」不留下更正，仍不得蓋過後來加入的「世傑」。
func TestVocabAddBeatsEarlierPlainCommit(t *testing.T) {
	data := sessionData(t, markWords)
	s := mixedDataBox(t, data, 0, false, "")
	const r = "ㄕˋ ㄐㄧㄝˊ"
	s.reading(r)
	if got := s.key(proto.KeyEnter).Commit; got != "是傑" {
		t.Fatalf("前提：預設提交 %q", got)
	}
	if got := s.reading(r).Text(); got != "是傑" {
		t.Fatalf("前提：學習後 %q", got)
	}
	s.send(proto.Request{Type: proto.Cancel})
	addMarkWord(t, s)
	if got := s.reading(r).Text(); got != "世傑" {
		t.Fatalf("加入自訂詞後：%q", got)
	}

	// 只有分開使用的單詞計數，沒有「是→傑」的連用證據，不另外記成手選。
	s = mixedDataBox(t, data, 0, false, `{"Format":8,"Uni":{"是":0.25,"傑":0.25},"Total":0.5,"Uses":{"是":1,"傑":1}}`)
	addMarkWord(t, s)
	if st := tonelessStore(t, s); len(st.Readings) != 0 || len(st.Corrections) != 0 {
		t.Fatalf("沒有衝突時不記成手選：%v %v", st.Corrections, st.Readings)
	}
}

func TestPassiveFirstWordDoesNotBreakCompleteWord(t *testing.T) {
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for _, x := range []struct {
		w, r  string
		p, rw float64
	}{
		{"切", "ㄑㄧㄝ", 3e-5, 1}, {"入", "ㄖㄨˋ", 9e-5, 1}, {"肉", "ㄖㄨˋ", 4.7e-5, .1}, {"切入", "ㄑㄧㄝ ㄖㄨˋ", 1.4e-5, 1},
	} {
		entries = append(entries, lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: x.rw})
		sys.SetUni(x.w, x.p)
	}
	sys.SetBi("切", "肉", .004)
	sys.SetBi("切", "入", .00025)
	p := learningPack(t, entries, sys)
	data := p.dir
	s := mixedDataBox(t, data, 0, false, "")
	check := func() {
		t.Helper()
		s.reading("ㄑㄧㄝ")
		got := s.reading("ㄖㄨˋ")
		if got.Text() != "切入" {
			t.Fatalf("被動送出單字後，完整詞變成 %q", got.Text())
		}
		s.key(proto.KeyEscape)
	}
	check()
	for i := 0; i < 100; i++ {
		s.reading("ㄑㄧㄝ")
		s.key(proto.KeyEnter)
		if i == 0 || i == 99 {
			check()
		}
	}
	// 以同一份 C 個人資料累積到一萬次，再看整詞是否仍能勝出。
	s.engine.advance(s.engine.conn)
	b0, err := os.ReadFile(s.engine.user)
	if err != nil {
		t.Fatal(err)
	}
	p.load(string(b0), 0)
	p.add(fmt.Sprintf("personal_probe\trepeat\t%d,9900", p.entry("切")))
	end := p.snapshot()
	p.run()
	s = mixedDataBox(t, data, 0, false, p.replies[end])
	check()
	// 舊資料只保留累積次數，省略使用證據。
	st := p.store(end)
	for _, k := range []string{"Corrections", "EvidenceByContext", "EvidenceByWord"} {
		delete(st, k)
	}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	s = mixedDataBox(t, data, 0, false, string(b))
	check()
	// 重複刪除重打也不影響整詞。
	s.reading("ㄑㄧㄝ")
	for i := 0; i < 3; i++ {
		got := s.reading("ㄖㄨˋ")
		if got.Text() != "切入" {
			t.Fatal(got.Text())
		}
		s.key(proto.KeyBackspace)
	}
}

func habitShown(s *sessionBox, reading string) string {
	s.send(proto.Request{Type: proto.Cancel})
	text := s.reading(reading).Text()
	s.send(proto.Request{Type: proto.Cancel})
	return text
}

// habitPickIn 打 leftReading＋ㄔㄥˊ ㄕˋ、選 word 再提交；left 為空字串時句首打。
func habitPickIn(t *testing.T, s *sessionBox, leftReading string, at int, word string) {
	t.Helper()
	s.send(proto.Request{Type: proto.Cancel})
	s.reading(strings.TrimSpace(leftReading + " ㄔㄥˊ ㄕˋ"))
	s.send(proto.Request{Type: proto.Cursor, To: at})
	s.send(proto.Request{Type: proto.Candidates, Length: len([]rune(word))})
	pickText(t, s, word)
	s.key(proto.KeyEnd)
	if got := s.key(proto.KeyEnter).Commit; !strings.HasSuffix(got, word) {
		t.Fatalf("手選 %q 後送出 %q", word, got)
	}
}

// #218：手選幾次「程式」之後，沒打過的語境也上來。
func TestReadingHabitAppliesInNewContext(t *testing.T) {
	s := mixedDataBox(t, sessionData(t, sessiontest.ReadingHabit), ipcDailyClock, false, "")
	for _, c := range []struct{ reading, want string }{
		{"ㄉㄜ˙ ㄔㄥˊ ㄕˋ", "的城市"}, {"ㄓㄜˋ ㄍㄜ˙ ㄔㄥˊ ㄕˋ", "這個城市"},
	} {
		if got := habitShown(s, c.reading); got != c.want {
			t.Fatalf("測試前提：%s 應該是 %q，實得 %q", c.reading, c.want, got)
		}
	}
	// 第一天在「用」後面選一次：只有這個語境變，其他語境不變（單次選擇不蓋過任意語境）。
	habitPickIn(t, s, "ㄩㄥˋ", 1, "程式")
	if got := habitShown(s, "ㄓㄜˋ ㄍㄜ˙ ㄔㄥˊ ㄕˋ"); got != "這個城市" {
		t.Fatalf("單次手選外溢到別的語境：%q", got)
	}
	// 同一天在別的語境再選，還是只算一天。
	habitPickIn(t, s, "ㄒㄧㄝˇ", 1, "程式")
	if got := habitShown(s, "ㄓㄜˋ ㄍㄜ˙ ㄔㄥˊ ㄕˋ"); got != "這個城市" {
		t.Fatalf("同一天的手選破壞每日上限：%q", got)
	}
	// 隔天再選一次還不夠，
	s.engine.advance(s.engine.conn)
	habitPickIn(t, s, "ㄎㄢˋ", 1, "程式")
	if got := habitShown(s, "ㄓㄜˋ ㄍㄜ˙ ㄔㄥˊ ㄕˋ"); got != "這個城市" {
		t.Fatalf("第二天還不該生效：%q", got)
	}
	// 第三天再選一次：習慣成立。
	s.engine.advance(s.engine.conn)
	habitPickIn(t, s, "ㄆㄠˇ", 1, "程式")
	for _, c := range []struct{ reading, want string }{
		{"ㄉㄜ˙ ㄔㄥˊ ㄕˋ", "的程式"},
		{"ㄓㄜˋ ㄍㄜ˙ ㄔㄥˊ ㄕˋ", "這個程式"},
		{"ㄔㄥˊ ㄕˋ", "程式"},
		// 系統差距遠超過習慣分數的語境不受影響，
		{"ㄉㄚˋ ㄔㄥˊ ㄕˋ", "大城市"},
		// 也不拆完整詞：前面的詞、後面的詞、以及它自己是前綴的更長的詞。
		{"ㄔㄥˊ ㄕˋ ㄇㄚˇ", "程式碼"},
		{"ㄍㄨㄛˋ ㄔㄥˊ ㄕˋ", "過程是"},
		{"ㄍㄞˇ ㄔㄥˊ ㄕˋ", "改成是"},
		{"ㄍㄞˇ ㄔㄥˊ", "改成"},
	} {
		if got := habitShown(s, c.reading); got != c.want {
			t.Errorf("%s = %q，want %q", c.reading, got, c.want)
		}
	}
}
