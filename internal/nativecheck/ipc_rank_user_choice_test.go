//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// C 固定保護「什麼」。前幾例用同音的「拾麼」當測試詞，隔離手選規則。
// 測試過渡對照表本身時則沿用「什麼」。模型分差按無前文的短句權重上限 0.5 換算。
func shemeBox(t *testing.T, keep bool) *sessionBox {
	t.Helper()
	return modelBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			p    float64
		}{
			{"什", "ㄕㄜˊ", 1e-5}, {"甚", "ㄕㄜˊ", 1e-4}, {"麼", "ㄇㄜ˙", 1e-5},
			{"什麼", "ㄕㄜˊ ㄇㄜ˙", 1e-3}, {"甚麼", "ㄕㄜˊ ㄇㄜ˙", 5e-5},
			{"蛇", "ㄕㄜˊ", 1e-5}, {"蛇麼", "ㄕㄜˊ ㄇㄜ˙", 1e-8},
			{"為", "ㄨㄟˋ", 1e-3}, {"為什麼", "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", 2e-4}, {"為甚麼", "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", 1e-5},
			{"時候", "ㄕˊ ㄏㄡˋ", 1e-3}, {"時", "ㄕˊ", 1e-4}, {"候", "ㄏㄡˋ", 1e-5}, {"是", "ㄕˋ", 1e-2},
		} {
			if !keep {
				e.w = strings.ReplaceAll(e.w, "什", "拾")
			}
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		return lex, sys
	}, 0, rankModel{HintGap: 100, Bonus: map[string]float64{"甚": 52, "蛇": 48},
		TextMode: keep, TextWeight: 2, AllowPartial: keep})
}

func shown(s *sessionBox, reading string) proto.Snapshot {
	s.send(proto.Request{Type: proto.Cancel})
	return s.reading(reading)
}

// #96：選過「拾麼」之後，神經評分不能再把它換回「甚麼」，也不再提示換回去；
// 同一個詞在其他前後文也照使用者的寫法。
func TestNeuralKeepsWordUserChoseForReading(t *testing.T) {
	s := shemeBox(t, false)
	if got := shown(s, "ㄕㄜˊ ㄇㄜ˙").Text(); got != "甚麼" {
		t.Fatalf("測試前提：評分器應把首選換成「甚麼」，實得 %q", got)
	}
	pickAt(t, s, 0, "拾麼")
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "拾麼" {
		t.Fatalf("commit %q", got)
	}
	for _, c := range []struct{ reading, want string }{
		{"ㄕㄜˊ ㄇㄜ˙", "拾麼"},
		{"ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", "為拾麼"},
		{"ㄕㄜˊ ㄇㄜ˙ ㄕˊ ㄏㄡˋ", "拾麼時候"},
		{"ㄕˋ ㄕㄜˊ ㄇㄜ˙", "是拾麼"},
	} {
		snap := shown(s, c.reading)
		if snap.Text() != c.want {
			t.Errorf("%s 顯示 %q，want %q", c.reading, snap.Text(), c.want)
		}
		if strings.Contains(snap.Suggestion, "甚") {
			t.Errorf("%s 不應提示換回使用者改掉的寫法：%q", c.reading, snap.Suggestion)
		}
	}
}

// 在「為甚麼」裡選「拾麼」，統計路徑會把它包進「為拾麼」一個詞；手選仍要被學到（#96）。
// 只選「拾」也一樣。
func TestSelectionInsideLongerWordIsLearned(t *testing.T) {
	for _, c := range []struct {
		name, reading string
		at            int
		word, want    string
	}{
		{"word-inside-phrase", "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", 1, "拾麼", "為拾麼"},
		{"char-inside-word", "ㄕㄜˊ ㄇㄜ˙", 0, "拾", "拾麼"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := shemeBox(t, false)
			shown(s, c.reading)
			pickAt(t, s, c.at, c.word)
			s.send(proto.Request{Type: proto.Cursor, To: 1 << 30})
			if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != c.want {
				t.Fatalf("commit %q want %q", got, c.want)
			}
			corrections := fzLearning(t, s).Corrections
			if len(corrections) != 1 {
				t.Fatalf("被包住的手選沒有留下更正：%+v", corrections)
			}
			if got := shown(s, c.reading).Text(); got != c.want {
				t.Fatalf("同語境再打顯示 %q，want %q", got, c.want)
			}
		})
	}
	// 整詞手選記下個人讀音：換個前後文也照使用者的寫法。
	s := shemeBox(t, false)
	shown(s, "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙")
	pickAt(t, s, 1, "拾麼")
	s.send(proto.Request{Type: proto.Commit})
	if got := shown(s, "ㄕㄜˊ ㄇㄜ˙ ㄕˊ ㄏㄡˋ").Text(); got != "拾麼時候" {
		t.Fatalf("其他語境顯示 %q", got)
	}
}

