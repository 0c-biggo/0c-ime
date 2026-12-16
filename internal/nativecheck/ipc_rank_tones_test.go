//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 會議、回憶的統計分差是 ln 2。短句無前文時權重上限 0.5，給回憶 2 分足以反轉。
func toneModel(t *testing.T, flags int, m rankModel) *sessionBox {
	t.Helper()
	m.Bonus = map[string]float64{"回憶": 2}
	return modelBox(t, sessiontest.Toneless, ipcToneOptional|flags, m)
}

func assertHuiYi(t *testing.T, s *sessionBox, tones ...int) {
	t.Helper()
	r := lastRank(s)
	if !slices.Equal(r.bases, []string{"ㄏㄨㄟ", "ㄧ"}) || !slices.Equal(r.tones, tones) {
		t.Fatalf("基底 %q 聲調 %v，應為 ㄏㄨㄟ ㄧ 和 %v", r.bases, r.tones, tones)
	}
}

func TestUntonedSegmentStaysStatisticalWithoutUnknownTones(t *testing.T) {
	s := toneModel(t, 0, rankModel{TonedOnly: true})
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "會議" || len(rankPackets(s)) != 0 {
		t.Fatalf("v1 評分器不該收到沒打聲調的段落：%q %d", got, len(rankPackets(s)))
	}
}

func TestUntonedSegmentIsScoredWithToneMask(t *testing.T) {
	s := toneModel(t, 0, rankModel{})
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "回憶" || len(rankPackets(s)) == 0 {
		t.Fatalf("未知聲調應送評分：%q %d", got, len(rankPackets(s)))
	}
	assertHuiYi(t, s, 0, 0)
}

func TestMixedTonesMarkOnlyUntonedSyllables(t *testing.T) {
	s := toneModel(t, 0, rankModel{})
	s.bare("ㄏㄨㄟˊㄧ")
	s.key(proto.KeyEnter)
	if len(rankPackets(s)) == 0 {
		t.Fatal("沒有評分")
	}
	assertHuiYi(t, s, 2, 0)
}

func TestTonedSegmentKeepsOldRequestWithUnknownTones(t *testing.T) {
	s := toneModel(t, 0, rankModel{})
	s.reading("ㄏㄨㄟˋ")
	s.reading("ㄧˋ")
	assertHuiYi(t, s, 4, 4)
}

func TestReadingOutsideScorerBasesIsNotSent(t *testing.T) {
	s := toneModel(t, 0, rankModel{Omit: "ㄏㄨㄟ"})
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "會議" || len(rankPackets(s)) != 0 {
		t.Fatalf("字表外的基底不送評分：%q %d", got, len(rankPackets(s)))
	}
}

func TestInitialOnlyAbbreviationsAreNotSent(t *testing.T) {
	// ㄨ 開頭＋只打聲母 ㄇ（我們）、ㄋㄧ＋只打聲母 ㄏ（你好）：只打聲母的音節沒有讀音，整段在本機照統計引擎。
	for _, text := range []string{"ㄨㄇ", "ㄋㄧㄏ"} {
		s := toneModel(t, ipcAbbreviation, rankModel{})
		s.bare(text)
		if snap := s.key(proto.KeyEnter); snap.Commit == "" || len(rankPackets(s)) != 0 {
			t.Fatalf("%s：只打聲母的段落不送評分：%q，收到 %d 份請求", text, snap.Commit, len(rankPackets(s)))
		}
	}
}

func TestFullSyllableAbbreviationIsScoredAsUntoned(t *testing.T) {
	// 開了簡拼，沒打聲調的 ㄧ 在 session 裡是「ㄧ 開頭」的簡拼音節；它本身是完整音節，照沒打聲調的 ㄧ 送評分。
	s := toneModel(t, ipcAbbreviation, rankModel{})
	if got := commitBare(s, "ㄏㄨㄟㄧ"); got != "回憶" || len(rankPackets(s)) == 0 {
		t.Fatalf("ㄏㄨㄟ＋ㄧ：%q %d", got, len(rankPackets(s)))
	}
	assertHuiYi(t, s, 0, 0)
}

// 簡拼位置的讀音不准評分器改：開了簡拼，沒打聲調的 ㄧ 是「ㄧ 開頭」；統計首選「會議」在那裡讀 ㄧ，
// 評分器偏好讀 ㄧㄠ 的「會要」也不能換過去（它在候選裡，是被排除，不是沒送）。
// 都讀 ㄧ 的候選之間照樣可以換（TestFullSyllableAbbreviationIsScoredAsUntoned）。
func TestAbbreviationKeepsStatisticalReading(t *testing.T) {
	s := modelBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			p    float64
		}{
			{"會", "ㄏㄨㄟˋ", 6e-3}, {"回", "ㄏㄨㄟˊ", 3e-3}, {"議", "ㄧˋ", 5e-4}, {"要", "ㄧㄠˋ", 5e-3},
			{"會議", "ㄏㄨㄟˋ ㄧˋ", 6e-4}, {"會要", "ㄏㄨㄟˋ ㄧㄠˋ", 2e-4},
		} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		return lex, sys
	}, ipcToneOptional|ipcAbbreviation, rankModel{Bonus: map[string]float64{"會要": 200}})
	got := commitBare(s, "ㄏㄨㄟㄧ")
	sent := false
	for _, r := range rankPackets(s) {
		sent = sent || slices.Contains(r.texts, "會要")
	}
	if got != "會議" || !sent {
		t.Fatalf("簡拼位置不能從 ㄧ 換成 ㄧㄠ：%q（會要在候選裡：%v）", got, sent)
	}
}
