//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 同一個讀音和左右鄰音，系統首選「載」、已存更正「再」、本次手選「在」。
// 停止學習「在」後，手選仍應暫時遮住「再」，但不能讓「在」加分。
func TestCorrectionOverrideShadowsStoredEvenWhenTombstoned(t *testing.T) {
	const reading = "ㄨㄛˇ ㄗㄞˋ ㄏㄞˇ"
	const seed = `{"Format":8,"Time":1700000000,"TimeSet":true,"CorrectionSerial":1,
    "Corrections":{"ㄗㄞˋ\tㄨㄛˇ\tㄏㄞˇ":{"Reading":"ㄗㄞˋ","Left":"ㄨㄛˇ","Right":"ㄏㄞˇ","Word":"再","Updated":1700000000,"Serial":1}}}`
	sys := lm.NewMem()
	var entries []lexicon.Entry
	for _, w := range []struct {
		word, reading string
		prob          float64
	}{
		{"我", "ㄨㄛˇ", 0.01}, {"海", "ㄏㄞˇ", 0.01}, {"載", "ㄗㄞˋ", 0.001}, {"再", "ㄗㄞˋ", 0.00005}, {"在", "ㄗㄞˋ", 0.0001},
	} {
		entries = append(entries, lexicon.Entry{Surface: w.word, Reading: zhuyin.ParseReading(w.reading), PRW: 1})
		sys.SetUni(w.word, w.prob)
	}
	data, _ := engineTestPack(t, entries, sys)
	for _, tc := range []struct {
		name, want string
		forget     bool
	}{
		{"manual", "我在海我在海", false}, {"forgotten", "我在海我載海", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dataWrite(t, dir, "user.json", []byte(seed))
			s := openUserBox(t, data, filepath.Join(dir, "user.json"))
			if tc.forget {
				s.send(proto.Request{Type: proto.Forget, Word: "在"})
			}
			if got := s.reading(reading).Text(); got != "我再海" {
				t.Fatalf("已存更正未生效 %q", got)
			}
			pickAt(t, s, 1, "在")
			s.send(proto.Request{Type: proto.Cursor, To: 3})
			if got := s.reading(reading).Text(); got != tc.want {
				t.Errorf("重複語境得到 %q，應為 %q", got, tc.want)
			}
			s.send(proto.Request{Type: proto.Cancel})
			if got := s.reading(reading).Text(); got != "我再海" {
				t.Fatalf("取消後應恢復已存更正 %q", got)
			}
		})
	}
}

func pickAt(t *testing.T, s *sessionBox, at int, word string) proto.Snapshot {
	t.Helper()
	s.send(proto.Request{Type: proto.Cursor, To: at})
	s.send(proto.Request{Type: proto.Candidates, Length: len([]rune(word))})
	return pickText(t, s, word)
}

const xinTu = "ㄒㄧㄣ ㄊㄨˊ"
const repeatedXinTu = xinTu + " ㄅㄧㄥˋ " + xinTu

func evidencePack(t *testing.T, longWord bool) string {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	add := func(word, reading string, prob float64) {
		entries = append(entries, lexicon.Entry{Surface: word, Reading: zhuyin.ParseReading(reading), PRW: 1})
		sys.SetUni(word, prob)
	}
	add("心", "ㄒㄧㄣ", .3)
	add("新", "ㄒㄧㄣ", .1)
	add("圖", "ㄊㄨˊ", .2)
	add("並", "ㄅㄧㄥˋ", .1)
	add("意", "ㄧˋ", .2)
	if longWord {
		add("新圖", xinTu, .00001)
	}
	data, _ := engineTestPack(t, entries, sys)
	return data
}

func evidenceSession(t *testing.T) *sessionBox {
	t.Helper()
	dir := t.TempDir()
	dataWrite(t, dir, "user.json", []byte(`{"Format":8}`))
	return openUserBox(t, evidencePack(t, false), filepath.Join(dir, "user.json"))
}