// 兩種寫法都親手選過，就不是固定的寫法偏好：沒有更正的語境交回評分器。
func TestNeuralFreeWhenUserChoseBothSpellings(t *testing.T) {
	s := shemeBox(t, false)
	shown(s, "ㄕㄜˊ ㄇㄜ˙")
	pickAt(t, s, 0, "拾麼")
	s.send(proto.Request{Type: proto.Commit})
	shown(s, "ㄕㄜˊ ㄇㄜ˙ ㄕˊ ㄏㄡˋ")
	pickAt(t, s, 0, "甚麼")
	s.send(proto.Request{Type: proto.Commit})
	if got := shown(s, "ㄕˋ ㄕㄜˊ ㄇㄜ˙").Text(); got != "是甚麼" {
		t.Fatalf("兩種都選過的新語境顯示 %q，want 評分器的「是甚麼」", got)
	}
	if got := shown(s, "ㄕㄜˊ ㄇㄜ˙").Text(); got != "拾麼" {
		t.Fatalf("有更正的語境顯示 %q，want 「拾麼」", got)
	}
}

// 單字的同音字隨語境而定：有語境更正的位置不被評分器換回，其他語境照常由評分器決定。
func TestNeuralKeepsScopedSingleCharacterCorrection(t *testing.T) {
	s := modelBox(t, sessiontest.Basic, 0, rankModel{Bonus: map[string]float64{"井": 1000}})
	s.reading("ㄨㄛˇ")
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "我井" {
		t.Fatalf("測試前提：評分器偏好「井」，實得 %q", got)
	}
	pickAt(t, s, 1, "景")
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "我景" {
		t.Fatalf("commit %q", got)
	}
	s.reading("ㄨㄛˇ")
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "我景" {
		t.Fatalf("同語境再打顯示 %q，want 「我景」", got)
	}
	s.send(proto.Request{Type: proto.Cancel})
	s.reading("ㄒㄧㄤˇ")
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "想井" {
		t.Fatalf("其他語境顯示 %q，單字更正不該外推", got)
	}
}

// #96 過渡：沒有個人資料時，神經也不得把「什麼」改寫成「甚麼」；單字與其他詞不受影響，
// 使用者選過「甚麼」之後交回既有規則。
func TestNeuralKeepsCommonSpellingWithoutHistory(t *testing.T) {
	s := shemeBox(t, true)
	for _, c := range []struct{ reading, want string }{
		{"ㄕㄜˊ ㄇㄜ˙", "什麼"},
		{"ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙", "為什麼"},
		{"ㄕˋ ㄕㄜˊ ㄇㄜ˙", "是什麼"},
	} {
		if got := shown(s, c.reading).Text(); got != c.want {
			t.Fatalf("%s 顯示 %q，want %q", c.reading, got, c.want)
		}
	}
	// C 也會列出「什麼」的前綴「什」。單音節須有已確認的前文才會送文字評分。
	s.send(proto.Request{Type: proto.Cancel})
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	confirmedRank(t, s, "ㄕˋ")
	before := len(rankPackets(s))
	if got := s.reading("ㄕㄜˊ").Text(); got != "甚" || len(rankPackets(s)) == before {
		t.Fatalf("單字不在對照表內，評分器照常決定：%q", got)
	}
	shown(s, "ㄕㄜˊ ㄇㄜ˙")
	pickAt(t, s, 0, "甚麼")
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "甚麼" {
		t.Fatalf("commit %q", got)
	}
	if got := shown(s, "ㄕㄜˊ ㄇㄜ˙").Text(); got != "甚麼" {
		t.Fatalf("使用者選過「甚麼」後不再限制：%q", got)
	}
}

// #101：其他欄位在不同語境手選同音詞後，早先段落的評分可沿用，
// 但下次編輯時仍須套用新學到的寫法，不能快取先前的否決結果。
func TestRerankCacheFollowsPersonalDataChanges(t *testing.T) {
	s := shemeBox(t, false)
	s.reading("ㄕㄜˊ ㄇㄜ˙")
	if got := s.key("<").Text(); got != "甚麼，" {
		t.Fatalf("測試前提：評分器應把首選換成「甚麼」，實得 %q", got)
	}
	other := &sessionBox{engine: s.engine, id: s.engine.open(proto.ModeZhuyin)}
	other.reading("ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙")
	pickAt(t, other, 1, "拾麼")
	if got := other.send(proto.Request{Type: proto.Commit}).Commit; got != "為拾麼" {
		t.Fatalf("另一欄位提交 %q", got)
	}
	before := len(rankPackets(s))
	if got := s.reading("ㄕˋ").Text(); got != "拾麼，是" {
		t.Fatalf("個人資料改變後前一段應改回使用者選過的「拾麼」，實得 %q", got)
	}
	if len(rankPackets(s)) != before {
		t.Fatal("同一段已評分過的候選不應重送模型")
	}
}
