//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func commitSymbols(t *testing.T, s *sessionBox, symbols, want string, private bool) {
	t.Helper()
	for _, r := range symbols {
		s.send(proto.Request{Type: proto.Symbol, Symbol: string(r), Private: private})
	}
	if got := s.send(proto.Request{Type: proto.Commit, Private: private}).Commit; got != want {
		t.Fatalf("提交 %q，應為 %q", got, want)
	}
}

// 手機送出後立即撤銷學習，只能復原一次。
func TestUndoLearnRestoresTheLastCommit(t *testing.T) {
	data := sessionData(t, sessiontest.Basic)
	user := filepath.Join(t.TempDir(), "user.json")
	if !t.Run("undo", func(t *testing.T) {
		s := openUserBox(t, data, user)
		commitSymbols(t, s, "ㄨㄛˇㄒㄧㄤˇ", "我想", false)
		if s.learning().Total == 0 {
			t.Fatal("提交未學習")
		}
		if !s.send(proto.Request{Type: proto.UndoLearn}).Handled {
			t.Fatal("未接受撤銷學習")
		}
		if st := s.learning(); st.Total != 0 || len(st.Uni) != 0 || len(st.Bi) != 0 || len(st.EvidenceByWord) != 0 {
			t.Fatalf("撤銷後仍有學習紀錄 %+v", st)
		}
		if s.send(proto.Request{Type: proto.UndoLearn}).Handled {
			t.Fatal("同一次學習重複復原")
		}
	}) {
		return
	}
	// 在另一個服務重新載入，單獨提交「我」後不能帶回先前「想」的學習。
	s := openUserBox(t, data, user)
	commitSymbols(t, s, "ㄨㄛˇ", "我", false)
	if st := s.learning(); st.Uni["想"] != 0 || st.Bi["我\t想"] != 0 || len(st.EvidenceByWord["想"]) > 0 {
		t.Fatalf("重啟後讀回已撤銷的學習 %+v", st)
	}
}

func TestUnlearnLeavesNoTombstone(t *testing.T) {
	s := newSession(t)
	for range 3 {
		commitSymbols(t, s, "ㄨㄛˇㄒㄧㄤˇ", "我想", false)
	}
	if len(s.learning().EvidenceByWord["想"]) == 0 {
		t.Fatal("未建立「想」的學習紀錄")
	}
	s.send(proto.Request{Type: proto.Unlearn, Word: "想"})
	if st := s.learning(); len(st.EvidenceByWord["想"]) > 0 || st.Tombstones["想"] {
		t.Fatalf("清除紀錄後應能繼續學習 %+v", st)
	}
}

func TestUndoLearnOnlyUndoesTheLatestLearning(t *testing.T) {
	for _, action := range []string{"paused commit", "private commit", proto.Unlearn, proto.Forget} {
		t.Run(action, func(t *testing.T) {
			s := newSession(t)
			commitSymbols(t, s, "ㄨㄛˇㄒㄧㄤˇ", "我想", false)
			switch action {
			case "paused commit":
				s.send(proto.Request{Type: proto.Pause, On: true})
				commitSymbols(t, s, "ㄨㄛˇㄒㄧㄤˇ", "我想", false)
			case "private commit":
				commitSymbols(t, s, "ㄨㄛˇ", "我", true)
			default:
				s.send(proto.Request{Type: action, Word: "想"})
			}
			before := s.learning()
			if s.send(proto.Request{Type: proto.UndoLearn}).Handled {
				t.Error("不應復原更早的學習")
			}
			if after := s.learning(); !reflect.DeepEqual(before, after) {
				t.Fatalf("無效撤銷改變學習紀錄 %+v → %+v", before, after)
			}
		})
	}
}
