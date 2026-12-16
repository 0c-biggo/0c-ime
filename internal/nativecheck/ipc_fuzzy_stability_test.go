//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 後續詞的上下文很偏向近音，也不應把已完整顯示的原音詞改成另一個讀音。
// 以「影片」的機率控制會顯示單字或整詞，設為零則不加入這個詞條。
func videoSession(t *testing.T, cfg fuzzy.Config, prob float64, extra ...fzWord) *sessionBox {
	t.Helper()
	if prob > 0 {
		extra = append(extra, fzWord{"影片", "ㄧㄥˇ ㄆㄧㄢˋ", prob})
	}
	lex, sys := sessiontest.FuzzyLexicon(append(extra,
		fzWord{"影", "ㄧㄥˇ", .01}, fzWord{"飲", "ㄧㄣˇ", .001},
		fzWord{"片", "ㄆㄧㄢˋ", .01}, fzWord{"飲片", "ㄧㄣˇ ㄆㄧㄢˋ", .001}, fzWord{"都", "ㄉㄨ", 1e-8},
	)...)
	sys.SetBi("飲片", "都", 1)
	return fuzzyBox(t, cfg, lex, sys)
}

func exactVideoSession(t *testing.T) *sessionBox {
	t.Helper()
	return videoSession(t, autoConfig(fuzzy.EnEng), .01)
}

func TestFuzzyAutoKeepsCompletedExactWordWhileTypingSuffix(t *testing.T) {
	s := exactVideoSession(t)
	var snap proto.Snapshot
	for _, k := range "u/3qu04" {
		snap = s.key(string(k))
	}
	if snap.Text() != "影片" || fzStyled(snap, proto.StyleCorrected) != "" {
		t.Fatalf("前提：正確影／片須顯示原音影片：%+v", snap)
	}
	for _, k := range "2j " {
		snap = s.key(string(k))
		if !strings.HasPrefix(snap.Text(), "影片") {
			t.Fatalf("續打 %q 不得把先前影片換成異音：%+v", k, snap)
		}
	}
	if snap.Text() != "影片都" || s.key(proto.KeyEnter).Commit != "影片都" {
		t.Fatalf("續打及提交須保留影片：%+v", snap)
	}
}

func TestFuzzyAutoKeepsAnExactWordDisplayedAsSeparateCharacters(t *testing.T) {
	s := videoSession(t, autoConfig(fuzzy.EnEng), 1e-7)
	if snap := fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ"); snap.Text() != "影片" || len(snap.Preedit) != 2 {
		t.Fatalf("前提：影片以兩個單字解出：%+v", snap)
	}
	if snap := s.reading("ㄉㄨ"); snap.Text() != "影片都" {
		t.Fatalf("詞的保護不應取決於斷詞：%+v", snap)
	}
}

func TestFuzzyAutoKeepsAnExactWordAlsoShownAsALongerPrefix(t *testing.T) {
	s := videoSession(t, autoConfig(fuzzy.EnEng), .01, fzWord{"影片大全", "ㄧㄥˇ ㄆㄧㄢˋ ㄉㄚˋ ㄑㄩㄢˊ", .5})
	if snap := fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ"); snap.Text() != "影片" || len(snap.Preedit) != 1 || fzStyled(snap, proto.StylePartial) != "影片" {
		t.Fatalf("前提：長詞前綴顯示影片，影片也有完整原音詞條：%+v", snap)
	}
	if snap := s.reading("ㄉㄨ"); snap.Text() != "影片都" {
		t.Fatalf("已有完整原音詞條的顯示仍須保護：%+v", snap)
	}
}

func TestFuzzyAutoStillCorrectsAnIncompletePrefixWithoutExactWord(t *testing.T) {
	s := videoSession(t, autoConfig(fuzzy.EnEng), 0, fzWord{"影片大全", "ㄧㄥˇ ㄆㄧㄢˋ ㄉㄚˋ ㄑㄩㄢˊ", .5})
	if snap := fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ"); snap.Text() != "影片" || fzStyled(snap, proto.StylePartial) != "影片" {
		t.Fatalf("前提：只有長詞前綴，沒有完整影片詞條：%+v", snap)
	}
	if snap := s.reading("ㄉㄨ"); snap.Text() != "飲片都" || fzStyled(snap, proto.StyleCorrected) == "" {
		t.Fatalf("尚未成詞的前綴仍依原有門檻修正：%+v", snap)
	}
}

