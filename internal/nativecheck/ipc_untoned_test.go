//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestTonelessOffKeepsReplacingInitials(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, 0)
	if snap := s.bare("ㄋㄧㄏ"); snap.Text() != "ㄏㄧ" {
		t.Fatalf("關閉時新聲母照舊取代舊聲母：%q", snap.Text())
	}
}

func TestTonelessSplitsAtNextInitial(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	if snap := s.bare("ㄋㄧㄏㄠ"); snap.Text() != "你ㄏㄠ" {
		t.Fatalf("ㄏ 接不上 ㄋㄧ，ㄋㄧ 不打聲調就完成：%q", snap.Text())
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好" {
		t.Fatalf("Enter 時未打完的 ㄏㄠ 也不打聲調就完成：%q", snap.Commit)
	}
}

func TestTonelessToneIsHardConstraint(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄋㄧˋㄏㄠ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "逆好" && snap.Commit != "逆號" {
		t.Fatalf("有打聲調的 ㄋㄧˋ 只能是逆：%q", snap.Commit)
	}
}

func TestTonelessSegmentationAndToneFix(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄒㄧㄢㄗㄞ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "現在" {
		t.Fatalf("ㄒㄧㄢ ㄗㄞ：%q", snap.Commit)
	}
	// ㄒㄧㄢ 照最長的音節讀；要西安就在 ㄒㄧ 後面補聲調（空白是一聲），那個音節就固定了。
	s.bare("ㄒㄧㄢ")
	if snap := s.key(proto.KeyEnter); snap.Commit == "西安" {
		t.Fatalf("ㄒㄧㄢ 是一個音節：%q", snap.Commit)
	}
	s.bare("ㄒㄧ ㄢ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "西安" {
		t.Fatalf("補了一聲的 ㄒㄧ 後面接 ㄢ：%q", snap.Commit)
	}
}

