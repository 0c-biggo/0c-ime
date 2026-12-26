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

func TestNeuralFailuresKeepEngineAndLiterals(t *testing.T) {
	for _, kind := range []string{"error", "nan", "count"} {
		t.Run(kind, func(t *testing.T) {
			s := modelBox(t, sessiontest.Basic, 0, rankModel{Failure: kind, Bonus: map[string]float64{"井": 1000}})
			s.reading("ㄨㄛˇ")
			got := s.reading("ㄐㄧㄥˇ")
			if got.Text() != "我景" || len(rankPackets(s)) == 0 {
				t.Fatalf("fallback %q", got.Text())
			}
		})
	}
	s := modelBox(t, sessiontest.Basic, 0, rankModel{Bonus: map[string]float64{"井": 1000}})
	s.reading("ㄨㄛˇ")
	s.key("@")
	got := s.reading("ㄐㄧㄥˇ")
	if got.Text() != "我@景" || len(rankPackets(s)) != 0 {
		t.Fatalf("mixed text inference %+v calls=%d", got, len(rankPackets(s)))
	}
}

func rankContext(t *testing.T, m rankModel) *sessionBox {
	t.Helper()
	s := modelBox(t, sessiontest.Basic, 0, m)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}

func confirmedRank(t *testing.T, s *sessionBox, reading string) string {
	t.Helper()
	s.reading(reading)
	c := s.key(proto.KeyEnter)
	if c.Commit == "" || c.ContextID == 0 {
		t.Fatalf("沒有前文確認碼 %+v", c)
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: c.ContextID})
	return c.Commit
}