func TestFuzzyAutoExactWordDoesNotBlockNearCandidateSelection(t *testing.T) {
	s := exactVideoSession(t)
	fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ ㄉㄨ")
	fzSelect(t, s, 0, 2, "飲片")
	if got := s.key(proto.KeyEnter).Commit; got != "飲片都" {
		t.Fatalf("仍可明確手選近音：%q", got)
	}
	for reading := range fzLearning(t, s).Readings {
		if strings.Contains(reading, "飲") {
			t.Fatalf("跨音手選仍不得學成原音：%q", reading)
		}
	}
}

func TestFuzzyAutoExactWordDoesNotLockItsCharacters(t *testing.T) {
	s := fuzzySession(t, autoConfig(fuzzy.EnEng),
		fzWord{"小", "ㄒㄧㄠˇ", .01}, fzWord{"龍", "ㄌㄨㄥˊ", .01}, fzWord{"小龍", "ㄒㄧㄠˇ ㄌㄨㄥˊ", .6},
		fzWord{"小籠包", "ㄒㄧㄠˇ ㄌㄨㄥˊ ㄅㄠ", .1}, fzWord{"包", "ㄅㄠ", .01},
	)
	if snap := fzType(s, "ㄒㄧㄠˇ ㄌㄨㄥˊ"); snap.Text() != "小龍" {
		t.Fatal(snap)
	}
	if snap := s.reading("ㄅㄠ"); snap.Text() != "小籠包" {
		t.Fatalf("同音仍應組成更長的詞：%+v", snap)
	}
}

func TestFuzzyAutoKeepsExactWordAfterLiteral(t *testing.T) {
	s := exactVideoSession(t)
	fzType(s, "ㄨㄛˇ")
	fzLiteral(s, "1")
	if snap := fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ ㄉㄨ"); snap.Text() != "我1影片都" {
		t.Fatalf("非零起點的分段也須保護原音詞：%+v", snap)
	}
}

func TestFuzzyAutoKeepsExactWordWithRequiredSuffixCorrection(t *testing.T) {
	s := videoSession(t, autoConfig(fuzzy.EnEng, fuzzy.SSh), .01, fzWord{"送", "ㄙㄨㄥˋ", 1e-3})
	if snap := fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ ㄕㄨㄥˋ ㄒㄧㄣˋ"); snap.Text() != "影片送信" {
		t.Fatalf("新音節必須換音時也須保留前面的原音：%+v", snap)
	}
}

func TestFuzzyAutoExactWordDoesNotBlockRetypingItsReading(t *testing.T) {
	s := exactVideoSession(t)
	fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	s.key(proto.KeyDelete)
	for _, k := range "up3" {
		s.key(string(k))
	}
	s.send(proto.Request{Type: proto.Cursor, To: 2})
	if snap := s.reading("ㄉㄨ"); snap.Text() != "飲片都" {
		t.Fatalf("真的改打讀音後應沿新讀音解碼：%+v", snap)
	}
}

func TestFuzzyAutoExactWordDoesNotBlockNewSuffixCorrection(t *testing.T) {
	s := videoSession(t, autoConfig(fuzzy.EnEng, fuzzy.CCh), .01, fzWord{"次", "ㄘ", 1e-6})
	if snap := fzType(s, "ㄧㄥˇ ㄆㄧㄢˋ ㄘ ㄈㄢˋ"); snap.Text() != "影片吃飯" {
		t.Fatalf("新尾端仍可自動修正，先前影片不換音：%+v", snap)
	}
	if changes := fzStyled(s.last, proto.StyleCorrected); changes != "吃飯" {
		t.Fatalf("只修正新輸入的尾端：%v", changes)
	}
}
