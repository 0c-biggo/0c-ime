//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func (s *touchProbe) state(name string) string {
	return s.query("observe\t" + name + "\t")
}

func TestETenMixedInputEnabled(t *testing.T) {
	s := openProbe(t, sessiontest.ETen, "s\t1\t2")

	s.typeKeys("xo")
	if s.state("latin") != "xo" {
		t.Fatalf("倚天排列走混打暫存：%q", s.state("latin"))
	}
	s.typeKeys("3")
	// 混打照常（#158）：空白輸入空白，選字改按 ↓。
	if snap := s.key(" "); snap.Candidates != nil || snap.Text() != "我 " {
		t.Fatalf("倚天混打，空白輸入空白：%+v", snap)
	}
	s.key(proto.KeyEscape)
	s = openProbe(t, sessiontest.ETen, "s\t1\t2")

	if snap := s.typeKeys("/4"); snap.Text() != "是" {
		t.Fatalf("倚天混打，/4 是「是」：%+v", snap)
	}
	if s.state("mixed") != "1" {
		t.Fatal("倚天排列下 mixedInput() 應為 true")
	}
}

// #170 後續：倚天標點聲母一聲、數字韻母接標點聲母、英數詞聲調在中間，C 核心與 Go 同判斷。
func TestETenMixedPunctInitialAndAlnum(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{". f84", "吃飯"},
		{"; lez4", "資料"},
		{"d0384,83/4", "檔案展示"},
		{"x264", "x264"},
		{"x265", "x265"},
		{"x2", "無"},
		{". ", "吃"},
		{", ", "之"},
		{"; ", "資"},
		{"/ ", "詩"},
		{"' ", "疵"},
		{", e ", "之一"},
		{", e4", "之意"},
		{"04,10", "04,10"},
	} {
		s := openProbe(t, sessiontest.ETenMixed, "s\t1\t2")
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("倚天 %q：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// a 單打是 ㄘ 也可能是 ㄟ：音節格兩種讀音都有，前後文支持「欸你好」時解成欸，顯示不標示修正、讀音寫回 ㄟˋ，
// 學習記在 ㄟˋ 底下；候選裡也選得到「欸」。
func TestHsuAmbiguousKeyFollowsContext(t *testing.T) {
	s := openProbe(t, sessiontest.Hsu, "s\t2\t0")
	snap := s.typeKeys("aj")
	if snap.Text() != "次" {
		t.Fatalf("aj 預設讀音 ㄘˋ：%q", snap.Text())
	}
	snap = s.typeKeys("nefhwf")
	if snap.Text() != "欸你好" {
		t.Fatalf("前後文支持時 aj 解成「欸」：%q", snap.Text())
	}
	for _, seg := range snap.Preedit {
		if seg.Style == proto.StyleCorrected {
			t.Errorf("許氏的歧義讀音不是近音，不可標示修正：%+v", snap.Preedit)
		}
	}
	if s.Syls[0] != "ㄟˋ" {
		t.Errorf("挑中的讀音應寫回組字：%v", s.Syls)
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "欸你好" {
		t.Fatalf("送出 %q", snap.Commit)
	}

	// 單打 aj 開候選：次、此之外也有「欸」，選了就是 ㄟˋ。
	s = openProbe(t, sessiontest.Hsu, "s\t2\t0")
	s.typeKeys("aj")
	s.key(proto.KeyDown)
	idx := -1
	for i, c := range s.last.Candidates.Items {
		if c.Text == "欸" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("候選應有「欸」：%v", snapCandidates(s.last))
	}
	s.send(proto.Request{Type: proto.Select, Index: idx})
	snap = s.last
	if snap.Text() != "欸" || s.Syls[0] != "ㄟˋ" {
		t.Errorf("選「欸」後應為 欸／ㄟˋ：%q %v", snap.Text(), s.Syls)
	}
	// 選過之後接著打，「欸」不會被換回「次」。
	snap = s.typeKeys("e ")
	if !strings.HasPrefix(snap.Text(), "欸") || s.Syls[0] != "ㄟˋ" {
		t.Errorf("選過的「欸」應保留：%q %v", snap.Text(), s.Syls)
	}
	// 學習記在真正的讀音 ㄟˋ 底下，不會讓標準排列打 ㄘˋ 時冒出「欸」。
	s.key(proto.KeyEnter)
	var st struct {
		Readings map[string]bool
		Picked   map[string][]string
	}
	if err := json.Unmarshal([]byte(s.query("w\t\t")), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Readings["欸\tㄟˋ"] || st.Readings["欸\tㄘˋ"] || !slices.Contains(st.Picked["ㄟˋ"], "欸") || slices.Contains(st.Picked["ㄘˋ"], "欸") {
		t.Errorf("手選的「欸」應記在 ㄟˋ：Readings=%v Picked=%v", st.Readings, st.Picked)
	}
}

// 許氏沒有標點以外的數字鍵：沒在組字時數字、- / 交還應用程式；, . ; 打「，。；」，' \ 是頓號，= 照舊開 Emoji 選單。
// 中英混打設定開著也停用（同倚天），空白在沒有注音時照舊交還應用程式。
func TestHsuIdleKeysAndPunct(t *testing.T) {
	s := openProbe(t, sessiontest.Hsu, "s\t2\t2")
	for _, k := range []string{"1", "3", "4", "6", "7", "0", "-", "/", " ", "A"} {
		if s.key(k).Handled {
			t.Errorf("許氏沒在組字時 %q 應交還應用程式", k)
		}
	}
	if s.state("mixed") != "0" {
		t.Error("許氏下中英混打停用")
	}
	for k, want := range map[string]string{",": "，", ".": "。", ";": "；", "'": "、", "\\": "、"} {
		s := hsuSession(t)
		if snap := s.key(k); !snap.Handled || snap.Text() != want {
			t.Errorf("%q 應打 %q：%q", k, want, snap.Text())
		}
	}
	s = openProbe(t, sessiontest.Hsu, "s\t2\t0")
	if s.key("=").Candidates == nil {
		t.Error("許氏的 = 不是注音鍵，照舊開 Emoji 選單")
	}
	// 組字中的數字照字面留下（同倚天的 5 6）。
	s = openProbe(t, sessiontest.Hsu, "s\t2\t0")
	if snap := s.typeKeys("hnf3"); snap.Text() != "很3" {
		t.Errorf("組字中的 3 照字面：%q", snap.Text())
	}
}