func TestTonelessIncompleteSyllableStillReplaced(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	// ㄋ 自己不是音節：照原本的規則，ㄏ 取代 ㄋ（打錯聲母可以直接改）。
	if snap := s.bare("ㄋㄏㄠ"); snap.Text() != "ㄏㄠ" {
		t.Fatalf("不完整的音節照舊取代：%q", snap.Text())
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "好" {
		t.Fatalf("Enter：%q", snap.Commit)
	}
}

func TestTonelessSpaceIsFirstTone(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄒㄧㄢ ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "先" {
		t.Fatalf("沒打完的音節按空白是一聲：%q", snap.Commit)
	}
}

func TestTonelessCandidatesMixTones(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄏㄨㄟㄧ")
	snap := s.key(proto.KeyDown) // 先把未打完的 ㄧ 完成，再開候選
	if snap.Candidates == nil {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	got := map[string]bool{}
	for _, it := range snap.Candidates.Items {
		got[it.Text] = true
	}
	if !got["會議"] && !got["議"] {
		t.Fatalf("候選：%+v", snap.Candidates.Items)
	}
	s.key(proto.KeyEscape)
	s.key(proto.KeyHome)
	snap = s.key(proto.KeyDown)
	got = map[string]bool{}
	for _, it := range snap.Candidates.Items {
		got[it.Text] = true
	}
	if !got["會議"] || !got["回憶"] {
		t.Fatalf("不同聲調的詞都在候選裡：%+v", snap.Candidates.Items)
	}
}

func TestTonelessPunctuationFinishesSyllable(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄋㄧㄏㄠ")
	s.key("<") // Shift＋, 是「，」
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好，" {
		t.Fatalf("標點之前 ㄏㄠ 完成，不留成注音：%q", snap.Commit)
	}
}

func TestTonelessDisablesMixedInput(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional|ipcMixedInput)
	s.bare("ㄋㄧㄏㄠ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好" {
		t.Fatalf("開著混打的設定也照注音：%q", snap.Commit)
	}
}

// 選字後讀取服務實際寫出的個人檔，包含沒有還原讀音的修正詞與手選紀錄。
type tonelessLearning struct {
	Format         int
	Readings       map[string]bool
	Picked         map[string][]string
	Corrections    map[string]struct{ Word, Reading string }
	Rejects        map[string]int
	Uni            map[string]float64
	EvidenceByWord map[string]json.RawMessage
}

func tonelessStore(t *testing.T, s *sessionBox) tonelessLearning {
	t.Helper()
	s.engine.advance(s.engine.conn)
	raw, err := os.ReadFile(s.engine.user)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(string(raw), zhuyin.UntonedMark) {
		t.Fatalf("個人資料不能有沒打聲調的記號：%s", raw)
	}
	var st tonelessLearning
	if err := json.Unmarshal(raw, &st); err != nil || st.Format != 8 {
		t.Fatalf("讀取個人檔格式 %d：%v", st.Format, err)
	}
	return st
}

func TestTonelessLearnsLexiconReading(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄨㄛㄇㄣ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "我們" {
		t.Fatalf("ㄨㄛ ㄇㄣ：%q", snap.Commit)
	}
	if st := tonelessStore(t, s); len(st.EvidenceByWord["我們"]) == 0 {
		t.Fatalf("沒有記錄我們：%v", st.EvidenceByWord)
	}
}

// 選一次就學到（同 RIME 的使用者詞典）：學習與修正紀錄收詞庫讀音，下次不打聲調也照選過的出。
func TestTonelessPickIsLearnedWithLexiconReading(t *testing.T) {
	t.Run("標準", func(t *testing.T) { testTonelessPick(t, 0, "cjou") })
	t.Run("倚天", func(t *testing.T) { testTonelessPick(t, ipcEtenLayout, "hxqe") })
}

// keys 是各排列的 ㄏㄨㄟㄧ。
func testTonelessPick(t *testing.T, flags int, keys string) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional|flags)
	s.typeKeys(keys)
	if snap := s.key(proto.KeyEnter); snap.Commit != "會議" {
		t.Fatalf("沒選過時照詞頻：%q", snap.Commit)
	}
	s.typeKeys(keys)
	s.key(proto.KeyHome)
	s.key(proto.KeyDown)
	pickText(t, s, "回憶")
	if s.key(proto.KeyEnter).Commit != "回憶" {
		t.Fatal("選回憶")
	}
	st := tonelessStore(t, s)
	if !st.Readings["回憶\tㄏㄨㄟˊ ㄧˋ"] {
		t.Fatalf("手選的讀音是詞庫讀音：%v", st.Readings)
	}
	s.typeKeys(keys)
	if snap := s.key(proto.KeyEnter); snap.Commit != "回憶" {
		t.Fatalf("選過之後不打聲調也出回憶：%q", snap.Commit)
	}
}

// 只有修正讀音的詞「你號」由 uni 決定是否勝過「你好」。
func niHaoCorrection(t *testing.T, toneless bool, uni float64) *sessionBox {
	t.Helper()
	return openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Toneless()
		lex.Add(lexicon.Entry{Surface: "你號", Reading: zhuyin.ParseReading("ㄋㄧˇ ㄏㄠˋ"), PRW: 1, Correction: true})
		sys.SetUni("你號", uni)
		return lex, sys
	}, toneOption(toneless))
}

func correctedNiHao(snap proto.Snapshot) bool {
	return slices.ContainsFunc(snap.Preedit, func(g proto.Segment) bool { return g.Text == "你號" && g.Style == proto.StyleCorrected })
}

