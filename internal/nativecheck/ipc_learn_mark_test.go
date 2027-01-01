//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// markWords：「是結」會贏過沒有加入的「世傑」，用來驗證加詞後立刻打得出。
func markWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"和", "ㄏㄜˊ", 1e-2}, {"是", "ㄕˋ", 1e-2}, {"世", "ㄕˋ", 4e-5}, {"結", "ㄐㄧㄝˊ", 2e-5}, {"傑", "ㄐㄧㄝˊ", 4e-5},
		{"甲乙", "ㄐㄧㄚˇ ㄧˇ", 1e-6}, {"丙丁", "ㄅㄧㄥˇ ㄉㄧㄥ", 2e-6},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func addMarkWord(t *testing.T, s *sessionBox) {
	t.Helper()
	if r := s.engine.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}}); !r.OK || !r.Changed {
		t.Fatalf("%+v", r)
	}
}

func selectAt(t *testing.T, s *sessionBox, pos int, want string) {
	t.Helper()
	s.send(proto.Request{Type: proto.Cursor, To: pos})
	snap := s.key(proto.KeyDown)
	for i := 0; i < 20 && snap.Candidates != nil; i++ {
		for _, it := range snap.Candidates.Items {
			if it.Text == want {
				s.send(proto.Request{Type: proto.Select, Index: it.ID})
				return
			}
		}
		snap = s.key(proto.KeyTab)
	}
	t.Fatalf("候選裡沒有 %q", want)
}

func TestMarkAndAddWord(t *testing.T) {
	s := openBox(t, markWords, 0)
	s.reading("ㄨㄛˇ ㄏㄜˊ ㄕˋ ㄐㄧㄝˊ")
	selectAt(t, s, 2, "世")
	selectAt(t, s, 3, "傑")
	s.send(proto.Request{Type: proto.Cursor, To: 4})
	s.key(proto.KeyShiftLeft)
	snap := s.key(proto.KeyShiftLeft)
	var marked []string
	for _, g := range snap.Preedit {
		if g.Style == proto.StyleMarked {
			marked = append(marked, g.Text)
		}
	}
	if strings.Join(marked, "") != "世傑" || snap.Cursor.Rune != 2 || !snap.Handled {
		t.Fatalf("標示範圍：%+v", snap)
	}
	if !slices.Contains(snap.Notices, "Enter 加入詞庫：世傑（ㄕˋ ㄐㄧㄝˊ）　Esc 取消") {
		t.Fatalf("標示中附說明與讀音：%v", snap.Notices)
	}
	snap = s.key(proto.KeyEnter)
	if snap.Commit != "" || !snap.VocabChanged || !slices.Contains(snap.Notices, "已加入詞庫：世傑") || snap.Text() != "我和世傑" || snap.Cursor.Rune != 4 {
		t.Fatalf("Enter 加入、不提交、游標回到開始標示的位置：%+v", snap)
	}
	if w := s.engine.vocab(proto.VocabRequest{Op: proto.VocabList, Query: "世傑"}).Words; len(w) != 1 || !slices.Equal(w[0].Readings, []string{"ㄕˋ ㄐㄧㄝˊ"}) || w[0].Source != "compose" {
		t.Fatalf("讀音用使用者打的注音：%+v", w)
	}
	for _, g := range s.key(proto.KeyEnter).Preedit {
		if g.Style == proto.StyleMarked {
			t.Fatal("加入後標示消失")
		}
	}
	// 加入後立刻打得出。
	s.send(proto.Request{Type: proto.Cancel})
	if got := s.reading("ㄕˋ ㄐㄧㄝˊ").Text(); got != "世傑" {
		t.Fatalf("加入後：%q", got)
	}
}

func TestMarkCancelAndOtherKeys(t *testing.T) {
	s := openBox(t, markWords, 0)
	s.reading("ㄨㄛˇ ㄏㄜˊ")
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyEscape); snap.Text() != "我和" || hasMarked(snap) {
		t.Fatalf("Esc 只取消標示、保留組字：%+v", snap)
	}
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyLeft); hasMarked(snap) || snap.Cursor.Rune != 0 {
		t.Fatalf("其他按鍵取消標示後照常處理：%+v", snap)
	}
	if v := s.engine.vocab(proto.VocabRequest{Op: proto.VocabStatus}); v.Count != 0 || v.Stored != 0 {
		t.Fatal("取消不加詞")
	}
	// 沒在組字：交還應用程式（照常選取文字）。
	x := openBox(t, markWords, 0)
	if x.key(proto.KeyShiftLeft).Handled {
		t.Fatal("沒在組字時交還應用程式")
	}
}