func TestCurrentCorrectionOverridesPersistedPreference(t *testing.T) {
	s := evidenceSession(t)
	s.reading("ㄅㄧㄥˋ " + xinTu)
	pickAt(t, s, 1, "心")
	s.key(proto.KeyEnter)
	if len(s.learning().Corrections) != 1 {
		t.Fatal("未建立已存更正")
	}
	s.reading(repeatedXinTu)
	if got := pickAt(t, s, 0, "新").Text(); got != "新圖並新圖" {
		t.Fatal("當次更正應優先於舊的條件偏好", got)
	}
	s.key(proto.KeyEscape)
	if got := s.reading("ㄅㄧㄥˋ " + xinTu).Text(); got != "並心圖" {
		t.Fatal("取消不得替換舊的持久偏好", got)
	}
}

func TestScopedCorrectionCommitRestartAndCandidateRanking(t *testing.T) {
	data := evidencePack(t, false)
	dir := t.TempDir()
	dataWrite(t, dir, "user.json", []byte(`{"Format":8}`))
	user := filepath.Join(dir, "user.json")
	// 子測試關閉連線並等候服務退出後，下一個服務才接手同一份存檔。
	if !t.Run("commit", func(t *testing.T) {
		s := openUserBox(t, data, user)
		s.reading(xinTu)
		pickAt(t, s, 0, "新")
		if len(s.learning().Corrections) != 0 {
			t.Fatal("選取即持久化")
		}
		s.key(proto.KeyEnter)
		if len(s.learning().Corrections) != 1 {
			t.Fatal("提交必須恰好學習一次")
		}
	}) {
		return
	}
	s := openUserBox(t, data, user)
	if got := s.reading(xinTu).Text(); got != "新圖" {
		t.Fatal("重啟後遺失更正", got)
	}
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	c := s.send(proto.Request{Type: proto.Candidates, Length: 1}).Candidates
	if c == nil || len(c.Items) == 0 || c.Items[0].Text != "新" {
		t.Fatal("候選排序未使用相同條件偏好", c)
	}
}

func TestCorrectionDoesNotPersistCancelledOrPrivateSelection(t *testing.T) {
	for _, mode := range []string{"cancel", "delete", "private", "pause"} {
		t.Run(mode, func(t *testing.T) {
			s := evidenceSession(t)
			s.reading(xinTu)
			pickAt(t, s, 0, "新")
			switch mode {
			case "cancel":
				s.key(proto.KeyEscape)
			case "delete":
				s.send(proto.Request{Type: proto.Cursor, To: 1})
				s.key(proto.KeyBackspace)
				s.key(proto.KeyEnter)
			case "private":
				s.send(proto.Request{Type: proto.Commit, Private: true})
			case "pause":
				s.send(proto.Request{Type: proto.Pause, On: true})
				s.key(proto.KeyEnter)
			}
			if len(s.learning().Corrections) != 0 {
				t.Fatal("不應留下持久更正")
			}
		})
	}
}

func TestLocalCorrectionUsesMatchingContextWithoutPersistentLearning(t *testing.T) {
	s := evidenceSession(t)
	s.reading(repeatedXinTu)
	pickAt(t, s, 0, "新")
	if got := s.last.Text(); got != "新圖並新圖" {
		t.Fatal(got)
	}
	if s.learning().Total != 0 {
		t.Fatal("尚未提交不得更新持久模型")
	}
	other := &sessionBox{engine: s.engine, id: s.engine.open(proto.ModeZhuyin)}
	if got := other.reading(xinTu).Text(); got != "心圖" {
		t.Fatal("證據外溢到其他 session", got)
	}
	s.key(proto.KeyEnter)
	if st := s.learning(); st.Uni["新"] != 0.5 {
		t.Fatal("一般計數各只學一次；強手選另存於條件偏好", st.Uni)
	}
}

func TestLocalExplicitCorrectionOutweighsEarlierPassiveChoice(t *testing.T) {
	s := evidenceSession(t)
	s.reading("ㄅㄧㄥˋ ㄒㄧㄣ")
	s.key(proto.KeyEnter)
	s.reading(repeatedXinTu)
	pickAt(t, s, 0, "新")
	if got := s.last.Text(); got != "新圖並新圖" {
		t.Fatal(got)
	}
	if st := s.learning(); st.Bi["並\t心"] != .25 || st.Bi["並\t新"] != 0 {
		t.Fatal("只調整本次組字，不提早改掉歷史")
	}
	for _, k := range []string{proto.KeyRight, proto.KeyLeft, proto.KeyRight} {
		if got := s.key(k).Text(); got != "新圖並新圖" {
			t.Fatal("游標移動不能讓暫時證據自我強化或變動", got)
		}
	}
}