// 路徑上的詞是自動修正詞條（「你號」只有修正讀音），提交時換不回詞庫讀音，那段音節仍帶記號。
// 包在裡面的手選（「號」）與被推翻的自動修正（選「你」推翻「你號」）都不能把帶記號的讀音寫進個人資料。
// 修正前：Readings 有「號\tㄏㄠ?」、Picked 有「ㄏㄠ?」；Rejects 有「你號\tㄋㄧ? ㄏㄠ?」。
func TestTonelessUnresolvedReadingIsNotLearned(t *testing.T) {
	for _, tc := range []struct {
		name   string
		uni    float64
		move   string
		pick   string
		shown  string
		reject bool
	}{
		{"包住手選的修正詞", 1e-3, proto.KeyLeft, "號", "你好", false},
		{"推翻自動修正", 5e-2, proto.KeyHome, "你", "你號", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := niHaoCorrection(t, true, tc.uni)
			s.bare("ㄋㄧㄏㄠ")
			before := s.key(tc.move)
			if before.Text() != tc.shown || correctedNiHao(before) != tc.reject {
				t.Fatalf("選字前顯示 %v", before.Preedit)
			}
			s.key(proto.KeyDown)
			if snap := pickText(t, s, tc.pick); !correctedNiHao(snap) {
				t.Fatalf("前提：修正詞包住手選：%+v", snap.Preedit)
			}
			if c := s.key(proto.KeyEnter).Commit; c != "你號" {
				t.Fatalf("送出 %q", c)
			}
			st := tonelessStore(t, s)
			if rejected := st.Rejects["你號\tㄋㄧˇ ㄏㄠˋ"] > 0; rejected != tc.reject {
				t.Fatalf("推翻自動修正應為 %v，紀錄 %v", tc.reject, st.Rejects)
			}
		})
	}
}

// 包住手選的詞換不回詞庫讀音時，手選本身用它自己的詞庫讀音照樣學到（跟打聲調時一樣記個人讀音、單字手選與更正）；
// 包住它的修正詞讀音不明，仍不學。修正前（cf5371a）手選完全不學。
func TestTonelessEnclosedPickUsesItsOwnReading(t *testing.T) {
	s := niHaoCorrection(t, true, 1e-3)
	s.bare("ㄋㄧㄏㄠ")
	s.key(proto.KeyLeft)
	s.key(proto.KeyDown)
	snap := pickText(t, s, "號")
	if !correctedNiHao(snap) {
		t.Fatalf("前提：修正詞包住手選：%+v", snap.Preedit)
	}
	if c := s.key(proto.KeyEnter).Commit; c != "你號" {
		t.Fatalf("送出 %q", c)
	}
	st := tonelessStore(t, s)
	if !st.Readings["號\tㄏㄠˋ"] {
		t.Errorf("手選的個人讀音：%v", st.Readings)
	}
	if !slices.Contains(st.Picked["ㄏㄠˋ"], "號") {
		t.Errorf("單字手選：%v", st.Picked)
	}
	found := false
	for _, c := range st.Corrections {
		found = found || c.Word == "號" && c.Reading == "ㄏㄠˋ"
	}
	if !found {
		t.Errorf("手選的更正：%v", st.Corrections)
	}
	if st.Uni["你號"] != 0 {
		t.Errorf("讀音不明的修正詞不學：%v", st.Uni)
	}
}

// 推翻同一個自動修正兩次就停用它（RejectsToDisable）。聲調選填時拒絕次數要記在修正詞條自己的讀音上：
// 修正前（cf5371a）選「你好」記在「你號\tㄋㄧˇ ㄏㄠˇ」、選「你」不計，第三次照樣顯示自動修正。打聲調時行為不變。
func TestTonelessRejectingAutoCorrectionTwiceDisablesIt(t *testing.T) {
	for _, tc := range []struct {
		name     string
		toneless bool
		typed    string
		pick     string
	}{
		{"打聲調選你", false, "ㄋㄧˇㄏㄠˋ", "你"},
		{"不打聲調選你", true, "ㄋㄧㄏㄠ", "你"},
		{"不打聲調選你好", true, "ㄋㄧㄏㄠ", "你好"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := niHaoCorrection(t, tc.toneless, 5e-2)
			for round := range 2 {
				s.bare(tc.typed)
				if snap := s.key(proto.KeyHome); !correctedNiHao(snap) {
					t.Fatalf("第 %d 次：前提是顯示自動修正：%+v", round+1, snap.Preedit)
				}
				s.key(proto.KeyDown)
				pickText(t, s, tc.pick)
				s.key(proto.KeyEnter)
			}
			if st := tonelessStore(t, s); st.Rejects["你號\tㄋㄧˇ ㄏㄠˋ"] != 2 {
				t.Errorf("拒絕次數記在修正讀音上：%v", st.Rejects)
			}
			s.bare(tc.typed)
			if snap := s.key(proto.KeyHome); correctedNiHao(snap) {
				t.Fatalf("推翻兩次後應停用：%+v", snap.Preedit)
			}
		})
	}
}

