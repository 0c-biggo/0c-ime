//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"maps"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func predictProbe(t *testing.T) *touchProbe {
	t.Helper()
	s := openProbe(t, sessiontest.Predict, "s\t0\t0")
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}

func confirmedProbe(t *testing.T, s *touchProbe, keys string) {
	t.Helper()
	s.symbols(keys)
	v := s.send(proto.Request{Type: proto.Commit})
	if v.Commit == "" || v.ContextID == 0 {
		t.Fatalf("no commit to confirm: %+v", v)
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: v.ContextID})
}

// A paused session sends the prediction but learns nothing from it.
func TestPausedPredictionIsNotLearned(t *testing.T) {
	s := predictProbe(t)
	confirmedProbe(t, s, "ㄋㄧˇㄏㄠˇ")
	s.send(proto.Request{Type: proto.Predict})
	before := s.store().Bi
	s.fixture("pause_prediction", "")
	if v := s.send(proto.Request{Type: proto.Select, Index: 0}); v.Commit == "" {
		t.Fatalf("not sent: %+v", v)
	}
	if !maps.Equal(s.store().Bi, before) {
		t.Fatal("learned while paused")
	}
}

// 暫停時點聯想詞不學習，也不能讓 undo_learn 還原前一次提交。
func TestUndoLearnAfterUnlearnedPrediction(t *testing.T) {
	s := predictProbe(t)
	confirmedProbe(t, s, "ㄋㄧˇㄏㄠˇ")
	s.send(proto.Request{Type: proto.Predict})
	s.fixture("pause_prediction", "") // Pause 請求會清掉前文與聯想詞；直接設定
	if v := s.send(proto.Request{Type: proto.Select, Index: 0}); v.Commit != "嗎" {
		t.Fatalf("pick: %+v", v)
	}
	if s.send(proto.Request{Type: proto.UndoLearn}).Handled {
		t.Fatal("undo_learn restored the commit before the prediction")
	}
}
