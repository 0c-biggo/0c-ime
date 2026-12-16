//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestMixedEnglishLearnsOnlyCommittedIndependentWords(t *testing.T) {
	data := sessionData(t, sessiontest.Basic)
	user := filepath.Join(t.TempDir(), "user.json")
	const flags = ipcMixedInput | ipcDailyClock
	if !t.Run("學習", func(t *testing.T) {
		s := startDataBox(t, data, user, flags, false)
		for i := 0; i < 20; i++ {
			s.typeKeys("newWidget_52")
			s.send(proto.Request{Type: proto.Candidates})
			s.send(proto.Request{Type: proto.Close})
		}
		if len(s.englishRecords().English) != 0 {
			t.Fatal("typing/redraw learned before commit")
		}
		s.send(proto.Request{Type: proto.Cancel})
		for day := range 2 {
			if day > 0 {
				s.engine.advance(s.engine.conn)
			}
			for j := 0; j < 2; j++ {
				s.typeKeys("newWidget_52 newWidget_52")
				s.key(proto.KeyEnter)
			}
		}
		// 等到接受建議後才觸發存檔，讓兩次自行輸入與 Tab 發生在同一天。
		s.typeKeys("newW")
		if s.last.SuggestionEdit == nil || s.last.SuggestionEdit.Text != "newWidget_52" {
			t.Fatalf("confirmed identifier not suggested: %+v", s.last)
		}
		s.key(proto.KeyTab)
		s.key(" ")
		s.key(proto.KeyEnter)
		st := s.englishRecords()
		if !st.known("newWidget_52") {
			t.Fatalf("independent input did not learn: %+v", st.English)
		}
		if st.Uni["newWidget_52"] != 0 {
			t.Fatal("English leaked into Chinese store")
		}
		e := st.English["newwidget_52"]
		if e.DayConfirmed != 2 {
			t.Fatalf("assistance independently confirmed: %+v", e)
		}
	}) {
		return
	}
	s := startDataBox(t, data, user, flags, false)
	s.typeKeys("newW")
	if s.last.SuggestionEdit == nil || s.last.SuggestionEdit.Text != "newWidget_52" {
		t.Fatal("restart lost confirmed suggestion")
	}
}

func TestMixedEnglishAssistedOriginsSurviveCursorEdits(t *testing.T) {
	for _, edit := range []string{"unchanged", "cursor", "delete", "undo"} {
		t.Run(edit, func(t *testing.T) {
			s := mixedSession(t)
			s.typeKeys("recieve")
			s.key(proto.KeyTab)
			switch edit {
			case "cursor":
				s.send(proto.Request{Type: proto.Cursor, To: 0})
				s.typeKeys("ji3")
				s.send(proto.Request{Type: proto.Cursor, To: utf8.RuneCountInString(s.last.Text())})
			case "delete":
				s.key(" ")
				s.key(proto.KeyBackspace)
				s.key(proto.KeyBackspace)
			case "undo":
				s.key(proto.KeyEscape)
			}
			s.typeKeys(" ji3") // 在句子裡才學（#328）
			s.key(proto.KeyEnter)
			if edit == "undo" {
				e := s.englishRecords().English["recieve"]
				if e.Confirmed != 1 || !e.Suspicious {
					t.Fatalf("raw undo should count with typo barrier: %+v", e)
				}
			} else if len(s.englishRecords().English) != 0 {
				t.Fatalf("edited assisted word confirmed: %+v", s.englishRecords().English)
			}
		})
	}
}

func TestMixedEnglishCancelPrivacyPauseAndURLsLeaveNoEvidence(t *testing.T) {
	for _, mode := range []string{"cancel", "private", "pause", "resume", "symbol", "url", "path", "off"} {
		t.Run(mode, func(t *testing.T) {
			flags := ipcMixedInput
			if mode == "off" {
				flags = 0
			}
			s := openBox(t, sessiontest.Basic, flags)
			text := "newWidget_52"
			switch mode {
			case "private":
				s.send(proto.Request{Type: proto.Key, Key: "n", Private: true})
				text = "ewWidget_52"
			case "pause", "resume":
				s.send(proto.Request{Type: proto.Pause, On: true})
			case "symbol":
				s.send(proto.Request{Type: proto.Symbol, Symbol: text})
				text = ""
			case "url":
				text = "https://example.com/a?q=1"
			case "path":
				text = "C:\\Users\\kevin"

			}
			s.typeKeys(text)
			if mode == "resume" {
				s.send(proto.Request{Type: proto.Pause, On: false})
			}
			if mode == "cancel" {
				s.send(proto.Request{Type: proto.Cancel})
			} else {
				s.key(proto.KeyEnter)
			}
			if len(s.englishRecords().English) != 0 {
				t.Fatalf("%s learned: %+v", mode, s.englishRecords().English)
			}
		})
	}
}

