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

// 使用者選回模型換掉的原句：送出那一句，當成手選學起來，下次直接出現。沒標明是使用者選的就只算一般送出。
func TestCommitShownPicked(t *testing.T) {
	for _, picked := range []bool{false, true} {
		s := modelBox(t, sessiontest.Basic, 0, rankModel{Bonus: map[string]float64{"井": 8}})
		again := func() proto.Snapshot { s.reading("ㄨㄛˇ"); return s.reading("ㄐㄧㄥˇ") }
		if v := again(); v.Text() != "我井" {
			t.Fatalf("fixture: the model should win, got %q", v.Text())
		}
		// 讀音對不上時不送出，也不鎖字。
		if v := s.send(proto.Request{Type: proto.Commit, Word: "我想", On: picked}); v.Handled || v.Commit != "" || v.Text() != "我井" || fzStyled(v, proto.StyleLocked) != "" {
			t.Fatalf("refused: %+v", v)
		}
		if v := s.send(proto.Request{Type: proto.Commit, Word: "我景", On: picked}); !v.Handled || v.Commit != "我景" || v.Text() != "" {
			t.Fatalf("picked %v: %+v", picked, v)
		}
		if st := fzLearning(t, s); (len(st.Picked) != 0) != picked {
			t.Fatalf("picked %v, learned as picks: %v", picked, st.Picked)
		}
		if v := again(); picked && v.Text() != "我景" {
			t.Fatalf("typed again: %q", v.Text())
		}
	}
}

// 拼音不打聲調時，字母要到送出才收成音節：點畫面上的句子（或原句）也要送得出去。
func TestCommitShownPinyin(t *testing.T) {
	for _, picked := range []bool{false, true} {
		s := openBox(t, sessiontest.Pinyin, ipcPinyinLayout|ipcToneOptional)
		for range 2 {
			s.typeKeys("nihaoshijie")
			if v := s.send(proto.Request{Type: proto.Commit, Word: "你好世界", On: picked}); !v.Handled || v.Commit != "你好世界" || v.Text() != "" {
				t.Fatalf("picked %v: %+v", picked, v)
			}
		}
		s.typeKeys("nihao")
		if v := s.send(proto.Request{Type: proto.Commit, Word: "世界", On: picked}); v.Handled || v.Commit != "" || v.Text() == "" {
			t.Fatalf("refused, picked %v: %+v", picked, v)
		}
	}
	s := openBox(t, sessiontest.Pinyin, ipcPinyinLayout|ipcToneOptional)
	if v := s.send(proto.Request{Type: proto.Commit, Word: "你好"}); v.Handled || v.Commit != "" {
		t.Fatalf("nothing typed: %+v", v)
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
