package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newCharFreqSession 是 #374 的測試詞庫，數字照 0.2.13 資料包的比例：單字的詞頻是它「不在任何已收的詞裡」的次數，
// 幾乎不成詞的字（卅、敏）比常出現在詞裡的常用字（薩、民）高。
func newCharFreqSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
		prw  float64
	}{
		{"卅", "ㄙㄚˋ", 5.33e-5, 1}, {"薩", "ㄙㄚˋ", 3.04e-5, 1}, {"撒", "ㄙㄚˇ", 1.61e-5, 1}, {"撒", "ㄙㄚ", 1.61e-5, 0.5},
		{"披薩", "ㄆㄧ ㄙㄚˋ", 2.4e-5, 1}, {"菩薩", "ㄆㄨˊ ㄙㄚˋ", 1.5e-5, 1}, {"薩克斯風", "ㄙㄚˋ ㄎㄜˋ ㄙ ㄈㄥ", 8e-6, 1},
		{"撒嬌", "ㄙㄚ ㄐㄧㄠ", 9e-6, 1},
		{"敏", "ㄇㄧㄣˇ", 8.0e-5, 1}, {"民", "ㄇㄧㄣˊ", 7.46e-5, 1},
		{"人民", "ㄖㄣˊ ㄇㄧㄣˊ", 6e-4, 1}, {"民主", "ㄇㄧㄣˊ ㄓㄨˇ", 5e-4, 1}, {"敏感", "ㄇㄧㄣˇ ㄍㄢˇ", 6e-5, 1},
		{"披", "ㄆㄧ", 2e-5, 1}, {"批", "ㄆㄧ", 9e-5, 1},
		// 東西 有輕聲與本調兩個讀音：同一個位置只算一次。
		{"西", "ㄒㄧ", 1e-4, 1}, {"希", "ㄒㄧ", 1.5e-4, 1}, {"東西", "ㄉㄨㄥ ㄒㄧ˙", 4e-5, 1}, {"東西", "ㄉㄨㄥ ㄒㄧ", 4e-5, 1},
		// 睡著 的 著 讀 ㄓㄠˊ、看著 的 著 讀 ㄓㄜ˙：字頻照讀音分開。
		{"照", "ㄓㄠˋ", 1.66e-4, 1}, {"著", "ㄓㄜ˙", 1.05e-3, 1}, {"著", "ㄓㄠˊ", 1.05e-3, 0.1},
		{"看著", "ㄎㄢˋ ㄓㄜ˙", 9e-4, 1}, {"睡著", "ㄕㄨㄟˋ ㄓㄠˊ", 3e-5, 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, e.uni)
	}
	s := New(personal.NewModel(lex, sys))
	s.Toneless = true
	return s
}

// 單獨一個不打聲調的音節：照含詞內的字頻排，不照單字詞頻（#374）。組字條、Enter、候選與手機的預覽是同一個字。
func TestLoneUntonedSyllableRanksByCharacterFrequency(t *testing.T) {
	for _, c := range []struct {
		typed string
		want  []string
	}{
		{"ㄙㄚ", []string{"薩", "卅", "撒"}}, // 薩 3.04e-5＋披薩、菩薩、薩克斯風 4.7e-5；卅 只有自己的 5.33e-5
		{"ㄇㄧㄣ", []string{"民", "敏"}},
		{"ㄒㄧ", []string{"希", "西"}}, // 東西 的兩個讀音只算一次：西 1.4e-4，不是 1.8e-4
		{"ㄓㄠ", []string{"照", "著"}}, // 看著 不算在 ㄓㄠ；著 是單字詞頻 × 讀音權重 1.05e-4 加上睡著 3e-5
		{"ㄆㄧ", []string{"批", "披"}}, // 披 2e-5＋披薩 2.4e-5 仍低於批
		{"ㄓㄜ", []string{"著"}},
	} {
		if got := loneCandidates(t, newCharFreqSession(), c.typed); !slices.Equal(got, c.want) {
			t.Errorf("%s 的候選 %v，應為 %v", c.typed, got, c.want)
		}
		s := newCharFreqSession()
		typeBare(s, c.typed)
		if snap := key(s, proto.KeyDown); snap.Text() != c.want[0] {
			t.Errorf("%s 開候選時組字條是 %q，應為 %q", c.typed, snap.Text(), c.want[0])
		}
		s = newCharFreqSession()
		typeBare(s, c.typed)
		if snap := key(s, proto.KeyEnter); snap.Commit != c.want[0] {
			t.Errorf("%s 按 Enter 送出 %q，應為 %q", c.typed, snap.Commit, c.want[0])
		}
		s = newCharFreqSession()
		typeBare(s, c.typed)
		if list := s.PreviewPending(); list == nil || list.Items[0].Text != c.want[0] {
			t.Errorf("%s 的預覽候選 %+v，第一個應為 %q", c.typed, list, c.want[0])
		}
	}
}

