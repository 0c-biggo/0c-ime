//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func documentWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, x := range []struct {
		w, r string
		p    float64
	}{{"風", "ㄈㄥ", .01}, {"景", "ㄐㄧㄥˇ", .001}, {"井", "ㄐㄧㄥˇ", .01}} {
		lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
		sys.SetUni(x.w, x.p)
	}
	sys.SetBi("風", "景", .9)
	return lex, sys
}

func documentSession(t *testing.T) *sessionBox {
	t.Helper()
	s := openBox(t, documentWords, 0)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}

func documentStore(t *testing.T, s *sessionBox) []byte {
	t.Helper()
	s.engine.advance(s.engine.conn)
	return dataRead(t, filepath.Dir(s.engine.user), "user.json")
}

func contextCommit(s *sessionBox) uint64 {
	s.reading("ㄈㄥ")
	return s.key(proto.KeyEnter).ContextID
}

func TestDocumentContextRequiresConfirmation(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		s := documentSession(t)
		id := contextCommit(s)
		if id == 0 {
			t.Fatal("missing token")
		}
		before := documentStore(t, s)
		if confirm {
			s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
		}
		after := documentStore(t, s)
		if !bytes.Equal(before, after) {
			t.Fatal("context confirmation learned document text")
		}
		want := "井"
		if confirm {
			want = "景"
		}
		if got := s.reading("ㄐㄧㄥˇ").Text(); got != want {
			t.Fatalf("confirmed=%v got %s", confirm, got)
		}
		s.send(proto.Request{Type: proto.Candidates, Length: 1})
		if got := snapCandidates(s.last); len(got) == 0 || got[0] != want {
			t.Fatal("candidate and decode context differ")
		}
	}
}

func TestDocumentContextInvalidationAndIsolation(t *testing.T) {
	for _, action := range []proto.Request{
		{Type: proto.Context}, {Type: proto.Cancel}, {Type: proto.Pause, On: true}, {Type: proto.Key, Key: proto.KeyLeft},
		{Type: proto.Mode, On: false}, {Type: proto.Context, On: true, ContextID: 999}, {Type: proto.Context, Private: true},
	} {
		s := documentSession(t)
		id := contextCommit(s)
		s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
		s.send(action)
		if got := s.reading("ㄐㄧㄥˇ").Text(); got != "井" {
			t.Fatalf("did not clear %+v", action)
		}
		// 尚未確認時也應清掉待確認的末詞，不能讓舊代號生效。
		s = documentSession(t)
		id = contextCommit(s)
		s.send(action)
		s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
		if got := s.reading("ㄐㄧㄥˇ").Text(); got != "井" {
			t.Fatalf("pending token survived %+v", action)
		}
	}
	s := documentSession(t)
	id := contextCommit(s)
	other := &sessionBox{engine: s.engine, id: s.engine.open(proto.ModeZhuyin)}
	other.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	other.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
	if got := other.reading("ㄐㄧㄥˇ").Text(); got != "井" {
		t.Fatal("token crossed session")
	}
	s.reading("ㄐㄧㄥˇ")
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
	if got := s.last.Text(); got != "井" {
		t.Fatal("late confirmation changed in-progress input")
	}
}

func TestDocumentContextDoesNotCrossPunctuationOrPersist(t *testing.T) {
	s := documentSession(t)
	id := contextCommit(s)
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
	s.reading("ㄐㄧㄥˇ")
	s.key("<")
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "景，井" {
		t.Fatal(got)
	}
	s.key(proto.KeyEnter)
	if symbolStore(s).Bi["風\t景"] != 0 {
		t.Fatal("inferred cross-commit learning")
	}
	s.reading("ㄈㄥ")
	s.key("<")
	if snap := s.key(proto.KeyEnter); snap.ContextID != 0 {
		t.Fatal("punctuation left a context token")
	}
	legacy := newSession(t)
	legacy.reading("ㄨㄛˇ")
	if legacy.key(proto.KeyEnter).ContextID != 0 {
		t.Fatal("legacy client changed")
	}
}

func TestDocumentContextSettingOffIgnoresConfirmation(t *testing.T) {
	s := scoringBox(t, documentWords, 0, ipcDocumentContextOff)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	id := contextCommit(s)
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "井" {
		t.Fatalf("前文關閉時仍使用前文：%s", got)
	}
}
