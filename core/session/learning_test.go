package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func learningSession() *Session {
	s := newSession()
	s.model.LM.(*lm.Mem).SetUni("麻煩", 0.01)
	return s
}

func TestSessionUsesInjectedClock(t *testing.T) {
	s := learningSession()
	now := int64(100 * 86400)
	s.model.Now = func() int64 { return now }
	typeSyl(s, "ㄇㄚˊ")
	typeSyl(s, "ㄈㄢˊ")
	key(s, proto.KeyEnter)
	before := s.model.Evidence(lm.BOS, "麻煩")
	now += 30 * 86400
	typeSyl(s, "ㄇㄚˊ")
	if s.model.Evidence(lm.BOS, "麻煩") >= before {
		t.Fatal("回到輸入欄位時應更新時間，即使還沒有提交")
	}
}