func TestNeuralContextRequiresConfirmationAndStaysPrivate(t *testing.T) {
	s := rankContext(t, rankModel{})
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	first := s.key(proto.KeyEnter)
	if first.Commit == "" || first.ContextID == 0 {
		t.Fatalf("沒有前文確認碼 %+v", first)
	}
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	if got := lastRank(s).context; got != "" {
		t.Fatalf("未確認的送出成了前文 %q", got)
	}
	s = rankContext(t, rankModel{})
	want := confirmedRank(t, s, "ㄨㄛˇ ㄐㄧㄥˇ")
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	if got := lastRank(s).context; got != want {
		t.Fatalf("已確認的前文 %q，應為 %q", got, want)
	}
	s.send(proto.Request{Type: proto.Cancel})
	confirmedRank(t, s, "ㄨㄛˇ ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Context, Private: true})
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	if got := lastRank(s).context; got != "" {
		t.Fatalf("私密欄位保留了前文 %q", got)
	}
}

func TestNeuralContextTruncatesAndNeedsDeclaration(t *testing.T) {
	s := rankContext(t, rankModel{})
	var want string
	for range 7 {
		want += confirmedRank(t, s, strings.Repeat("ㄨㄛˇ ", 9)+"ㄒㄧㄤˇ")
	}
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	suffix := []rune(want)
	if len(suffix) <= 64 {
		t.Fatalf("測試前提：前文必須超過 64 字，實得 %q", want)
	}
	if got := lastRank(s).context; got != string(suffix[len(suffix)-64:]) {
		t.Fatalf("前文截斷 %q，原文 %q", got, want)
	}
	s = rankContext(t, rankModel{NoContext: true})
	confirmedRank(t, s, "ㄨㄛˇ")
	s.reading("ㄨㄛˇ ㄐㄧㄥˇ")
	if got := lastRank(s).context; got != "" {
		t.Fatalf("未宣告前文卻收到 %q", got)
	}
}

func TestNeuralRanksSegmentsAroundLiteralsWithCache(t *testing.T) {
	s := modelBox(t, sessiontest.Basic, 0, rankModel{Bonus: map[string]float64{"井": 1000}})
	s.reading("ㄨㄛˇ")
	s.reading("ㄐㄧㄥˇ")
	s.key("<")
	s.reading("ㄨㄛˇ")
	snap := s.reading("ㄐㄧㄥˇ")
	if got := snap.Text(); got != "我井，我井" {
		t.Fatalf("segmented rerank = %q", got)
	}
	if last := lastRank(s).context; last != "我井，" {
		t.Fatalf("segment context = %q, want shown text before the segment", last)
	}
	before := len(rankPackets(s))
	snap = s.key("<") // 新增的字面符號只帶來單音節空段，兩個既有段落都應走快取
	if calls := len(rankPackets(s)); calls != before || snap.Text() != "我井，我井，" {
		t.Fatalf("cached segments rescored: calls %d→%d text=%q", before, calls, snap.Text())
	}
}

func TestNeuralHintShowsCloseSecondAndTabLocksIt(t *testing.T) {
	s := modelBox(t, sessiontest.Basic, 0, rankModel{HintGap: 100})
	s.reading("ㄨㄛˇ")
	snap := s.reading("ㄐㄧㄥˇ")
	if snap.SuggestionEdit == nil || !strings.Contains(snap.Suggestion, " → ") {
		t.Fatalf("missing neural hint: %+v", snap)
	}
	want, shown := snap.SuggestionEdit.Text, snap.Text()
	if want == shown {
		t.Fatalf("hint repeats the shown text %q", shown)
	}
	after := s.key(proto.KeyTab)
	if after.Text() != want || fzStyled(after, proto.StyleLocked) == "" {
		t.Fatalf("Tab did not accept hint: got %q want %q locks=%v", after.Text(), want, after.Preedit)
	}
	if after.Suggestion != "" {
		t.Fatalf("hint remained after acceptance: %q", after.Suggestion)
	}
	if got := s.send(proto.Request{Type: proto.Commit}); got.Commit != want {
		t.Fatalf("commit %q want %q", got.Commit, want)
	}
}

// 模型換了字時，提示列回原句讓使用者選回去；原句落後太多才照舊列分數接近的次佳候選。
func TestNeuralHintOffersOriginalWhenModelBarelyWins(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			p    float64
		}{{"我", "ㄨㄛˇ", 1e-2}, {"議", "ㄧˋ", 1e-3}, {"憶", "ㄧˋ", 5e-4}, {"意", "ㄧˋ", 4e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		return lex, sys
	}
	for _, tc := range []struct {
		name       string
		gap        int
		near, best float64
		hint       string
	}{
		{"original within reach", 2, 6, 7, "我意 → 我議"},
		{"original too far, close second", 2, 7, 9, "我意 → 我憶"},
		{"original too far, nothing close", 2, 0, 20, ""},
		{"hints off", 0, 6, 7, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := modelBox(t, words, 0, rankModel{HintGap: tc.gap, Bonus: map[string]float64{"憶": tc.near, "意": tc.best}})
			s.reading("ㄨㄛˇ")
			snap := s.reading("ㄧˋ")
			if snap.Text() != "我意" || snap.Suggestion != tc.hint {
				t.Fatalf("text %q hint %q, want 我意 and %q", snap.Text(), snap.Suggestion, tc.hint)
			}
			if tc.hint == "" {
				return
			}
			want := snap.SuggestedText()
			if after := s.key(proto.KeyTab); after.Text() != want || fzStyled(after, proto.StyleLocked) != want || after.Suggestion != "" {
				t.Fatalf("after Tab %+v, want %q", after, want)
			}
			if got := s.key(proto.KeyEnter).Commit; got != want {
				t.Fatalf("commit %q, want %q", got, want)
			}
			s.reading("ㄨㄛˇ")
			if got := s.reading("ㄧˋ").Text(); got != want {
				t.Fatalf("typed again %q, want %q", got, want)
			}
		})
	}
	// Enter 照常送出畫面上的字。
	s := modelBox(t, words, 0, rankModel{HintGap: 2, Bonus: map[string]float64{"憶": 6, "意": 7}})
	s.reading("ㄨㄛˇ")
	s.reading("ㄧˋ")
	if got := s.key(proto.KeyEnter).Commit; got != "我意" {
		t.Fatalf("Enter sent %q", got)
	}
}

func TestNeuralHintDisabledAtZeroGap(t *testing.T) {
	s := modelBox(t, sessiontest.Basic, 0, rankModel{})
	s.reading("ㄨㄛˇ")
	if snap := s.reading("ㄐㄧㄥˇ"); snap.Suggestion != "" || snap.SuggestionEdit != nil {
		t.Fatalf("hint shown with gap 0: %+v", snap)
	}
}

func TestNeuralTextModeRanksSingleSyllableFromContext(t *testing.T) {
	m := rankModel{TextMode: true, TextWeight: 2, Bonus: map[string]float64{"井": 100}}
	s := rankContext(t, m)
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "景" || len(rankPackets(s)) != 0 {
		t.Fatalf("無前文卻送出評分 %q", got)
	}
	s.send(proto.Request{Type: proto.Cancel})
	want := confirmedRank(t, s, "ㄨㄛˇ")
	got := s.reading("ㄐㄧㄥˇ").Text()
	r := lastRank(s)
	if got != "井" || len(r.bases) != 0 || r.context != want || r.texts[0] != "景" {
		t.Fatalf("文字評分 %q，基底 %q 前文 %q 候選 %q", got, r.bases, r.context, r.texts)
	}
	m.TextWeight = 0
	s = rankContext(t, m)
	confirmedRank(t, s, "ㄨㄛˇ")
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "景" || len(rankPackets(s)) != 0 {
		t.Fatalf("關閉單音節評分後 %q", got)
	}
}

