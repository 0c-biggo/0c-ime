//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestPersonalLabelRequiresRepeatedEvidenceAndPreservesStore(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0")
	s.query("T\t8640000\t")
	s.fixture("legacy_uses", "井")
	learn := func() { s.fixture("manual", "井") }

	learn()
	s.reading("ㄐㄧㄥˇ")
	if got := candidateLabel(t, s.key(proto.KeyDown), "井"); got == proto.CandidatePersonal {
		t.Fatal("one use or legacy Uses must not imply a habit")
	}
	s.key(proto.KeyEscape)
	for i := 0; i < 11; i++ {
		learn()
	}
	before := s.query("w\t\t")
	snapshot := s.key(proto.KeyDown)
	if got := candidateLabel(t, snapshot, "井"); got != proto.CandidatePersonal {
		t.Fatalf("repeated explicit use should be personal, got %q", got)
	}
	after := s.query("w\t\t")
	if before != after || s.store().Format != 8 {
		t.Fatal("displaying labels changed the personal store")
	}
	snapshot = s.send(proto.Request{Type: proto.Pause, On: true})
	if got := candidateLabel(t, snapshot, "井"); got == proto.CandidatePersonal {
		t.Fatal("pausing with the panel open must remove personal labels")
	}
	snapshot = s.send(proto.Request{Type: proto.Pause, On: false})
	if got := candidateLabel(t, snapshot, "井"); got != proto.CandidatePersonal {
		t.Fatal("resuming must restore the current personal label")
	}
	snapshot = s.send(proto.Request{Type: proto.Key, Key: proto.KeyDown, Private: true})
	if got := candidateLabel(t, snapshot, "井"); got == proto.CandidatePersonal {
		t.Fatal("an open panel must remove personal labels on entering sensitive input")
	}
	s.key(proto.KeyEscape)
	snapshot = s.send(proto.Request{Type: proto.Candidates, Length: 1, Private: true})
	if got := candidateLabel(t, snapshot, "井"); got == proto.CandidatePersonal {
		t.Fatal("sensitive input must not reveal a personal usage label")
	}
	s.key(proto.KeyEscape)
	s.query("T\t24192000\t") // 新的一般欄位；舊證據已淡出
	if got := candidateLabel(t, s.key(proto.KeyDown), "井"); got == proto.CandidatePersonal {
		t.Fatal("old evidence must decay out of the personal label")
	}
}

func TestDocumentLabelRequiresConfirmedEnabledContext(t *testing.T) {
	for _, mode := range []string{"confirmed", "unconfirmed", "disabled", "zero-weight", "private", "paused"} {
		t.Run(mode, func(t *testing.T) {
			setup := "s\t0\t0"
			if mode == "disabled" {
				setup = "s-off\t0\t0"
			}
			s := openProbe(t, func() (*lexicon.Mem, *lm.Mem) {
				lex, sys := sessiontest.Basic()
				sys.SetBi("我", "井", .1)
				return lex, sys
			}, setup)
			s.query("weight\t0.1\t")
			s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
			s.reading("ㄨㄛˇ")
			commit := s.key(proto.KeyEnter)
			if mode != "unconfirmed" {
				s.send(proto.Request{Type: proto.Context, On: true, ContextID: commit.ContextID})
			}

			if mode == "zero-weight" {
				s.query("weight\t0\t")
			}
			s.reading("ㄐㄧㄥˇ")
			if mode == "paused" {
				s.send(proto.Request{Type: proto.Pause, On: true})
			}
			snapshot := s.send(proto.Request{Type: proto.Candidates, Length: 1, Private: mode == "private"})
			got := candidateLabel(t, snapshot, "井")
			if (got == proto.CandidateRelated) != (mode == "confirmed") {
				t.Fatalf("%s context got label %q", mode, got)
			}
		})
	}
}

func TestLabelsPreserveNearNotesAndOmitSymbols(t *testing.T) {
	// ㄣ／ㄥ 的近音「景」必須保留讀音註記。
	s := fuzzySession(t, fuzzy.Config{}.With(fuzzy.EnEng, fuzzy.Select), fzWord{"景", "ㄐㄧㄥˇ", 1e-3}, fzWord{"緊", "ㄐㄧㄣˇ", 1e-2})
	s.reading("ㄐㄧㄣˇ")
	item, ok := fzFind(fzList(s, 0, 1), "景")
	if !ok || item.Note != "近音 ㄐㄧㄥˇ" || item.Label != "" {
		t.Fatalf("near-reading note lost or crowded by a label: %+v", item)
	}
	sym := openProbe(t, sessiontest.Basic, "s\t0\t0")
	sym.fixture("literal", "，")
	snap := sym.key(proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatal("no symbol menu")
	}
	for _, it := range snap.Candidates.Items {
		if it.Label != "" {
			t.Fatalf("symbol has usage label: %+v", it)
		}
	}
}

func TestCandidateTitleAfterRawPhoneticPrefix(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t0,1")
	// A missing reading may reach the fallback through restored/edited composition.
	s.fixture("reading", "ㄗㄨˇ") // one syllable displays several runes
	s.fixture("reading", "ㄈㄥ")
	snap := s.key(proto.KeyDown)
	if c := snap.Candidates; c == nil || c.Start != 1 || c.Length != 1 {
		t.Fatalf("range want 1/1, got %+v", c)
	}
	if snap.Candidates.Title != "修改「ㄈㄥ」 · Tab 切換詞長" {
		t.Fatalf("range after multi-rune phonetic prefix: %q (preedit %q)", snap.Candidates.Title, snap.Text())
	}
}
