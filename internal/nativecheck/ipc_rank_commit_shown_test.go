//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func shownSession(t *testing.T) *sessionBox {
	t.Helper()
	s := openBox(t, sessiontest.Basic, ipcToneOptional|ipcCoexist)
	for _, k := range "ㄈㄥㄐㄧㄥㄨㄛ" {
		s.send(proto.Request{Type: proto.Symbol, Symbol: string(k)})
	}
	return s
}

// What the strip shows is sent: as decoded, or split again into the best words for
// that text, learned as an ordinary commit and not as picks.
func TestCommitShown(t *testing.T) {
	s := shownSession(t)
	if v := s.send(proto.Request{Type: proto.Commit, Word: "風景我"}); !v.Handled || v.Commit != "風景我" {
		t.Fatalf("as decoded: %+v", v)
	}
	s = shownSession(t)
	v := s.send(proto.Request{Type: proto.Commit, Word: "風井我"})
	if !v.Handled || v.Commit != "風井我" || v.Text() != "" {
		t.Fatalf("another text: %+v", v)
	}
	if st := s.learning(); st.Bi["風\t井"] == 0 {
		t.Fatalf("not learned as sent: %v", st.Bi)
	}
	if st := fzLearning(t, s); len(st.Readings) != 0 || len(st.Picked) != 0 || s.composing() {
		t.Fatalf("learned as picks: readings %v picked %v preedit %+v", st.Readings, st.Picked, v.Preedit)
	}
}

// What cannot be sent as shown is not sent: the host commits as before.
func TestCommitShownRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(s *sessionBox)
		text  string
	}{
		"a character the reading cannot be": {func(*sessionBox) {}, "風景你"},
		"another length":                    {func(*sessionBox) {}, "風景"},
		"a word picked":                     {func(s *sessionBox) { s.send(proto.Request{Type: proto.Fix, To: 0, Length: 2, Word: "風景"}) }, "風井我"},
	} {
		t.Run(name, func(t *testing.T) {
			s := shownSession(t)
			c.setup(s)
			if name == "a word picked" && fzStyled(s.last, proto.StyleLocked) != "風景" {
				t.Fatal("fixture: the word was not fixed")
			}
			v := s.send(proto.Request{Type: proto.Commit, Word: c.text})
			if v.Handled || v.Commit != "" || v.Text() == "" {
				t.Fatalf("%+v", v)
			}
			if st := symbolStore(s); len(st.Bi) != 0 {
				t.Fatalf("learned %v", st.Bi)
			}
			if v := s.send(proto.Request{Type: proto.Commit}); v.Commit == "" {
				t.Fatalf("plain commit after: %+v", v)
			}
		})
	}
}