func TestMarkRejectsPrivateAndLiterals(t *testing.T) {
	s := openBox(t, markWords, 0)
	s.send(proto.Request{Type: proto.Key, Key: "j", Private: true})
	s.reading("ㄛˇ ㄏㄜˊ")
	s.key(proto.KeyShiftLeft)
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyEnter); !slices.Contains(snap.Notices, "這裡不加入詞庫") || snap.VocabChanged {
		t.Fatalf("私人欄位不加詞：%+v", snap)
	}
}

// 開關打開但候選窗沒開：反悔鍵就是 Delete／⌫，不會漏給應用程式；候選窗開著時 Shift＋←／→ 照左右鍵換頁。
func TestUndoKeyWithoutCandidatesIsOrdinary(t *testing.T) {
	s := openBox(t, markWords, 0)
	s.reading("ㄨㄛˇ ㄏㄜˊ")
	if snap := s.key(proto.KeyShiftBackspace); !snap.Handled || snap.Text() != "我" {
		t.Fatalf("同 ⌫：%+v", snap)
	}
	x := openBox(t, markWords, 0)
	if snap := x.key(proto.KeyShiftBackspace); snap.Handled {
		t.Fatal("沒在組字時同 ⌫，交還應用程式")
	}
	s.reading("ㄏㄜˊ")
	s.key(proto.KeyDown)
	if snap := s.key(proto.KeyShiftLeft); snap.Candidates == nil || hasMarked(snap) {
		t.Fatalf("候選窗開著時同 ←：%+v", snap)
	}
}

// 反悔鍵：自訂詞刪除（可復原），學到的詞忘記，內建詞不動。
func TestUndoKeyInCandidates(t *testing.T) {
	s := openBox(t, markWords, 0)
	addMarkWord(t, s)
	s.reading("ㄕˋ ㄐㄧㄝˊ")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || snap.Candidates.Items[0].Text != "世傑" {
		t.Fatalf("%+v", snap.Candidates)
	}
	snap = s.key(proto.KeyShiftBackspace)
	if !snap.VocabChanged || s.engine.vocab(proto.VocabRequest{Op: proto.VocabList, Query: "世傑"}).Total != 0 || !slices.Contains(snap.Notices, "已從詞庫刪除：世傑（可在設定程式復原）") || snap.Candidates == nil {
		t.Fatalf("刪除自訂詞並重開候選：%+v", snap)
	}
	for _, it := range snap.Candidates.Items {
		if it.Text == "世傑" {
			t.Fatal("刪掉的詞不在候選裡")
		}
	}
	if len(s.engine.vocab(proto.VocabRequest{Op: proto.VocabBatches}).Batches) != 2 {
		t.Fatal("刪除記成可以復原的批次")
	}
	// 內建詞：不動。
	snap = s.key(proto.KeyShiftDelete)
	if snap.Forgot || snap.VocabChanged {
		t.Fatalf("內建詞沒有可刪的：%+v", snap)
	}
}

func hasMarked(snap proto.Snapshot) bool {
	for _, g := range snap.Preedit {
		if g.Style == proto.StyleMarked {
			return true
		}
	}
	return false
}

func TestUndoKeyForgetsLearnedWord(t *testing.T) {
	s := mixedDataBox(t, sessionData(t, markWords), 0, false, `{"Format":8,"Uni":{"是":2},"Total":2}`)
	s.reading("ㄕˋ")
	if snap := s.key(proto.KeyDown); snap.Candidates.Items[snap.Candidates.Highlight].Text != "是" {
		t.Fatalf("%+v", snap.Candidates)
	}
	snap := s.key(proto.KeyShiftDelete)
	if !snap.Forgot || !snap.PersonalChanged || !s.learning().Tombstones["是"] || !slices.Contains(snap.Notices, "不再推薦：是") {
		t.Fatalf("學到的詞走 Forget：%+v", snap)
	}
}

func TestMarkHintsAndEdits(t *testing.T) {
	s := openBox(t, markWords, 0)
	s.reading("ㄨㄛˇ ㄏㄜˊ ㄕˋ")
	if snap := s.key(proto.KeyShiftLeft); !slices.Contains(snap.Notices, "再多選一個字（單字的讀音請到設定程式「我的詞彙」加入）") {
		t.Fatalf("一個字：%v", snap.Notices)
	}
	if snap := s.key(proto.KeyEnter); !slices.Contains(snap.Notices, "至少選兩個字；單字的讀音請到設定程式「我的詞彙」加入") || snap.VocabChanged || snap.Cursor.Rune != 3 {
		t.Fatalf("單字不加，游標回原位：%+v", snap)
	}
	// Esc 也回到原位。
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyEscape); snap.Cursor.Rune != 3 {
		t.Fatalf("%+v", snap)
	}
	// ⌫ 刪掉選取的字。
	s.key(proto.KeyShiftLeft)
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyBackspace); snap.Text() != "我" || snap.Cursor.Rune != 1 || hasMarked(snap) {
		t.Fatalf("刪除選取：%+v", snap)
	}
}