// 聲調選填停用混打，只保留「我的詞彙」裡的英文詞（負責人決定）：一串注音鍵恰好是使用者加的英文詞時，
// 接空白、Enter 或標點照字面送出。沒加的英文、打到一半、退格改過的都照注音。
func TestTonelessKeepsVocabEnglish(t *testing.T) {
	for _, tc := range []struct{ keys, commit string }{
		{"ls ", "ls "},
		{"ls", "ls"},
		{"kubectl ", "kubectl "},
		{"git-lfs ", "git-lfs "},
		{"ipv6 ", "ipv6 "}, // 英文詞裡的聲調鍵
		{"ls<", "ls，"},
		{"ji3ls ", "我ls "},
	} {
		s := englishVocabSession(t, ipcToneOptional|ipcMixedInput, "ls", "kubectl", "git-lfs", "ipv6")
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.commit {
			t.Errorf("%q 送出 %q，要 %q", tc.keys, got, tc.commit)
		}
	}
	for _, tc := range []struct{ keys string }{{"hello "}, {"lsx\b "}, {"l s "}} {
		s := englishVocabSession(t, ipcToneOptional|ipcMixedInput, "ls")
		for _, k := range tc.keys {
			if k == '\b' {
				s.key(proto.KeyBackspace)
				continue
			}
			s.key(string(k))
		}
		if got := s.key(proto.KeyEnter).Commit; got == "ls " || got == "hello " {
			t.Errorf("%q 不是加過的英文詞，照注音：%q", tc.keys, got)
		}
	}
	s := englishVocabSession(t, ipcToneOptional|ipcMixedInput)
	s.typeKeys("ls ")
	if got := s.key(proto.KeyEnter).Commit; got == "ls " {
		t.Errorf("沒加英文詞時照注音：%q", got)
	}
}

// 負責人 2026-10-22：聲調選填時組字中的 ' 只切音節、不出頓號；沒有組字時照舊是頓號；關閉時照舊。
func TestTonelessQuoteSeparatesSyllables(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	s.bare("ㄒㄧ")
	if snap := s.key("'"); !snap.Handled || snap.Text() != "西" {
		t.Fatalf("' 把 ㄒㄧ 不打聲調完成：%q", snap.Text())
	}
	s.bare("ㄢ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "西安" {
		t.Fatalf("ㄒㄧ'ㄢ：%q", snap.Commit)
	}
	// 剛打完聲調、沒有未打完的注音：已經是音節邊界，' 什麼都不做，不多出頓號。
	s.bare("ㄋㄧˇ")
	if snap := s.key("'"); !snap.Handled || snap.Text() != "你" {
		t.Fatalf("聲調之後的 '：%q", snap.Text())
	}
	// 注音還不是完整音節（ㄅ）：不完成、不出頓號，接著打的注音照常。
	s.bare("ㄏ")
	if snap := s.key("'"); snap.Text() != "你ㄏ" {
		t.Fatalf("不完整音節的 '：%q", snap.Text())
	}
	s.bare("ㄠ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好" {
		t.Fatalf("送出：%q", snap.Commit)
	}
	// 沒有組字時照舊是頓號。
	if snap := s.key("'"); !snap.Handled || snap.Text() != "、" {
		t.Fatalf("沒有組字時 ' 是頓號：%q", snap.Text())
	}
	s.key(proto.KeyEnter)
	// 候選開著時 ' 照舊被候選窗吃掉，不切音節。
	s.bare("ㄏㄨㄟㄧ")
	s.key(proto.KeyDown)
	if snap := s.key("'"); snap.Candidates == nil {
		t.Fatal("候選開著時 ' 不關候選")
	}
	// 關閉聲調選填：組字中的 ' 照舊是頓號。
	off := openBox(t, sessiontest.Toneless, 0)
	off.bare("ㄋㄧˇ")
	off.key("'")
	if snap := off.key(proto.KeyEnter); snap.Commit != "你、" {
		t.Fatalf("關閉時 ' 是頓號：%q", snap.Commit)
	}
}

// #467：倚天和大千都是一鍵一符號，斷音看實際打的注音。倚天的 ' 仍是 ㄘ。
func TestTonelessETen(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"nehz", "你好"},
		{"ne3hz3", "你好"},
		{"ne2hz3", "泥好"},
		{"ce8 ", "先"},
		{"ce 8", "西安"},
		{"ce8;i", "現在"},
		{"nehz\\", "你好、"},
	} {
		s := openBox(t, sessiontest.Toneless, ipcToneOptional|ipcEtenLayout|ipcMixedInput)
		s.typeKeys(tc.keys)
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("倚天 %q 送出 %q，要 %q", tc.keys, got, tc.want)
		}
	}
	for _, keys := range []string{"xo'3=4", "xo3'3=4"} {
		s := openBox(t, sessiontest.ETen, ipcToneOptional|ipcEtenLayout)
		s.typeKeys(keys)
		if got := s.key(proto.KeyEnter).Commit; got != "我此二" {
			t.Errorf("倚天 %q 的 ' 和 = 應保留注音，得到 %q", keys, got)
		}
	}
}