func TestLocalCorrectionDoesNotReplaceDifferentContextOrCrossLiteral(t *testing.T) {
	s := evidenceSession(t)
	s.reading("ㄒㄧㄣ ㄊㄨˊ ㄅㄧㄥˋ ㄒㄧㄣ ㄧˋ")
	pickAt(t, s, 0, "新")
	if got := s.last.Text(); got != "新圖並心意" {
		t.Fatal(got)
	}
	s = evidenceSession(t)
	s.reading("ㄅㄧㄥˋ ㄒㄧㄣ ㄊㄨˊ ㄅㄧㄥˋ ㄒㄧㄣ ㄧˋ")
	pickAt(t, s, 1, "新")
	if got := s.last.Text(); got != "並新圖並心意" {
		t.Fatal("共同左鄰不能蓋過不同右鄰", got)
	}
	s = evidenceSession(t)
	s.reading(xinTu)
	pickAt(t, s, 0, "新")
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	s.key("<")
	if got := s.reading(xinTu).Text(); got != "新圖，心圖" {
		t.Fatal(got)
	}
}

func TestLocalCorrectionIsRetractedByEditsCancelAndPrivacy(t *testing.T) {
	for _, action := range []string{"delete", "replace", "cancel", "pause", "private"} {
		t.Run(action, func(t *testing.T) {
			s := evidenceSession(t)
			s.reading(repeatedXinTu)
			pickAt(t, s, 0, "新")
			switch action {
			case "delete":
				s.send(proto.Request{Type: proto.Cursor, To: 1})
				s.send(proto.Request{Type: proto.Backspace})
			case "replace":
				pickAt(t, s, 0, "心")
			case "cancel":
				s.send(proto.Request{Type: proto.Cancel})
				s.reading(xinTu)
			case "pause":
				s.send(proto.Request{Type: proto.Pause, On: true})
				s.send(proto.Request{Type: proto.Pause, On: false})
			case "private":
				s.send(proto.Request{Type: proto.Close, Private: true})
			}
			if got := s.last.Text(); !strings.HasSuffix(got, "心圖") {
				t.Fatal(got)
			}
			if s.learning().Total != 0 {
				t.Fatal("操作不應持久學習")
			}
		})
	}
}

func TestCandidateStartsAtCurrentSegmentRatherThanUnrelatedLongWord(t *testing.T) {
	s := openUserBox(t, evidencePack(t, true), filepath.Join(t.TempDir(), "user.json"))
	s.reading(xinTu)
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	c := s.key(proto.KeyDown).Candidates
	if c == nil || c.Length != 1 {
		t.Fatalf("應直接重選畫面上的心：%+v", c)
	}
	c = s.key(proto.KeyUp).Candidates
	if c == nil || c.Length != 2 {
		t.Fatalf("較長詞仍須可選：%+v", c)
	}
	if a := s.key(proto.KeyTab); a.Candidates == nil || a.Candidates.Length != 1 || a.Commit != "" {
		t.Fatal("Tab 只切詞長", a)
	}
	if a := s.key(proto.KeyTab); a.Candidates == nil || a.Candidates.Length != 2 || a.Commit != "" {
		t.Fatal(a)
	}
}

func TestCursorMovementDoesNotRewritePrefix(t *testing.T) {
	s := learningSession(t)
	want := s.reading("ㄇㄚˊ").Text()
	if want != "麻" {
		t.Fatal(want)
	}
	for _, k := range []string{proto.KeyLeft, proto.KeyRight, proto.KeyLeft} {
		if got := s.key(k).Text(); got != want {
			t.Fatalf("%s 只移動游標，不應把 %s 改成 %s", k, want, got)
		}
	}
	if got := s.key(proto.KeyEnter).Commit; got != want {
		t.Fatal(got)
	}
}
