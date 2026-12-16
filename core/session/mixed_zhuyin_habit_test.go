package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func zhuyinHabitModel() *personal.Model {
	lex, sys := sessiontest.ZhuyinHabit()
	return personal.NewModel(lex, sys)
}

func zhuyinHabitSession(m *personal.Model) *Session {
	s := New(m)
	s.MixedInput = true
	return s
}

func typeRaw(s *Session, text string) proto.Snapshot {
	var snap proto.Snapshot
	for _, r := range text {
		snap = key(s, string(r))
	}
	return snap
}

// 沒有紀錄的個人資料：判斷與提交掃描都不配置記憶體。
func TestZhuyinHabitNoCostWithoutRecords(t *testing.T) {
	s := zhuyinHabitSession(zhuyinHabitModel())
	typeRaw(s, "ji32")
	if n := testing.AllocsPerRun(100, func() {
		if s.zhuyinKeyHabit("2") {
			t.Fatal("沒有紀錄")
		}
	}); n != 0 {
		t.Fatalf("空白個人資料判斷配置 %v 次", n)
	}
	typeRaw(s, " wu0 ")
	if n := testing.AllocsPerRun(100, func() {
		if s.zhuyinKeyCommits() != nil {
			t.Fatal("沒有事件")
		}
	}); n != 0 {
		t.Fatalf("空白個人資料提交掃描配置 %v 次", n)
	}
}
