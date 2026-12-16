//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func snapJSON(s proto.Snapshot) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// 使用 testdata/ipc.c 內建的測試評分器，經實際模型封包確認前文。
const (
	ipcBoundaryScorer     = 1 << 20
	ipcNoDigitContext     = 1 << 21
	ipcDocumentContextOff = 1 << 22
)

func scoringBox(t *testing.T, words sessionWords, flags, style int) *sessionBox {
	t.Helper()
	p := basicStyle()
	user := filepath.Join(t.TempDir(), "user.json")
	e := connectEngine(t, startStyledIPC(t, sessionData(t, words), flags|ipcNoErrorHint, user, p, styleBits(p.Behavior, flags)|ipcBoundaryScorer|style))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

// 有前文或數字旗標時「回憶」的 1 分足以換掉「會議」，沒前文時短句權重上限 0.5，不換。
func digitNeural(t *testing.T, style int, context bool) *sessionBox {
	t.Helper()
	s := scoringBox(t, sessiontest.Toneless, ipcToneOptional, style)
	if context {
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	}
	return s
}

// 每次呼叫一個位元組。D 是數字的固定代碼，C 是一般前文，N 表示沒有前文。
func scoreTrace(s *sessionBox) string {
	s.engine.Helper()
	b, err := os.ReadFile(s.engine.user + ".score")
	if err != nil {
		s.engine.Fatal(err)
	}
	return string(b)
}

func lastDigit(s *sessionBox) bool {
	s.engine.Helper()
	seen := scoreTrace(s)
	if seen == "" {
		s.engine.Fatal("沒有送評分")
	}
	return strings.HasSuffix(seen, "D")
}

func commitBare(s *sessionBox, text string) string {
	s.engine.Helper()
	s.bare(text)
	return s.key(proto.KeyEnter).Commit
}

func toggle(s *sessionBox) { s.send(proto.Request{Type: proto.Toggle}) }

// 英數模式打 digits（交還應用程式）後切回注音。
func typeDigitThenZhuyin(t *testing.T, s *sessionBox, digits string) {
	t.Helper()
	toggle(s)
	for _, d := range digits {
		if s.key(string(d)).Handled {
			t.Fatalf("英數模式沒在組字時的 %q 應交還應用程式", d)
		}
	}
	toggle(s)
}

// 英數模式打「3」、切回注音打「ㄏㄨㄟㄧ」：第一段帶 DigitBefore、不帶數字本身，權重照有前文。
func TestDigitTypedInEnglishModeReachesTheScorer(t *testing.T) {
	s := digitNeural(t, 0, true)
	typeDigitThenZhuyin(t, s, "3")
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "回憶" {
		t.Fatalf("帶數字旗標時應照有前文的權重換成回憶：%q", got)
	}
	if !lastDigit(s) {
		t.Fatalf("數字前文：%q", scoreTrace(s))
	}
	// 送出之後游標前是剛打的中文，不再帶（剛學過回憶，只看請求）。
	start := len(scoreTrace(s))
	commitBare(s, "ㄏㄨㄟㄧ")
	if len(scoreTrace(s)) == start || lastDigit(s) {
		t.Fatal("送出後還帶旗標")
	}
	// 外殼替使用者結束組字時，選填聲調的最後一個完整音節也要一起評分。
	s = digitNeural(t, 0, true)
	typeDigitThenZhuyin(t, s, "3")
	s.bare("ㄏㄨㄟㄧ")
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "回憶" || scoreTrace(s) != "D" {
		t.Fatalf("失焦送出 %q，評分紀錄 %q", got, scoreTrace(s))
	}
}

// 數字鍵盤在注音模式沒在組字時也交還應用程式，同樣記下（#75）；主鍵盤的數字在注音模式是注音鍵。
func TestKeypadDigitInZhuyinModeCounts(t *testing.T) {
	s := digitNeural(t, 0, true)
	if s.key(proto.KeypadPrefix + "7").Handled {
		t.Fatal("沒在組字時數字鍵盤應交還應用程式")
	}
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "回憶" || !lastDigit(s) {
		t.Fatalf("%q %+v", got, scoreTrace(s))
	}
}

// 數字之後又交還了別的鍵（字母、空白、方向鍵、Backspace 刪掉數字）：游標前不是數字，不帶。
func TestOtherPassedKeysClearTheDigit(t *testing.T) {
	for _, k := range []string{"a", " ", proto.KeyLeft, proto.KeyBackspace, proto.KeyEnter, proto.KeyEscape, proto.KeypadPrefix + "+"} {
		s := digitNeural(t, 0, true)
		toggle(s)
		s.key("3")
		if s.key(k).Handled {
			t.Fatalf("%q 應交還應用程式", k)
		}
		toggle(s)
		if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "會議" || lastDigit(s) {
			t.Fatalf("數字後再按 %q 還帶旗標：%q", k, got)
		}
	}
}

// Esc 清掉整段組字（游標回到數字後面也一樣當作新的開始：外殼的重設、失焦都是 cancel／commit）、
// 外殼的 cancel 與前文清除、私人欄位、暫停都清掉。
func TestDigitIsForgottenOnResetPrivateAndPause(t *testing.T) {
	for name, clear := range map[string]func(*sessionBox){
		"esc": func(s *sessionBox) {
			s.bare("ㄏㄨㄟ")
			s.key(proto.KeyEscape)
			s.key(proto.KeyEscape)
		},
		"cancel": func(s *sessionBox) { s.send(proto.Request{Type: proto.Cancel}) },
		"commit": func(s *sessionBox) { s.send(proto.Request{Type: proto.Commit}) },
		"pause":  func(s *sessionBox) { s.send(proto.Request{Type: proto.Pause, On: true}) },
	} {
		s := digitNeural(t, 0, true)
		typeDigitThenZhuyin(t, s, "3")
		clear(s)
		if name == "pause" {
			s.send(proto.Request{Type: proto.Pause})
		}
		if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "會議" || strings.HasSuffix(scoreTrace(s), "D") {
			t.Fatalf("%s 之後還帶旗標：%q", name, got)
		}
	}
}

// 前文確認的清除（context on=false）不清：Fcitx5 外殼每次切換中英前都送一次（.13 真機 trace 看到的順序）。
func TestDigitSurvivesContextClear(t *testing.T) {
	s := digitNeural(t, 0, true)
	s.send(proto.Request{Type: proto.Context})
	toggle(s)
	s.send(proto.Request{Type: proto.Context})
	s.key("3")
	s.send(proto.Request{Type: proto.Context})
	toggle(s)
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "回憶" || !lastDigit(s) {
		t.Fatalf("%q", got)
	}
}

// 私人欄位、暫停、前文設定關閉、外殼沒有前文確認時不帶；英數模式下照常記，切回注音才用。
func TestDigitIsNotSentInProtectedStates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		style   int
		context bool
	}{
		{"private", 0, true},
		{"context-off", ipcDocumentContextOff, true},
		{"no-shell-context", 0, false},
	} {
		s := digitNeural(t, tc.style, tc.context)
		toggle(s)
		s.send(proto.Request{Type: proto.Key, Key: "3", Private: tc.name == "private"})
		toggle(s)
		commitBare(s, "ㄏㄨㄟㄧ")
		if strings.Contains(scoreTrace(s), "D") {
			t.Fatalf("%s 帶了旗標", tc.name)
		}
	}
	// 暫停中打的數字：恢復後也不帶（暫停清掉）。
	s := digitNeural(t, 0, true)
	s.send(proto.Request{Type: proto.Pause, On: true})
	typeDigitThenZhuyin(t, s, "3")
	s.send(proto.Request{Type: proto.Pause})
	commitBare(s, "ㄏㄨㄟㄧ")
	if strings.HasSuffix(scoreTrace(s), "D") {
		t.Fatal("暫停中打的數字，恢復後帶了旗標")
	}
}

