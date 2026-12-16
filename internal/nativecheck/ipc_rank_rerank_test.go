//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestNeuralDisplayNavigationAndCommit(t *testing.T) {
	s := scoringBox(t, sessiontest.Basic, 0, 0)
	s.reading("ㄨㄛˇ")
	snap := s.reading("ㄐㄧㄥˇ")
	if snap.Text() != "我井" || len(scoreTrace(s)) != 1 {
		t.Fatalf("rerank %q calls=%d", snap.Text(), len(scoreTrace(s)))
	}
	// 在同一引擎的另一輸入框實際送出一個字，觸發學習，不應影響導覽中的顯示。
	other := &sessionBox{engine: s.engine, id: s.engine.open(proto.ModeZhuyin)}
	var learned float64
	learn := func() {
		t.Helper()
		other.reading("ㄨㄛˇ")
		if snap := other.key(proto.KeyEnter); snap.Commit != "我" {
			t.Fatalf("另一欄位沒有送出「我」：%+v", snap)
		}
		// 「我」本身的詞頻高，一次輸入的單詞計數會被清掉。句首詞對仍可觀察到這次學習。
		count := other.learning().Bi["<s>\t我"]
		if count <= learned {
			t.Fatalf("另一欄位沒有學到「我」：%v → %v", learned, count)
		}
		learned = count
	}
	learn()
	for _, r := range []proto.Request{{Type: proto.Cursor, To: 0}, {Type: proto.Cursor, To: 2}, {Type: proto.Candidates, Length: 1}, {Type: proto.Page, Index: 0}, {Type: proto.Close}} {
		got := s.send(r)
		if got.Text() != snap.Text() || len(scoreTrace(s)) != 1 {
			t.Fatalf("navigation reranked: %+v calls=%d", got, len(scoreTrace(s)))
		}
	}
	learn() // 別的欄位更新個人模型，仍提交已顯示文字。
	if got := s.send(proto.Request{Type: proto.Commit}); got.Commit != snap.Text() || len(scoreTrace(s)) != 1 {
		t.Fatalf("commit changed: %+v calls=%d", got, len(scoreTrace(s)))
	}
	if got := s.send(proto.Request{Type: proto.Commit}); got.Commit != "" {
		t.Fatal("duplicate commit")
	}
}

func TestNeuralPendingLockCancelAndPrivacy(t *testing.T) {
	s := scoringBox(t, sessiontest.Basic, 0, 0)
	s.reading("ㄨㄛˇ")
	s.reading("ㄐㄧㄥˇ")
	if got := s.key("v"); got.Text() != "我井ㄒ" || len(scoreTrace(s)) != 1 {
		t.Fatalf("pending %+v", got)
	}
	if got := s.key(proto.KeyBackspace); got.Text() != "我井" || len(scoreTrace(s)) != 1 {
		t.Fatalf("pending delete %+v", got)
	}
	got := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	choice := -1
	for _, c := range got.Candidates.Items {
		if c.Text == "景" {
			choice = c.ID
		}
	}
	if choice < 0 {
		t.Fatal("missing manual choice")
	}
	got = s.send(proto.Request{Type: proto.Select, Index: choice})
	if got.Text() != "我景" || len(scoreTrace(s)) != 1 {
		t.Fatalf("manual overwritten %+v", got)
	}
	got = s.reading("ㄨㄛˇ")
	if got.Text() != "我景我" || len(scoreTrace(s)) != 1 {
		t.Fatalf("lock overwritten %+v", got)
	}
	s.send(proto.Request{Type: proto.Cancel})
	s.reading("ㄨㄛˇ")
	s.reading("ㄐㄧㄥˇ")
	if len(scoreTrace(s)) != 2 {
		t.Fatalf("new composition calls %d", len(scoreTrace(s)))
	}
	s.send(proto.Request{Type: proto.Cancel})
	s.send(proto.Request{Type: proto.Pause, On: true})
	s.reading("ㄨㄛˇ")
	s.reading("ㄐㄧㄥˇ")
	if len(scoreTrace(s)) != 2 {
		t.Fatal("paused inference")
	}
	s.send(proto.Request{Type: proto.Cancel})
	s.send(proto.Request{Type: proto.Pause, On: false})
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄨㄛˇ", Private: true})
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄐㄧㄥˇ", Private: true})
	if len(scoreTrace(s)) != 2 {
		t.Fatal("private inference")
	}
}