// 已在詞庫、系統詞庫已有的詞：說明與結果照實講（三平台調查：重複或內建時不能說「已加入」）。
func TestMarkDuplicateAndSystemWord(t *testing.T) {
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := markWords()
		lex.Add(lexicon.Entry{Surface: "我和", Reading: zhuyin.ParseReading("ㄨㄛˇ ㄏㄜˊ"), PRW: 1})
		sys.SetUni("我和", lm.Unseen)
		return lex, sys
	}, 0)
	s.reading("ㄨㄛˇ ㄏㄜˊ")
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyShiftLeft); !slices.Contains(snap.Notices, "Enter 設為優先：我和（ㄨㄛˇ ㄏㄜˊ）　Esc 取消") {
		t.Fatalf("內建詞：%v", snap.Notices)
	}
	if snap := s.key(proto.KeyEnter); !slices.Contains(snap.Notices, "已設為優先：我和") {
		t.Fatalf("%v", snap.Notices)
	}
	s.key(proto.KeyShiftLeft)
	if snap := s.key(proto.KeyShiftLeft); !slices.Contains(snap.Notices, "「我和」已在詞庫　Esc 取消") {
		t.Fatalf("已在詞庫：%v", snap.Notices)
	}
	if snap := s.key(proto.KeyEnter); !slices.Contains(snap.Notices, "「我和」已在詞庫") || snap.VocabChanged {
		t.Fatalf("%+v", snap)
	}
}

// 回歸案例：先手選提交過「士傑」，再加入自訂詞「世傑」，單打 ㄕˋ ㄐㄧㄝˊ 仍是「士傑」。
// 親手加詞是比過去的手選更新的明確選擇，要勝出。
func TestVocabAddBeatsEarlierPick(t *testing.T) {
	s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := markWords()
		lex.Add(lexicon.Entry{Surface: "士", Reading: zhuyin.ParseReading("ㄕˋ"), PRW: 1})
		sys.SetUni("士", lm.Unseen)
		return lex, sys
	}, 0)
	s.reading("ㄕˋ ㄐㄧㄝˊ")
	selectAt(t, s, 0, "士")
	selectAt(t, s, 1, "傑")
	if got := s.key(proto.KeyEnter).Commit; got != "士傑" {
		t.Fatalf("前提：%q", got)
	}
	if got := s.reading("ㄕˋ ㄐㄧㄝˊ").Text(); got != "士傑" {
		t.Fatalf("前提：手選過後是「士傑」：%q", got)
	}
	s.send(proto.Request{Type: proto.Cancel})
	addMarkWord(t, s)
	if got := s.reading("ㄕˋ ㄐㄧㄝˊ").Text(); got != "世傑" {
		t.Fatalf("加入自訂詞後：%q", got)
	}
}

// 刪除自訂詞後：加詞時記下的學習一起清掉，但不留 tombstone（#182：刪詞不是「不再學」，不會出現在「不再學的詞」）；
// 復原後又打得出來。
func TestVocabRemoveForgetsAndUndoRestores(t *testing.T) {
	s := openBox(t, markWords, 0)
	addMarkWord(t, s)
	if got := s.reading("ㄕˋ ㄐㄧㄝˊ").Text(); got != "世傑" {
		t.Fatalf("%q", got)
	}
	s.send(proto.Request{Type: proto.Cancel})
	rm := s.engine.vocab(proto.VocabRequest{Op: proto.VocabRemove, Texts: []string{"世傑"}})
	if !rm.OK || rm.Batch == nil {
		t.Fatalf("%+v", rm)
	}
	st := s.learning()
	reads := tonelessStore(t, s).Readings
	if len(st.Tombstones) != 0 || len(st.Corrections) != 0 || len(reads) != 0 {
		t.Fatalf("清掉學習、不留 tombstone：%v %v %v", st.Tombstones, st.Corrections, reads)
	}
	if got := s.reading("ㄕˋ ㄐㄧㄝˊ").Text(); got == "世傑" {
		t.Fatal("刪除後不再出現")
	}
	s.send(proto.Request{Type: proto.Cancel})
	if u := s.engine.vocab(proto.VocabRequest{Op: proto.VocabUndo, Batch: rm.Batch.ID}); !u.OK {
		t.Fatalf("%+v", u)
	}
	if got := s.reading("ㄕˋ ㄐㄧㄝˊ").Text(); got != "世傑" || s.learning().Tombstones["世傑"] {
		t.Fatalf("復原後：%q", got)
	}
}