// 句尾助詞打錯聲調時，「嘛」只在輕聲讀音的候選中；宿主併入輕聲 N-best（扣 NeutralExpand）。
func TestNeuralNeutralExpansionAddsParticleCandidates(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			p    float64
		}{{"好", "ㄏㄠˇ", 1e-2}, {"馬", "ㄇㄚˇ", 1e-3}, {"碼", "ㄇㄚˇ", 5e-4}, {"嗎", "ㄇㄚ˙", 1e-3}, {"嘛", "ㄇㄚ˙", 5e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		return lex, sys
	}
	run := func(neutral, last string, bonus float64) (string, []string) {
		t.Helper()
		s := modelBox(t, words, 0, rankModel{Neutral: neutral, Bonus: map[string]float64{"好嘛": bonus}})
		got := s.reading("ㄏㄠˇ " + last).Text()
		return got, lastRank(s).texts
	}
	if got, texts := run("", "ㄇㄚˇ", 100); got != "好馬" || strings.Contains(strings.Join(texts, ","), "嘛") {
		t.Fatalf("expansion off must keep typed candidates: %q %v", got, texts)
	}
	got, texts := run("ㄇㄚ", "ㄇㄚˇ", 100)
	if got != "好嘛" || texts[0] != "好馬" {
		t.Fatalf("expanded particle = %q candidates=%v", got, texts)
	}
	typed := map[string]bool{"好馬": true, "好碼": true}
	for _, text := range texts {
		if !typed[text] && !strings.HasSuffix(text, "嗎") && !strings.HasSuffix(text, "嘛") {
			t.Fatalf("unexpected candidate %q in %v", text, texts)
		}
	}

	// 「碼」與「嘛」同頻。給「嘛」足以跨過「馬」的 ln 2 分差、但低於輕聲扣分的加分。
	if got, texts := run("ㄇㄚ", "ㄇㄚˇ", 4); got != "好馬" || !slices.Contains(texts, "好嘛") {
		t.Fatalf("輕聲候選沒有扣分：%q %q", got, texts)
	}
	if _, texts := run("ㄇㄚ", "ㄇㄚ˙", 100); strings.Contains(strings.Join(texts, ","), "馬") {
		t.Fatalf("已打輕聲卻擴充：%q", texts)
	}
	if got, texts := run("ㄅㄚ", "ㄇㄚˇ", 100); got != "好馬" || strings.Contains(strings.Join(texts, ","), "嘛") {
		t.Fatalf("字表外的基底仍擴充：%q %q", got, texts)
	}
}

// #20：每個音節兩個同音字，統計偏好常用字、模型偏好罕用字。第 4 音節時 16 種組合只取 8-best，
// 全罕用的正確句不在其中；前段已改對的字不得被換回。
func TestNeuralKeepsShownChoicesWhenNBestOverflows(t *testing.T) {
	syls := []string{"ㄅㄚ", "ㄉㄚ", "ㄇㄚ", "ㄈㄚ", "ㄊㄚ"}
	pairs := [][2]string{{"八", "巴"}, {"搭", "耷"}, {"媽", "抹"}, {"發", "罰"}, {"他", "塌"}}
	bonus := map[string]float64{}
	for _, p := range pairs {
		bonus[p[1]] = 1000
	}
	s := modelBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for i, p := range pairs {
			lex.Add(lexicon.Entry{Surface: p[0], Reading: zhuyin.ParseReading(syls[i]), PRW: 1})
			lex.Add(lexicon.Entry{Surface: p[1], Reading: zhuyin.ParseReading(syls[i]), PRW: 1})
			sys.SetUni(p[0], 1e-2)
			sys.SetUni(p[1], 1e-3)
		}
		return lex, sys
	}, 0, rankModel{Bonus: bonus})
	want := ""
	for i, y := range syls {
		want += pairs[i][1]
		if got := s.reading(y).Text(); i > 0 && got != want { // 單音節段沒有 TextWeight 不評分
			t.Fatalf("第 %d 音節顯示 %q，want %q（候選 %q）", i+1, got, want, lastRank(s).texts)
		}
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != want {
		t.Fatalf("commit %q want %q", got, want)
	}
}