// 打了聲調的單一音節照舊照單字詞頻（ㄙㄚˋ 卅在薩前面）；開關關閉時也一樣。
func TestLoneTonedSyllableKeepsWordFrequencyOrder(t *testing.T) {
	for _, c := range []struct {
		typed string
		want  []string
	}{
		{"ㄙㄚˋ", []string{"卅", "薩"}},
		{"ㄇㄧㄣˇ", []string{"敏"}},
		{"ㄇㄧㄣˊ", []string{"民"}},
	} {
		for _, toneless := range []bool{true, false} {
			s := newCharFreqSession()
			s.Toneless = toneless
			if got := loneCandidates(t, s, c.typed); !slices.Equal(got, c.want) {
				t.Errorf("%s（聲調選填 %v）的候選 %v，應為 %v", c.typed, toneless, got, c.want)
			}
		}
	}
}

// 兩個以上的音節照舊由詞頻與語言模型決定，字頻不介入：ㄆㄧㄙㄚ 是披薩，最後一個字的候選照單字詞頻（卅在薩前面，
// 薩靠「披薩」這個詞排回第一個，見 decode 的 innerScores）。
func TestUntonedSyllablesWithNeighboursIgnoreCharacterFrequency(t *testing.T) {
	s := newCharFreqSession()
	typeBare(s, "ㄆㄧㄙㄚ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "披薩" {
		t.Fatalf("送出 %q，應為披薩", snap.Commit)
	}
	lone := &loneScorer{Model: s.model, chars: s.model.CharUnigrams(nil)}
	for _, w := range []string{"薩", "卅", "披薩"} {
		if a, b := lone.Prob(lm.BOS, w), s.model.Prob(lm.BOS, w); a != b {
			t.Errorf("沒有音節時 Prob(%s) %v，原模型 %v", w, a, b)
		}
	}
}

// 字頻只用在句首（沒有前文的那一格）：多字詞的分數不變，單字不低於原來的單字詞頻。
func TestLoneScorerCharacterFrequencyOnlyRaisesSingles(t *testing.T) {
	s := newCharFreqSession()
	lone := &loneScorer{Model: s.model, chars: s.model.CharUnigrams([]zhuyin.Syllable{"ㄙㄚ"})}
	for _, w := range []string{"披薩", "薩克斯風", "民", "沒有這個詞"} { // 民 不讀 ㄙㄚ：照原來的詞頻
		if a, b := lone.Prob(lm.BOS, w), s.model.Prob(lm.BOS, w); a != b {
			t.Errorf("Prob(%s) %v，原模型 %v", w, a, b)
		}
	}
	for _, w := range []string{"薩", "卅", "撒"} {
		if a, b := lone.Prob(lm.BOS, w), s.model.Prob(lm.BOS, w); a < b {
			t.Errorf("Prob(%s) %v 低於原模型 %v", w, a, b)
		}
		if a, b := lone.SystemProb(lm.BOS, w), s.model.SystemProb(lm.BOS, w); a < b {
			t.Errorf("SystemProb(%s) %v 低於原模型 %v", w, a, b)
		}
		if a, b := lone.PriorMass(lm.BOS, w), s.model.PriorMass(lm.BOS, w); a < b {
			t.Errorf("PriorMass(%s) %v 低於原模型 %v", w, a, b)
		}
	}
	if a, b := lone.Prob(lm.BOS, "薩"), lone.Prob(lm.BOS, "卅"); a <= b {
		t.Errorf("薩 %v 應高於卅 %v", a, b)
	}
}

