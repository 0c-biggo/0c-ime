//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func pickJing(t *testing.T, s *sessionBox) string {
	t.Helper()
	s.reading("ㄐㄧㄥˇ")
	s.key(proto.KeyDown)
	pickText(t, s, "井")
	return s.key(proto.KeyEnter).Commit
}

// #297：關閉學習的服務照常選字，交接後個人檔仍須逐位元組相同。
func TestNoLearningLeavesPersonalDataUnchanged(t *testing.T) {
	data := sessionData(t, sessiontest.Basic)
	user := filepath.Join(t.TempDir(), "user.json")
	t.Run("seed", func(t *testing.T) {
		s := startDataBox(t, data, user, 0, false)
		s.reading("ㄨㄛˇ")
		s.key(proto.KeyEnter)
	})
	before, err := os.ReadFile(user)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("off", func(t *testing.T) {
		s := startDataBox(t, data, user, ipcNoLearning, false)
		if got := pickJing(t, s); got != "井" {
			t.Fatalf("關閉學習照常送出手選的字：%q", got)
		}
		s.reading("ㄈㄥ ㄐㄧㄥˇ")
		s.key(proto.KeyEnter)
	})
	after, err := os.ReadFile(user)
	if err != nil || string(after) != string(before) {
		t.Fatalf("關閉學習時個人資料被改了：%v\n前 %s\n後 %s", err, before, after)
	}
	s := startDataBox(t, data, user, 0, false)
	pickJing(t, s)
	if s.learning().Uni["井"] == 0 {
		t.Fatal("打開學習後要照常學")
	}
}

func TestNoLearningStillRanksWithLearnedData(t *testing.T) {
	data := sessionData(t, sessiontest.Basic)
	user := filepath.Join(t.TempDir(), "user.json")
	t.Run("learn", func(t *testing.T) {
		s := startDataBox(t, data, user, 0, false)
		if got := s.reading("ㄐㄧㄥˇ").Text(); got != "景" {
			t.Fatalf("前提：系統預設是「景」：%q", got)
		}
		s.send(proto.Request{Type: proto.Cancel})
		pickJing(t, s)
		pickJing(t, s)
		if got := s.reading("ㄐㄧㄥˇ").Text(); got != "井" {
			t.Fatalf("前提：學過以後是「井」：%q", got)
		}
	})
	s := startDataBox(t, data, user, ipcNoLearning, false)
	if got := s.reading("ㄐㄧㄥˇ").Text(); got != "井" {
		t.Fatalf("關閉學習仍用已學到的：%q", got)
	}
}

// 英文自動補字照常列建議，只是送出的英文單字不記；中英混打的英文、選過的注音文也不記。
func TestNoLearningSkipsEnglishWords(t *testing.T) {
	for _, off := range []bool{false, true} {
		var flags int
		if off {
			flags = ipcNoLearning
		}
		s := autocompleteSession(t, flags)

		if snap := s.typeKeys("hel"); snap.Candidates == nil || snap.Candidates.Items[0].Text != "hello" {
			t.Fatalf("關閉 %v：照常列補字建議：%+v", off, snap)
		}
		s.key(proto.KeyEscape)
		for i := 0; i < 3; i++ {
			s.typeKeys("zzqword ")
			s.key(proto.KeyEnter)
		}
		if st := s.englishRecords(); (len(st.English) != 0) == off {
			t.Fatalf("關閉 %v：英文單字紀錄 %+v", off, st.English)
		}
	}
	for _, off := range []bool{false, true} {
		flags := ipcMixedInput
		if off {
			flags |= ipcNoLearning
		}
		s := openBox(t, sessiontest.Basic, flags)

		for i := 0; i < 3; i++ {
			s.typeKeys("newWidget_52 newWidget_52")
			s.key(proto.KeyEnter)
		}
		if st := s.englishRecords(); (len(st.English) != 0) == off {
			t.Fatalf("混打，關閉 %v：英文單字紀錄 %+v", off, st.English)
		}
	}
}

// 「最近」的表情、符號與 = 選單上次的分頁也是打字留下的紀錄，關閉時不記；選了照常插入。
func TestNoLearningSkipsPaletteAndSymbolHistory(t *testing.T) {
	s := paletteSession(t, ipcNoLearning)

	s.key("=")
	s.key(proto.KeyTab)
	if snap := s.key("1"); snap.PersonalChanged || snap.Text()+snap.Commit == "" {
		t.Fatalf("選了顏文字照常插入、不要求存檔：%+v", snap)
	}
	if st := symbolStore(s); st.PaletteTab != "" || len(st.EmojiRecent) != 0 {
		t.Fatalf("%q %v", st.PaletteTab, st.EmojiRecent)
	}

	s = openBox(t, sessiontest.Basic, ipcNoLearning)

	s.press("`", proto.KeyTab, proto.KeyTab, proto.KeyTab, proto.KeyTab) // 圖形
	if snap := pickSymbol(t, s, "※"); snap.PersonalChanged || snap.Text() != "※" {
		t.Fatalf("選了符號照常插入、不要求存檔：%+v", snap)
	}
	if st := symbolStore(s); len(st.SymbolRecent) != 0 {
		t.Fatalf("最近用過的符號不記：%v", st.SymbolRecent)
	}
}
