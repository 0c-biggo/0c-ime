//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// weakPrefixSession 取 dev.63 資料包的實際數值（#107 同型）：ㄈㄚˋ 有自己的字「法」，「髮」讀 ㄈㄚˋ 只在
// 「髮型」裡；「突」只在「突然」讀 ㄊㄨ，比 ㄊㄨ 自己的字「禿」常見得多。評分器只看文字，偏好 favor 指定的字
// 用來驗證詞內字的高分不能覆蓋精確可達的獨立字。
func weakPrefixSession(t *testing.T, favor string) *sessionBox {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"這個", "ㄓㄜˋ ㄍㄜ˙", 2e-3}, {"法", "ㄈㄚˋ", 1.46e-4}, {"發", "ㄈㄚˋ", 2e-5}, {"髮型", "ㄈㄚˋ ㄒㄧㄥˊ", 8.52e-6},
		{"型", "ㄒㄧㄥˊ", 5e-5}, {"好", "ㄏㄠˇ", 1e-3}, {"禿", "ㄊㄨ", 4.29e-6}, {"突然", "ㄊㄨ ㄖㄢˊ", 1.4e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}

	// 短句的模型權重上限是 0.5，分差換算為原來的 14×2。
	return modelBox(t, func() (*lexicon.Mem, *lm.Mem) { return lex, sys }, 0, rankModel{AllowPartial: true, Bonus: map[string]float64{favor: 56}})
}

// 句尾單獨的 ㄈㄚˋ：評分器不能把讀音正確的「法」換成只是「髮型」開頭的「髮」；打完整個詞時照常成詞。
func TestNeuralKeepsCompleteCharOverWeakPrefix(t *testing.T) {
	s := weakPrefixSession(t, "髮")
	s.reading("ㄓㄜˋ")
	s.reading("ㄍㄜ˙")
	if got := s.reading("ㄈㄚˋ").Text(); got != "這個法" {
		t.Fatalf("這個 ㄈㄚˋ → %q，應為 這個法", got)
	}
	if !slices.Contains(lastRank(s).texts, "這個髮") {
		t.Fatal("模型未收到前綴候選")
	}
	if got := s.reading("ㄒㄧㄥˊ").Text(); got != "這個髮型" {
		t.Fatalf("接著打 ㄒㄧㄥˊ → %q，應為 這個髮型", got)
	}
}

// 前綴證據夠強、統計首選本身就是這種前綴時（突然的「突」），不受限制。
func TestStrongPrefixStillShown(t *testing.T) {
	s := weakPrefixSession(t, "突")
	s.reading("ㄏㄠˇ")
	if got := s.reading("ㄊㄨ").Text(); got != "好突" {
		t.Fatalf("好 ㄊㄨ → %q，應為 好突", got)
	}
}

func TestSelectPreservesUnselectedPrefix(t *testing.T) {
	for _, neural := range []bool{false, true} {
		t.Run(map[bool]string{false: "statistical", true: "neural"}[neural], func(t *testing.T) {
			words := func() (*lexicon.Mem, *lm.Mem) {
				lex, sys := sessiontest.FuzzyLexicon(fzWord{"必", "ㄅㄧˋ", .1}, fzWord{"壁", "ㄅㄧˋ", .002}, fzWord{"檢", "ㄐㄧㄢˇ", .1}, fzWord{"剪", "ㄐㄧㄢˇ", .05})
				sys.SetBi("必", "檢", 1)
				sys.SetBi("壁", "剪", .1)
				sys.SetBi("必", "剪", 1e-10)
				if neural {
					sys.SetUni("壁", .2)
					sys.SetBi("必", "檢", 1e-8)
				}
				return lex, sys
			}
			s := modelBox(t, words, 0, rankModel{NoScorer: !neural, Bonus: map[string]float64{"必檢": 1000}})
			if got := s.reading("ㄅㄧˋ ㄐㄧㄢˇ").Text(); got != "必檢" {
				t.Fatalf("fixture: %s", got)
			}
			pickAt(t, s, 1, "剪")
			if got := s.last.Text(); got != "必剪" {
				t.Fatalf("selecting 剪 changed the prefix: %s", got)
			}
			if strings.Contains(fzStyled(s.last, proto.StyleLocked), "必") {
				t.Fatal("unselected prefix must not become a manual choice")
			}
			for _, r := range []proto.Request{{Type: proto.Cursor, To: 0}, {Type: proto.Cursor, To: 2}, {Type: proto.Candidates, Length: 1}, {Type: proto.Close}} {
				if got := s.send(r).Text(); got != "必剪" {
					t.Fatalf("navigation changed selection: %s", got)
				}
			}
			if got := s.key(proto.KeyEnter).Commit; got != "必剪" {
				t.Fatalf("commit changed selection: %s", got)
			}
		})
	}
}

