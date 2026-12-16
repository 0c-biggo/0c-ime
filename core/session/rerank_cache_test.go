package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// choseShemma 只記下使用者用 ㄕㄜˊ ㄇㄜ˙ 選過「什麼」的個人讀音並遞增版本，模擬別的欄位提交後的學習；
// 「什麼」的讀音權重本來就是 1，候選的分數不變。
func choseShemma(s *Session) {
	s.model.Store.Readings = map[string]bool{"什麼\t" + zhuyin.Key(zhuyin.ParseReading("ㄕㄜˊ ㄇㄜ˙")): true}
	s.model.Gen++
}

// #101：快取只省下重算，結果與每鍵都重新排序完全相同。對照組每次處理按鍵前清空快取。
func TestRerankCacheMatchesUncachedRanking(t *testing.T) {
	steps := []func(*Session) proto.Snapshot{
		func(s *Session) proto.Snapshot { return typeReadingLocal(s, "ㄨㄟˋ ㄕㄜˊ ㄇㄜ˙") },
		func(s *Session) proto.Snapshot { return key(s, "<") },
		func(s *Session) proto.Snapshot { return typeReadingLocal(s, "ㄕㄜˊ ㄇㄜ˙ ㄕˊ ㄏㄡˋ") },
		func(s *Session) proto.Snapshot { return key(s, proto.KeyBackspace) },
		func(s *Session) proto.Snapshot { return key(s, proto.KeyBackspace) },
		func(s *Session) proto.Snapshot { return typeReadingLocal(s, "ㄏㄡˋ") },
		func(s *Session) proto.Snapshot { choseShemma(s); return typeReadingLocal(s, "ㄕˋ") },
		func(s *Session) proto.Snapshot { return key(s, "<") },
		func(s *Session) proto.Snapshot { return typeReadingLocal(s, "ㄕㄜˊ ㄇㄜ˙") },
		func(s *Session) proto.Snapshot { return key(s, proto.KeyBackspace) },
		func(s *Session) proto.Snapshot { return typeReadingLocal(s, "ㄇㄜ˙") },
	}
	cached, plain := newShemeSession(t), newShemeSession(t)
	for i, step := range steps {
		plain.rerankCache = nil
		want := step(plain)
		if got := step(cached); got.Text() != want.Text() || got.Suggestion != want.Suggestion {
			t.Fatalf("第 %d 步：快取 %q（%q），不快取 %q（%q）", i, got.Text(), got.Suggestion, want.Text(), want.Suggestion)
		}
	}
}
