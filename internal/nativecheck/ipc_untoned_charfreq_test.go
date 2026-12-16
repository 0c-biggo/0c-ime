//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// charFreqWords 是 #374 的測試詞庫，數字照 0.2.13 資料包的比例：單字的詞頻是它「不在任何已收的詞裡」的次數，
// 幾乎不成詞的字（卅、敏）比常出現在詞裡的常用字（薩、民）高。
func charFreqWords() (*lexicon.Mem, *lm.Mem) {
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
	return lex, sys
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
		t.Run(c.typed, func(t *testing.T) { checkLoneSyllable(t, charFreqWords, c.typed, c.want) })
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
			s := openBox(t, charFreqWords, toneOption(toneless))
			if got := loneCandidates(t, s, c.typed); !slices.Equal(got, c.want) {
				t.Errorf("%s（聲調選填 %v）的候選 %v，應為 %v", c.typed, toneless, got, c.want)
			}
		}
	}
}

// 兩個以上的音節照舊由詞頻與語言模型決定，字頻不介入。
func TestUntonedSyllablesWithNeighboursIgnoreCharacterFrequency(t *testing.T) {
	s := openBox(t, charFreqWords, ipcToneOptional)
	s.bare("ㄆㄧㄙㄚ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "披薩" {
		t.Fatalf("送出 %q，應為披薩", snap.Commit)
	}
}

func haomaWords() (*lexicon.Mem, *lm.Mem) {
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
	return lex, sys
}

// #377：先打一次 ㄏㄠˋ ㄇㄚˇ，送出後學到「號碼」。
func newLearnedHaomaSession(t *testing.T) *sessionBox {
	t.Helper()
	s := openBox(t, haomaWords, ipcToneOptional)
	s.bare("ㄏㄠˋㄇㄚˇ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "號碼" {
		t.Fatalf("送出 %q，應為號碼", snap.Commit)
	}
	return s
}

// 學過「號碼」之後單打 ㄏㄠ：組字條是「號」加補全、Enter 送出「號」，候選的第一個也要是「號」（#377）。
// 修正前候選只比剛好一個字的詞，第一個是「好」，按 ↓ 再按 Enter 會把畫面上的「號」換掉。
func TestLoneUntonedCandidatesStartWithTheShownCharacter(t *testing.T) {
	s := newLearnedHaomaSession(t)
	s.bare("ㄏㄠ")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	got := itemTexts(snap)
	if snap.Text() != "號" || !slices.Equal(got[:len(got)-1], []string{"號", "好", "豪", "浩"}) {
		t.Fatalf("組字條 %q、候選 %v；候選應由組字條上的號開頭，其餘照原順序", snap.Text(), got)
	}
	// 沒開候選時 Enter 送出的是同一個字。
	s = newLearnedHaomaSession(t)
	s.bare("ㄏㄠ")
	if snap = s.key(proto.KeyEnter); snap.Commit != "號" {
		t.Fatalf("送出 %q，應為號", snap.Commit)
	}
	// 手機的候選列同一份。
	keys := bareKeys("ㄏㄠˋㄇㄚˇ") + "\n" + bareKeys("ㄏㄠ")
	if list := previewPending(t, s.engine.data, 4, keys); len(list) == 0 || list[0] != "號" {
		t.Fatalf("預覽候選 %v，第一個應為號", list)
	}
	// 從候選選「好」照常可以換掉。
	s = newLearnedHaomaSession(t)
	s.bare("ㄏㄠ")
	s.key(proto.KeyDown)
	pickText(t, s, "好")
	if snap = s.key(proto.KeyEnter); snap.Commit != "好" {
		t.Fatalf("選好後送出 %q", snap.Commit)
	}
}

// 沒學過任何詞時組字條的字本來就是候選第一個，順序不動；打了聲調的 ㄏㄠˋ 組字條也是「號」，順序同樣不動（#379 起打了聲調也套用）。
func TestShownFirstLeavesOtherCandidatesAlone(t *testing.T) {
	s := openBox(t, haomaWords, ipcToneOptional)
	if got := loneCandidates(t, s, "ㄏㄠ"); !slices.Equal(got, []string{"好", "號", "豪", "浩"}) {
		t.Errorf("沒有學習紀錄時 ㄏㄠ 的候選 %v", got)
	}
	s = newLearnedHaomaSession(t)
	if got := loneCandidates(t, s, "ㄏㄠˋ"); !slices.Equal(got, []string{"號", "浩"}) {
		t.Errorf("ㄏㄠˋ 的候選 %v", got)
	}
}

// abbreviatedFirstWords 是簡拼的測試詞庫（#374 的後續）：ㄨ 本身是完整音節（無、物），也是 我、為、問 的開頭。
// 無、物 常出現在詞裡（無法、人物），我 幾乎都是單獨成詞。
func abbreviatedFirstWords() (*lexicon.Mem, *lm.Mem) {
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
	// 緊湊模型以眾數辨認平滑值，避免把三個詞共用的 1e-4 當成平滑值。
	for _, w := range []string{"甲", "乙", "丙", "丁"} {
		sys.SetUni(w, lm.Unseen)
	}
	return lex, sys
}

// 簡拼：打的注音本身是完整音節（ㄨ）時，那個音節的字照原來的單字詞頻，展開出來的音節照字頻。展開要付成本，
// 那個成本是照單字詞頻校準的：ㄨ 的字也換成字頻（物 8e-5 → 9.8e-4）的話，整組排到「我」「為」前面，手機的候選列
// 一排只有幾格，單打 ㄨ 就看不到「我」。展開的字彼此照字頻（為 靠「因為」排在 問 前面）。
func TestLoneAbbreviatedSyllableKeepsExpandedCharactersAhead(t *testing.T) {
	got := loneCandidates(t, openBox(t, abbreviatedFirstWords, ipcToneOptional|ipcAbbreviation), "ㄨ")
	if want := []string{"無", "我", "為", "物", "問"}; !slices.Equal(got, want) {
		t.Errorf("ㄨ 的候選 %v，應為 %v", got, want)
	}
	// 只打聲母（ㄉ 不是完整音節）：整列照原來的單字詞頻，不用字頻（都 2e-3 在 大 1.5e-3 前面，大 不靠「大家」往前）。
	got = loneCandidates(t, openBox(t, abbreviatedFirstWords, ipcToneOptional|ipcAbbreviation), "ㄉ")
	if want := []string{"的", "都", "大", "動"}; !slices.Equal(got, want) {
		t.Errorf("ㄉ 的候選 %v，應為 %v", got, want)
	}
	// 只打聲母時候選也不把組字條上的字排到第一個（#377 的 shownFirst 不套用）：學過「大家」之後順序照舊。
	s := openBox(t, abbreviatedFirstWords, ipcToneOptional|ipcAbbreviation)
	s.bare("ㄉㄚˋㄐㄧㄚ ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "大家" {
		t.Fatalf("送出 %q，應為大家", snap.Commit)
	}
	if got = loneCandidates(t, s, "ㄉ"); !slices.Equal(got, []string{"的", "都", "大", "動"}) {
		t.Errorf("學過大家之後 ㄉ 的候選 %v，應照舊", got)
	}
	// 沒開簡拼時 ㄨ 就是一個完整音節，照字頻（物 靠人物、動物排在 無 前面）。
	s = openBox(t, abbreviatedFirstWords, ipcToneOptional)
	if got = loneCandidates(t, s, "ㄨ"); !slices.Equal(got, []string{"物", "無"}) {
		t.Errorf("沒開簡拼時 ㄨ 的候選 %v，應為 [物 無]", got)
	}
}
