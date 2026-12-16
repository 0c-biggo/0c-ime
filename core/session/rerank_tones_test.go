package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/rerank"
)

// tonelessNeural：聲調選填的測試詞庫加一個偏好「回憶」的評分器。統計首選是「會議」（6e-4 對 3e-4，
// 引擎分數差 ln 2），融合權重 1 時評分器換成「回憶」，0.1 時不換。
func tonelessNeural(opt rerank.Options, seen *[]rerank.Request) *Session {
	s := newTonelessSession(true)
	s.Opt.PrefixAware = false
	opt.Scorer = rankFunc(func(r rerank.Request) ([]float64, error) {
		*seen = append(*seen, r)
		scores := make([]float64, len(r.Candidates))
		for i, c := range r.Candidates {
			if c.Text == "回憶" {
				scores[i] = 1
			}
		}
		return scores, nil
	})
	if opt.Weight == 0 {
		opt.Weight = 1
	}
	s.Rerank = opt
	return s
}

func commitBare(s *Session, text string) string {
	typeBare(s, text)
	return key(s, proto.KeyEnter).Commit
}

func TestContextlessWeightAppliesWithoutContext(t *testing.T) {
	for _, c := range []struct {
		weight, contextless float64
		want                string
	}{
		{.1, 0, "會議"}, // 沒設：一律用 Weight
		{.1, 1, "回憶"}, // 前文是空的：用 ContextlessWeight
		{1, .1, "會議"},
	} {
		var seen []rerank.Request
		s := tonelessNeural(rerank.Options{UnknownTones: true, Weight: c.weight, ContextlessWeight: c.contextless}, &seen)
		if got := commitBare(s, "ㄏㄨㄟㄧ"); got != c.want {
			t.Fatalf("%+v：%q", c, got)
		}
	}
}

// 沒前文時，讀音不超過 ShortContextlessSyllables 個音節才用 ShortContextlessWeight（桌面，#337）：
// 「ㄏㄨㄟㄧ」兩個音節，短讀音上限 2 時用短讀音的權重，上限 1 時照 ContextlessWeight。
func TestShortContextlessWeightFollowsReadingLength(t *testing.T) {
	for _, c := range []struct {
		short    float64
		syllable int
		want     string
	}{
		{1, 2, "回憶"},
		{1, 1, "會議"},
		{0, 2, "會議"}, // 沒設：照 ContextlessWeight
	} {
		var seen []rerank.Request
		s := tonelessNeural(rerank.Options{UnknownTones: true, Weight: 1, ContextlessWeight: .1,
			ShortContextlessWeight: c.short, ShortContextlessSyllables: c.syllable}, &seen)
		if got := commitBare(s, "ㄏㄨㄟㄧ"); got != c.want {
			t.Fatalf("%+v：%q", c, got)
		}
	}
}

// 簡拼位置的讀音檢查要在詞庫裡找每個候選的讀音（簡拼一列有上百個假設），重排快取命中時不再算：
// 外殼在模型算完後呼叫 Rescore，同一段沒變時沿用快取的決定。
func TestAbbreviationVetoIsCachedWithTheRerank(t *testing.T) {
	calls := 0
	saved := vetoAbbrev
	vetoAbbrev = func(s *Session, lat input.Lattice, start, end int, rows []decode.Hypothesis, spellings bool) ([]bool, bool) {
		calls++
		return saved(s, lat, start, end, rows, spellings)
	}
	defer func() { vetoAbbrev = saved }()
	var seen []rerank.Request
	s := tonelessNeural(rerank.Options{UnknownTones: true}, &seen)
	s.Abbreviation = true
	typeBare(s, "ㄏㄨㄟㄧ")
	key(s, proto.KeyRight) // 完成沒打聲調的 ㄧ（簡拼音節），重排一次
	if len(seen) == 0 || calls == 0 {
		t.Fatalf("沒有評分或沒有檢查簡拼讀音：%d %d", len(seen), calls)
	}
	before, scored := calls, len(seen)
	if !s.Rescore() {
		t.Fatal("沒有重排")
	}
	if len(seen) != scored || calls != before {
		t.Fatalf("同一段沒變，快取命中時又評分 %d 次、檢查簡拼讀音 %d 次", len(seen)-scored, calls-before)
	}
	// 段落變了（多打一個音節）就要重新檢查。
	typeBare(s, "ㄏㄨㄟ")
	key(s, proto.KeyRight)
	if len(seen) == scored || calls == before {
		t.Fatalf("段落變了卻沒有重新評分（%d）或檢查簡拼讀音（%d）", len(seen)-scored, calls-before)
	}
}