func TestMixedEnglishPrivateQueriesCannotExposePersonalNames(t *testing.T) {
	s := mixedDays(t)
	for day := range 3 {
		if day > 0 {
			s.engine.advance(s.engine.conn)
		}
		s.typeKeys("newWidget_52 ji3")
		s.key(proto.KeyEnter)
	}
	if !s.englishRecords().known("newWidget_52") {
		t.Fatal("fixture did not promote")
	}
	s.send(proto.Request{Type: proto.Key, Key: "n", Private: true})
	s.typeKeys("ewW")
	if snap := s.last; snap.SuggestionEdit != nil && snap.SuggestionEdit.Text == "newWidget_52" {
		t.Fatal("private field exposed personal identifier")
	}
	s.send(proto.Request{Type: proto.Candidates})
	for _, item := range snapCandidates(s.last) {
		if item == "newWidget_52" {
			t.Fatal("private candidates exposed personal identifier")
		}
	}
	s.send(proto.Request{Type: proto.Cancel})
	s.typeKeys("newW")
	s.send(proto.Request{Type: proto.Candidates})
	if s.last.Candidates == nil {
		t.Fatal("fixture did not open candidates")
	}
	s.send(proto.Request{Type: proto.Page, Index: 0, Private: true})
	if s.last.Candidates != nil {
		t.Fatal("open personal candidates crossed into private state")
	}
	s.send(proto.Request{Type: proto.Cancel})
	s.typeKeys("newW")
	s.send(proto.Request{Type: proto.Candidates})
	s.send(proto.Request{Type: proto.Forget, Word: "newWidget_52"})
	for _, item := range snapCandidates(s.last) {
		if item == "newWidget_52" {
			t.Fatal("open candidates retained forgotten personal word")
		}
	}
}

func TestMixedEnglishEditsForgetAndExplicitRecovery(t *testing.T) {
	s := mixedDays(t)
	s.typeKeys("newWidget_52")
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	s.typeKeys("extra")
	s.key(proto.KeyEnd)
	s.typeKeys(" ji3") // 在句子裡（#328）
	s.key(proto.KeyEnter)
	st := s.englishRecords()
	if _, ok := st.English["newwidget_52"]; ok {
		t.Fatal("replaced spelling kept positive evidence")
	}
	if e := st.English["extranewwidget_52"]; e.Confirmed != 1 {
		t.Fatalf("final edited word missing: %+v", st.English)
	}
	for day := range 3 {
		if day > 0 {
			s.engine.advance(s.engine.conn)
		}
		s.typeKeys("newWidget_52 ji3")
		s.key(proto.KeyEnter)
	}
	s.send(proto.Request{Type: proto.Forget, Word: "newWidget_52"})
	for range 3 {
		s.engine.advance(s.engine.conn)
		s.typeKeys("newWidget_52 ji3")
		s.key(proto.KeyEnter)
	}
	st = s.englishRecords()
	if st.known("newWidget_52") || !st.Tombstones["newwidget_52"] {
		t.Fatal("passive input undid forget")
	}
	s.typeKeys("newWidget_52")
	s.send(proto.Request{Type: proto.Candidates})
	s.send(proto.Request{Type: proto.Select, Index: 0})
	s.typeKeys(" ji3")
	s.key(proto.KeyEnter)
	st = s.englishRecords()
	if st.Tombstones["newwidget_52"] || st.known("newWidget_52") {
		t.Fatal("explicit selection must restart, not skip, confirmation")
	}
	s.typeKeys("newWidget_52 ji3")
	s.key(proto.KeyEnter)
	s.typeKeys("newWidget_52 ji3")
	s.key(proto.KeyEnter)
	if !s.englishRecords().known("newWidget_52") {
		t.Fatal("explicit recovery never promoted")
	}
}