func TestTonelessETenVocabBoundary(t *testing.T) {
	s := englishVocabSession(t, ipcToneOptional|ipcEtenLayout, "xo")
	s.typeKeys("xo'")
	if strings.HasPrefix(s.last.Text(), "xo") || !strings.HasSuffix(s.last.Text(), "ㄘ") {
		t.Fatalf("倚天的 ' 不應當成標點結束英文詞：%q", s.last.Text())
	}
}

// 直接讓桌面服務讀設定檔，核對外殼取得的狀態與送出的字。
func TestIPCHostETenTonelessHalfwidth(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"keyboard_layout":"eten","toneless":true,"shift_symbol_halfwidth":true,"all_symbols_halfwidth":true}`))
	h := runHost(t, nativeHost(t), root, sessionData(t, sessiontest.Toneless))
	open := h.op("open")
	if open.Info["toneless"] != "true" || !strings.Contains(open.Info["idle_keys"], "'") {
		t.Fatalf("倚天不靠 ' 切字，所有符號打半形時也能省略聲調：%v", open.Info)
	}
	if got := h.keys(open.Session, "n", "e", "h", "z", "Enter").Commit; got != "你好" {
		t.Fatalf("倚天所有符號打半形時送出 %q", got)
	}
	h.op("drain")
	h.wait()
}

func TestTonelessDisabledOnHsu(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional|ipcHsuLayout)
	for _, r := range "ㄋㄧㄏ" {
		s.key(string([]rune(layout.Hsu.Keys(zhuyin.Syllable(string(r))))[0]))
	}
	if strings.Contains(s.last.Text(), "你") {
		t.Errorf("許氏不打聲調不生效：%q", s.last.Text())
	}
}

func TestTonelessDisplaysWithoutMark(t *testing.T) {
	s := openBox(t, sessiontest.Toneless, ipcToneOptional)
	// ㄈㄧㄠ 是音節表內的音節，但這份詞庫沒有字：原樣留下，不顯示內部記號。
	snap := s.bare("ㄈㄧㄠㄋㄧ")
	if strings.ContainsRune(snap.Text(), zhuyin.UntonedMark) {
		t.Fatalf("畫面不顯示記號：%q", snap.Text())
	}
	snap = s.key(proto.KeyEnter)
	if strings.ContainsRune(snap.Commit, zhuyin.UntonedMark) || !strings.HasSuffix(snap.Commit, "你") {
		t.Fatalf("送出：%q", snap.Commit)
	}
}