// newLearnedHaomaSession 是學過「號碼」的 session（#377）：打一次 ㄏㄠˋ ㄇㄚˇ 送出。
func newLearnedHaomaSession(t *testing.T) *Session {
	t.Helper()
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
	}{
		{"好", "ㄏㄠˇ", 8.229e-4}, {"號", "ㄏㄠˋ", 1.877e-4}, {"豪", "ㄏㄠˊ", 6.758e-5}, {"浩", "ㄏㄠˋ", 2.597e-5},
		{"號碼", "ㄏㄠˋ ㄇㄚˇ", 2.5e-5}, {"好像", "ㄏㄠˇ ㄒㄧㄤˋ", 3e-4}, {"碼", "ㄇㄚˇ", 2e-5}, {"馬", "ㄇㄚˇ", 2e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.uni)
	}
	s := New(personal.NewModel(lex, sys))
	s.Toneless = true
	typeBare(s, "ㄏㄠˋㄇㄚˇ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "號碼" {
		t.Fatalf("送出 %q，應為號碼", snap.Commit)
	}
	return s
}

// 學過「號碼」之後單打 ㄏㄠ：組字條是「號」加補全、Enter 送出「號」，候選的第一個也要是「號」（#377）。
// 修正前候選只比剛好一個字的詞，第一個是「好」，按 ↓ 再按 Enter 會把畫面上的「號」換掉。
func TestLoneUntonedCandidatesStartWithTheShownCharacter(t *testing.T) {
	s := newLearnedHaomaSession(t)
	typeBare(s, "ㄏㄠ")
	snap := key(s, proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	got := texts(snap.Candidates.Items)
	if snap.Text() != "號" || !slices.Equal(got[:len(got)-1], []string{"號", "好", "豪", "浩"}) {
		t.Fatalf("組字條 %q、候選 %v；候選應由組字條上的號開頭，其餘照原順序", snap.Text(), got)
	}
	// 沒開候選時 Enter 送出的是同一個字。
	s = newLearnedHaomaSession(t)
	typeBare(s, "ㄏㄠ")
	if snap = key(s, proto.KeyEnter); snap.Commit != "號" {
		t.Fatalf("送出 %q，應為號", snap.Commit)
	}
	// 手機的候選列同一份。
	s = newLearnedHaomaSession(t)
	typeBare(s, "ㄏㄠ")
	if list := s.PreviewPending(); list == nil || list.Items[0].Text != "號" {
		t.Fatalf("預覽候選 %+v，第一個應為號", list)
	}
	// 從候選選「好」照常可以換掉。
	s = newLearnedHaomaSession(t)
	typeBare(s, "ㄏㄠ")
	snap = key(s, proto.KeyDown)
	id := slices.Index(texts(snap.Candidates.Items), "好")
	s.Handle(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[id].ID})
	if snap = key(s, proto.KeyEnter); snap.Commit != "好" {
		t.Fatalf("選好後送出 %q", snap.Commit)
	}
}

// 沒學過任何詞時組字條的字本來就是候選第一個，順序不動；打了聲調的 ㄏㄠˋ 組字條也是「號」，順序同樣不動（#379 起打了聲調也套用）。
func TestShownFirstLeavesOtherCandidatesAlone(t *testing.T) {
	s := newLearnedHaomaSession(t)
	s.model.ResetStore()
	if got := loneCandidates(t, s, "ㄏㄠ"); !slices.Equal(got, []string{"好", "號", "豪", "浩"}) {
		t.Errorf("沒有學習紀錄時 ㄏㄠ 的候選 %v", got)
	}
	s = newLearnedHaomaSession(t)
	if got := loneCandidates(t, s, "ㄏㄠˋ"); !slices.Equal(got, []string{"號", "浩"}) {
		t.Errorf("ㄏㄠˋ 的候選 %v", got)
	}
}