// 評分器沒宣告 DigitContext（手機、沒有前文的套件）：請求與以前相同。
func TestDigitNeedsScorerDeclaration(t *testing.T) {
	s := digitNeural(t, ipcNoDigitContext, true)
	typeDigitThenZhuyin(t, s, "3")
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "會議" || lastDigit(s) {
		t.Fatalf("%q %+v", got, scoreTrace(s))
	}
}

// 只用在組字的第一段：標點後面那一段的前文是前一段的字，不帶旗標。
func TestDigitOnlyForTheFirstSegment(t *testing.T) {
	s := digitNeural(t, 0, true)
	typeDigitThenZhuyin(t, s, "3")
	s.bare("ㄏㄨㄟㄧ")
	s.key("!") // 大千的 , 是注音
	before := len(scoreTrace(s))
	commitBare(s, "ㄏㄨㄟㄧ")
	// 前一段也可能被重新評分。最後一筆才是標點後面的那一段。
	if got := scoreTrace(s)[before:]; !strings.HasSuffix(got, "C") {
		t.Fatalf("後一段應有文字前文，不能帶數字旗標：%q", got)
	}
}

// Windows TSF 讀游標前一個字（DigitBefore 請求欄位）：讀到數字就記，讀到不是數字就清；組字中送來的不看。
func TestShellReportedDigitBefore(t *testing.T) {
	yes, no := true, false
	first := []rune("ㄏㄨㄟㄧ")
	for _, c := range []struct {
		name    string
		prepare func(*sessionBox)
		reports []*bool // 依序跟著前幾個鍵送的 digit_before
		want    bool
	}{
		{"讀到數字", nil, []*bool{&yes}, true},
		{"讀到不是數字蓋掉核心記的", func(s *sessionBox) { s.key(proto.KeypadPrefix + "7") }, []*bool{&no}, false},
		{"沒讀照核心記的", func(s *sessionBox) { s.key(proto.KeypadPrefix + "7") }, []*bool{nil}, true},
		{"組字中送來的不看", nil, []*bool{nil, &yes}, false},
	} {
		s := digitNeural(t, 0, true)
		if c.prepare != nil {
			c.prepare(s)
		}
		for i, r := range c.reports {
			s.send(proto.Request{Type: proto.Key, Key: bareKeys(string(first[i])), DigitBefore: r})
		}
		commitBare(s, string(first[len(c.reports):]))
		if got := lastDigit(s); got != c.want {
			t.Fatalf("%s：DigitBefore %v", c.name, got)
		}
	}
}

// 旗標不進快照（外殼的 trace 錄快照與請求）。
func TestDigitIsNotInTheSnapshot(t *testing.T) {
	a, b := digitNeural(t, 0, true), digitNeural(t, 0, true)
	typeDigitThenZhuyin(t, a, "3")
	toggle(b)
	b.key("a")
	toggle(b)
	sa, sb := a.bare("ㄏㄨ"), b.bare("ㄏㄨ")
	sa.Revision, sb.Revision = 0, 0
	if snapJSON(sa) != snapJSON(sb) {
		t.Fatalf("快照不同：\n%s\n%s", snapJSON(sa), snapJSON(sb))
	}
}
