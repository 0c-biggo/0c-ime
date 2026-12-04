package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newTonedLoneSession 是 #379 的測試詞庫（預設模式，打聲調）。單字詞裡「億」在句首比「一」高（句首配對其實是
// 語料的片段開頭，接在阿拉伯數字後面的字特別多），但以「一」開頭、讀 ㄧˋ 的詞（一起、一些）加起來比「億」多：
// 組字條看尾端前綴的總量，顯示「一」；候選只比剛好一個字的詞，第一個是「億」。
func newTonedLoneSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r     string
		uni, bos float64
	}{
		{"億", "ㄧˋ", 3.071e-4, 1.125e-3}, {"一", "ㄧˋ", 2.0e-4, 4.090e-4}, {"易", "ㄧˋ", 1.0e-4, 5.0e-5}, {"亦", "ㄧˋ", 8.0e-5, 4.0e-5},
		{"一起", "ㄧˋ ㄑㄧˇ", 1.0e-3, 1.0e-3}, {"一些", "ㄧˋ ㄒㄧㄝ", 1.0e-3, 1.0e-3},
		{"起", "ㄑㄧˇ", 3e-4, 1e-4}, {"些", "ㄒㄧㄝ", 2e-4, 1e-5},
		{"我", "ㄨㄛˇ", 5.418e-3, 1.735e-3}, {"的", "ㄉㄜ˙", 4e-2, 1e-4}, {"大", "ㄉㄚˋ", 1.5e-3, 1e-3}, {"地", "ㄉㄧˋ", 1e-3, 5e-4},
		{"大家", "ㄉㄚˋ ㄐㄧㄚ", 2e-3, 2e-3}, {"家", "ㄐㄧㄚ", 5e-4, 1e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.uni)
		sys.SetBi(lm.BOS, e.w, e.bos)
	}
	sys.SetBi("我", "億", 1e-2) // 句中由前後文決定：「我」後面的 ㄧˋ 是「億」（測試用的數字）
	sys.SetBi("我", "一", 1e-4)
	return New(personal.NewModel(lex, sys))
}

// 打了聲調的單一音節：組字條的字要是候選的第一個（#379）。修正前 ㄧˋ 的組字條是「一」、候選第一個是「億」，
// 按 ↓ 再按 Enter 會把畫面上的「一」換成「億」。
func TestLoneTonedCandidatesStartWithTheShownCharacter(t *testing.T) {
	s := newTonedLoneSession()
	snap := typeBare(s, "ㄧˋ")
	if snap.Text() != "一" {
		t.Fatalf("組字條 %q，測試的前提是顯示一", snap.Text())
	}
	snap = key(s, proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	got := texts(snap.Candidates.Items)
	if want := []string{"一", "億", "易", "亦"}; !slices.Equal(got[:len(got)-1], want) {
		t.Fatalf("候選 %v，應為 %v：組字條上的一排第一個，其餘照原順序", got, want)
	}
	// ↓ 之後直接 Enter：送出的還是畫面上的字。
	if snap = key(s, proto.KeyEnter); snap.Commit == "" {
		snap = key(s, proto.KeyEnter) // 第一次 Enter 收下反白的候選，第二次送出
	}
	if snap.Commit != "一" {
		t.Fatalf("↓、Enter 送出 %q，應為一", snap.Commit)
	}
	// 從候選選「億」照常可以換掉。
	s = newTonedLoneSession()
	typeBare(s, "ㄧˋ")
	snap = key(s, proto.KeyDown)
	id := slices.Index(texts(snap.Candidates.Items), "億")
	s.Handle(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[id].ID})
	if snap = key(s, proto.KeyEnter); snap.Commit != "億" {
		t.Fatalf("選億後送出 %q", snap.Commit)
	}
	// 開了「不打聲調也能選字」、照樣打聲調：同一個結果。
	s = newTonedLoneSession()
	s.Toneless = true
	if got := loneCandidates(t, s, "ㄧˋ"); !slices.Equal(got, []string{"一", "億", "易", "亦"}) {
		t.Errorf("開不打聲調、打了聲調的 ㄧˋ 候選 %v", got)
	}
}

// 兩個以上的音節不是「單一音節」：句中、句尾的單字候選照原來的排法，不看組字條。
func TestShownFirstOnlyAppliesToALoneSyllable(t *testing.T) {
	// 句尾：ㄨㄛˇ ㄧˋ 的組字條是「我億」（測試詞庫的配對），候選照分數排，本來就是「億」第一。
	s := newTonedLoneSession()
	snap := typeBare(s, "ㄨㄛˇㄧˋ")
	shown := snap.Text()
	snap = s.Handle(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil {
		t.Fatalf("應開候選：%+v", snap.Preedit)
	}
	tail := texts(snap.Candidates.Items)
	// 句首那個字（游標移到最前面）：後面還有音節，不是單一音節。
	s = newTonedLoneSession()
	typeBare(s, "ㄧˋㄨㄛˇ")
	s.Handle(proto.Request{Type: proto.Cursor, To: 0})
	snap = s.Handle(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil {
		t.Fatalf("應開候選：%+v", snap.Preedit)
	}
	head := texts(snap.Candidates.Items)
	// 跟拿掉 shownFirst 時相同：直接比解碼器給的順序。
	for _, c := range []struct {
		name  string
		got   []string
		typed string
		pos   int
	}{{"句尾", tail, "ㄨㄛˇㄧˋ", 1}, {"句首", head, "ㄧˋㄨㄛˇ", 0}} {
		ref := newTonedLoneSession()
		typeBare(ref, c.typed)
		if ref.loneSyllable(c.pos) {
			t.Errorf("%s：位置 %d 不該算單一音節", c.name, c.pos)
		}
		var want []string
		for _, x := range ref.dec.CandidatesInContext(ref.expand(ref.syls), c.pos, 1, nil, func(string) bool { return false }) {
			want = append(want, x.Entry.Surface)
		}
		if !slices.Equal(c.got[:len(c.got)-1], want) {
			t.Errorf("%s（組字條 %q）的候選 %v，應照解碼器的順序 %v", c.name, shown, c.got, want)
		}
	}
}

// 只打聲母的簡拼（打了聲調也一樣）整列照舊；組字條的字不在候選裡時不動。
func TestShownFirstLeavesInitialOnlyAndMissingCharactersAlone(t *testing.T) {
	s := newTonedLoneSession()
	s.Toneless, s.Abbreviation = true, true
	typeBare(s, "ㄉㄚˋㄐㄧㄚ ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "大家" {
		t.Fatalf("送出 %q，應為大家", snap.Commit)
	}
	before := loneCandidates(t, newAbbreviatedTonedSession(), "ㄉˋ")
	if got := loneCandidates(t, s, "ㄉˋ"); !slices.Equal(got, before) {
		t.Errorf("學過大家之後 ㄉˋ 的候選 %v，應照舊 %v", got, before)
	}
	// 組字條上的字不在候選清單：清單不變。
	s = newTonedLoneSession()
	typeBare(s, "ㄧˋ")
	items := []decode.Candidate{{Entry: lexicon.Entry{Surface: "億"}}, {Entry: lexicon.Entry{Surface: "易"}}}
	s.shownFirst(items, 0)
	if items[0].Entry.Surface != "億" || items[1].Entry.Surface != "易" {
		t.Errorf("組字條的字不在清單時不該改順序：%v", items)
	}
}

func newAbbreviatedTonedSession() *Session {
	s := newTonedLoneSession()
	s.Toneless, s.Abbreviation = true, true
	return s
}
