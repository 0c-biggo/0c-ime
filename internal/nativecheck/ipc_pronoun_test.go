//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 系統語言模型在「ㄊㄚ ㄉㄜ˙ ㄋㄢˊ ㄆㄥˊ ㄧㄡˇ」偏好「她」：前後文推得出女性，但不能因此自動切換。
func pronounWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"他", "ㄊㄚ", 1e-2}, {"她", "ㄊㄚ", 4e-3}, {"的", "ㄉㄜ˙", 3e-2},
		{"他們", "ㄊㄚ ㄇㄣ˙", 2e-3}, {"她們", "ㄊㄚ ㄇㄣ˙", 5e-4},
		{"男朋友", "ㄋㄢˊ ㄆㄥˊ ㄧㄡˇ", 1e-4}, {"女朋友", "ㄋㄩˇ ㄆㄥˊ ㄧㄡˇ", 1e-4},
		{"吉他", "ㄐㄧˊ ㄊㄚ", 1e-4}, {"很", "ㄏㄣˇ", 5e-3}, {"好", "ㄏㄠˇ", 5e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	sys.SetBi("她", "的", 0.5)
	sys.SetBi("的", "男朋友", 0.2)
	sys.SetUni(lm.BOS, 1e-8)
	sys.SetBi(lm.BOS, "她們", 0.5)
	return lex, sys
}

func pickPronoun(t *testing.T, s *sessionBox, word string) {
	t.Helper()
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	s.send(proto.Request{Type: proto.Candidates, Length: 1})
	pickText(t, s, word)
}

const boyfriend = "ㄊㄚ ㄉㄜ˙ ㄋㄢˊ ㄆㄥˊ ㄧㄡˇ"
const girlfriend = "ㄊㄚ ㄉㄜ˙ ㄋㄩˇ ㄆㄥˊ ㄧㄡˇ"

func TestPronounDefaultsToNeutralDespiteContext(t *testing.T) {
	s := openBox(t, pronounWords, 0)
	snap := s.reading(boyfriend)
	// 用相同詞庫直接解碼，確認語境確實偏好「她」。
	raw := decodeLines(t, []string{"--data", s.engine.data}, []string{"8\t\t" + standardKeys(boyfriend)[1:]})[1]
	parts := strings.Split(raw, "\t")
	if len(parts) < 2 || !strings.HasSuffix(parts[1], ":她") {
		t.Fatalf("系統語境應偏好她 %s", raw)
	}
	if snap.Text() != "他的男朋友" {
		t.Fatalf("沒有使用者習慣時應預設中性字：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap = s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil || len(snap.Candidates.Items) < 2 || snap.Candidates.Items[0].Text != "他" || snap.Candidates.Items[1].Text != "她" {
		t.Fatalf("候選應中性字在前、變體緊接在後：%+v", snap.Candidates)
	}
	s.send(proto.Request{Type: proto.Key, Key: proto.KeyEscape})
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "他的男朋友" {
		t.Fatalf("提交：%q", got)
	}
	s = openBox(t, pronounWords, 0)
	if snap = s.reading("ㄊㄚ ㄇㄣ˙"); snap.Text() != "他們" {
		t.Fatalf("多字詞也預設中性：%q", snap.Text())
	}
}

// 使用者在同一個詞旁反覆把「他」訂正為「她」才成為預設；只對有這個詞的語境生效。
func TestPronounHabitFollowsRepeatedCorrections(t *testing.T) {
	s := openBox(t, pronounWords, 0)
	for round := 1; round <= 2; round++ {
		if snap := s.reading(boyfriend); snap.Text() != "他的男朋友" {
			t.Fatalf("第 %d 次訂正前仍應是中性字：%q", round, snap.Text())
		}
		pickPronoun(t, s, "她")
		if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "她的男朋友" {
			t.Fatalf("手選後提交：%q", got)
		}
	}
	if snap := s.reading(boyfriend); snap.Text() != "她的男朋友" {
		t.Fatalf("訂正兩次後應以使用者習慣為預設：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Commit})
	if snap := s.reading(girlfriend); snap.Text() != "他的女朋友" {
		t.Fatalf("習慣只在「男朋友」旁生效，不能擴及「ㄊㄚ ㄉㄜ˙」：%q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Commit})

	// 在同一個詞旁改回中性字一次，就不再自動用變體。
	s.reading(boyfriend)
	pickPronoun(t, s, "他")
	s.send(proto.Request{Type: proto.Commit})
	if snap := s.reading(boyfriend); snap.Text() != "他的男朋友" {
		t.Fatalf("改回中性字後應停止自動用變體：%q", snap.Text())
	}
}

func TestPronounForgetClearsHabit(t *testing.T) {
	s := openBox(t, pronounWords, 0)
	for range 2 {
		s.reading(boyfriend)
		pickPronoun(t, s, "她")
		s.send(proto.Request{Type: proto.Commit})
	}
	s.send(proto.Request{Type: proto.Forget, Word: "她"})
	if snap := s.reading(boyfriend); snap.Text() != "他的男朋友" {
		t.Fatalf("撤銷「她」後應回到中性字：%q", snap.Text())
	}
}

// 評分器偏好「她」。測接受提示時只保留「他」，用同音的「狠／很」產生可接受的次選。
func pronounRanking(t *testing.T, hint bool) (*learningProbe, int) {
	t.Helper()
	lex, sys := pronounWords()
	var entries []lexicon.Entry
	lex.All(func(e lexicon.Entry) {
		if !hint || e.Surface != "她" {
			entries = append(entries, e)
		}
	})
	if hint {
		entries = append(entries, lexicon.Entry{Surface: "狠", Reading: zhuyin.ParseReading("ㄏㄣˇ"), PRW: 1})
		sys.SetUni("狠", 0.01)
	}
	p := learningPack(t, entries, sys)
	p.add("s\t0\t40960") // 8192 開啟重排，32768 開啟次選提示。
	var last int
	for _, k := range standardKeys("ㄊㄚ ㄏㄣˇ ㄏㄠˇ")[1:] {
		last = p.key(string(k))
	}
	return p, last
}

func TestPronounNeuralNeitherSwitchesNorSuggests(t *testing.T) {
	p, last := pronounRanking(t, false)
	scored := p.add("scored_variant\t\t")
	commit := p.key("Enter")
	p.run()
	p.want(scored, "1")
	p.preedit(last, "他很好")
	if suggestion := strings.Split(p.replies[last], "\t")[3]; strings.Contains(suggestion, "她") {
		t.Fatalf("神經選字不該建議切換代名詞 %q", suggestion)
	}
	p.committed(commit, "他很好")
}

func TestPronounAcceptedHintIsNotExplicit(t *testing.T) {
	p, last := pronounRanking(t, true)
	accepted := p.key("Tab")
	commit := p.key("Enter")
	saved := p.snapshot()
	p.run()
	p.preedit(last, "他狠好")
	if got := strings.Split(p.replies[last], "\t")[3]; got != "他狠好 → 他很好" {
		t.Fatalf("應提示改用「很」 %q", got)
	}
	p.preedit(accepted, "他很好")
	p.committed(commit, "他很好")
	all := tableOf(p.pronounRecord(saved, "他"), "All")
	if all["ManualNeutral"] != 0.0 || all["Neutral"] != 0.25 {
		t.Fatalf("接受提示應只算被動用法 %v", all)
	}
}