// 神經選字開著時，換括號不重選中間已顯示的字（同 #303 的 keepLiteralEdit），兩半都換成新的。
func TestSymbolPairKeepsShownText(t *testing.T) {
	for _, pick := range []string{"【", "】"} {
		s := modelBox(t, sessiontest.Basic, 0, rankModel{BeforeCursor: true, Bonus: map[string]float64{"井": 1000}})
		s.key("(")
		s.reading("ㄈㄥ ㄐㄧㄥˇ")
		if before := s.key(")").Text(); before != "（風井）" {
			t.Fatalf("前提：%q", before)
		}
		calls := len(rankPackets(s))
		if pick == "【" {
			s.key(proto.KeyHome)
			s.key(proto.KeyRight)
		}
		s.key(proto.KeyDown)
		const want = "【風井】"
		if snap := pickText(t, s, pick); snap.Text() != want {
			t.Fatalf("選 %s 得 %q，要 %q", pick, snap.Text(), want)
		}
		if got := s.key(proto.KeyEnter).Commit; got != want {
			t.Fatalf("選 %s 送出 %q，要 %q", pick, got, want)
		}
		if len(rankPackets(s)) != calls {
			t.Fatalf("選 %s 不應重新評分中間的字", pick)
		}
	}
}

// 神經選字：評分器的前文照舊是畫面上的「15 」，N-best 首選與畫面一致，所以單音節段仍會送去評分。
func TestNeuralSeesNumberSegment(t *testing.T) {
	s := modelBox(t, sessiontest.NumberContext, ipcMixedInput, rankModel{TextMode: true, TextWeight: 2})
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	if snap := s.typeKeys("15 jo4"); snap.Text() != "15 位" {
		t.Fatalf("顯示 %q", snap.Text())
	}
	r := lastRank(s)
	if !strings.HasSuffix(r.context, "15 ") || r.texts[0] != "位" || len(r.bases) != 0 {
		t.Fatalf("前文 %q、候選 %q、基底 %q", r.context, r.texts, r.bases)
	}
}

func TestTonelessNeuralSkipsUntonedSegmentsAndKeepsTonedOnes(t *testing.T) {
	s := modelBox(t, sessiontest.Toneless, ipcToneOptional, rankModel{TonedOnly: true, Bonus: map[string]float64{"會意": 1000}})
	if snap := s.bare("ㄏㄨㄟˋㄧˋ"); snap.Text() != "會意" {
		t.Fatalf("打了聲調的段落照樣評分：%q", snap.Text())
	}
	s.key("<")
	s.bare("ㄋㄧㄏㄠ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "會意，你好" {
		t.Fatalf("Enter 完成最後一個音節後，前面神經選的字留著：%q", snap.Commit)
	}
	for _, r := range rankPackets(s) {
		if slices.Contains(r.tones, 0) || !slices.Equal(r.bases, []string{"ㄏㄨㄟ", "ㄧ"}) {
			t.Fatalf("沒打聲調的讀音不送評分器：%q %v", r.bases, r.tones)
		}
	}
}

// 九宮格的讀音先驗只看系統詞頻。個人資料改變選字時，新開欄位的拼法順序仍應相同。
func TestSyllablePriorIgnoresLearning(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Toneless()
		lex.Add(lexicon.Entry{Surface: "迷", Reading: zhuyin.ParseReading("ㄇㄧˊ"), PRW: 1})
		sys.SetUni("迷", 3e-4) // 系統比「泥」的 2e-4 略高。
		return lex, sys
	}
	spellings := func(user, want string) []string {
		t.Helper()
		s := mixedDataBox(t, sessionData(t, words), 0, false, user)
		press(s, 7, 2)
		got := s.send(proto.Request{Type: proto.Symbol, Symbol: "ˊ"})
		if got.Text() != want || got.NineReadings == nil || len(got.NineReadings.Readings) < 2 {
			t.Fatalf("測試前提：應顯示 %q、至少兩種拼法，實得 %q %+v", want, got.Text(), got.NineReadings)
		}
		return got.NineReadings.Readings
	}
	before := spellings("", "迷")
	after := spellings(`{"Format":6,"Uni":{"泥":1000},"Total":1000}`, "泥")
	if !slices.Equal(before, after) {
		t.Fatalf("個人學習影響拼法順序 %q → %q", before, after)
	}
}