// newAbbreviatedFirstSession 是簡拼的測試詞庫（#374 的後續）：ㄨ 本身是完整音節（無、物），也是 我、為、問 的開頭。
// 無、物 常出現在詞裡（無法、人物），我 幾乎都是單獨成詞。
func newAbbreviatedFirstSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
	}{
		{"無", "ㄨˊ", 3e-4}, {"物", "ㄨˋ", 8e-5}, {"無法", "ㄨˊ ㄈㄚˇ", 6e-4}, {"人物", "ㄖㄣˊ ㄨˋ", 5e-4}, {"動物", "ㄉㄨㄥˋ ㄨˋ", 4e-4},
		{"我", "ㄨㄛˇ", 5.4e-3}, {"為", "ㄨㄟˋ", 1e-3}, {"因為", "ㄧㄣ ㄨㄟˋ", 4e-3}, {"問", "ㄨㄣˋ", 1.1e-3},
		{"法", "ㄈㄚˇ", 1e-4}, {"人", "ㄖㄣˊ", 1e-3}, {"動", "ㄉㄨㄥˋ", 1e-4}, {"因", "ㄧㄣ", 1e-4},
		{"的", "ㄉㄜ˙", 4e-2}, {"都", "ㄉㄡ", 2e-3}, {"大", "ㄉㄚˋ", 1.5e-3}, {"大家", "ㄉㄚˋ ㄐㄧㄚ", 2e-3}, {"家", "ㄐㄧㄚ", 5e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.uni)
	}
	s := New(personal.NewModel(lex, sys))
	s.Toneless, s.Abbreviation = true, true
	return s
}

// 簡拼：打的注音本身是完整音節（ㄨ）時，那個音節的字照原來的單字詞頻，展開出來的音節照字頻。展開要付成本，
// 那個成本是照單字詞頻校準的：ㄨ 的字也換成字頻（物 8e-5 → 9.8e-4）的話，整組排到「我」「為」前面，手機的候選列
// 一排只有幾格，單打 ㄨ 就看不到「我」。展開的字彼此照字頻（為 靠「因為」排在 問 前面）。
func TestLoneAbbreviatedSyllableKeepsExpandedCharactersAhead(t *testing.T) {
	got := loneCandidates(t, newAbbreviatedFirstSession(), "ㄨ")
	if want := []string{"無", "我", "為", "物", "問"}; !slices.Equal(got, want) {
		t.Errorf("ㄨ 的候選 %v，應為 %v", got, want)
	}
	// 只打聲母（ㄉ 不是完整音節）：整列照原來的單字詞頻，不用字頻（都 2e-3 在 大 1.5e-3 前面，大 不靠「大家」往前）。
	got = loneCandidates(t, newAbbreviatedFirstSession(), "ㄉ")
	if want := []string{"的", "都", "大", "動"}; !slices.Equal(got, want) {
		t.Errorf("ㄉ 的候選 %v，應為 %v", got, want)
	}
	// 只打聲母時候選也不把組字條上的字排到第一個（#377 的 shownFirst 不套用）：學過「大家」之後順序照舊。
	s := newAbbreviatedFirstSession()
	typeBare(s, "ㄉㄚˋㄐㄧㄚ ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "大家" {
		t.Fatalf("送出 %q，應為大家", snap.Commit)
	}
	if got = loneCandidates(t, s, "ㄉ"); !slices.Equal(got, []string{"的", "都", "大", "動"}) {
		t.Errorf("學過大家之後 ㄉ 的候選 %v，應照舊", got)
	}
	// 沒開簡拼時 ㄨ 就是一個完整音節，照字頻（物 靠人物、動物排在 無 前面）。
	s = newAbbreviatedFirstSession()
	s.Abbreviation = false
	if got = loneCandidates(t, s, "ㄨ"); !slices.Equal(got, []string{"物", "無"}) {
		t.Errorf("沒開簡拼時 ㄨ 的候選 %v，應為 [物 無]", got)
	}
}
