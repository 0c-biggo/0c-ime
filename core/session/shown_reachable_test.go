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

// newVariantReadingSession 是 #381 的測試詞庫，照 0.2.16 資料包的樣子：「突然」「突破」收了 ㄊㄨˊ 與 ㄊㄨ 兩個讀音
// （權重各半），單字的「突」只有 ㄊㄨˊ；讀 ㄊㄨ 的單字是「禿」「凸」。
func newVariantReadingSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
		prw  float64
	}{
		{"突", "ㄊㄨˊ", 2.5e-5, 1}, {"禿", "ㄊㄨ", 1.0e-6, 1}, {"凸", "ㄊㄨ", 2.0e-7, 1}, {"圖", "ㄊㄨˊ", 3.0e-4, 1},
		{"突然", "ㄊㄨˊ ㄖㄢˊ", 1.4e-4, 0.5}, {"突然", "ㄊㄨ ㄖㄢˊ", 1.4e-4, 0.5},
		{"突破", "ㄊㄨˊ ㄆㄛˋ", 1.2e-4, 0.5}, {"突破", "ㄊㄨ ㄆㄛˋ", 1.2e-4, 0.5},
		{"然", "ㄖㄢˊ", 1e-4, 1}, {"破", "ㄆㄛˋ", 1e-4, 1}, {"我", "ㄨㄛˇ", 5.4e-3, 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, e.uni)
	}
	return New(personal.NewModel(lex, sys))
}

// 單獨一個音節：組字條顯示的字只在詞裡才有這個讀音時，候選裡也要找得到它（#381）。修正前單打 ㄊㄨ 的組字條是「突」
// （突然的開頭）、Enter 送出「突」，候選卻只有「禿」「凸」。
func TestLoneSyllableCandidatesIncludeTheShownCharacter(t *testing.T) {
	s := newVariantReadingSession()
	snap := typeBare(s, "ㄊㄨ ")
	if snap.Text() != "突" {
		t.Fatalf("組字條 %q，測試的前提是顯示突（突然的開頭）", snap.Text())
	}
	snap = key(s, proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	items := snap.Candidates.Items
	if got := texts(items); !slices.Equal(got[:len(got)-1], []string{"突", "禿", "凸"}) {
		t.Fatalf("候選 %v，應為突、禿、凸：組字條上的字排第一個，其餘照原順序", got)
	}
	if items[0].Note != "近音 ㄊㄨˊ" || items[1].Note != "" {
		t.Errorf("突的附註 %q 應為詞庫的讀音「近音 ㄊㄨˊ」，禿的附註 %q 應為空", items[0].Note, items[1].Note)
	}
	// ↓ 之後直接 Enter：送出的還是畫面上的字。
	if snap = key(s, proto.KeyEnter); snap.Commit == "" {
		snap = key(s, proto.KeyEnter) // 第一次 Enter 收下反白的候選，第二次送出
	}
	if snap.Commit != "突" {
		t.Fatalf("↓、Enter 送出 %q，應為突", snap.Commit)
	}
	// 選過之後再打：照舊顯示突，候選第一個也是突。
	if snap = typeBare(s, "ㄊㄨ "); snap.Text() != "突" {
		t.Errorf("選過突之後 ㄊㄨ 顯示 %q", snap.Text())
	}
	if got := texts(key(s, proto.KeyDown).Candidates.Items); got[0] != "突" || slices.Contains(got[1:], "突") {
		t.Errorf("選過突之後 ㄊㄨ 的候選 %v，突應該只出現一次、排第一個", got)
	}
	// 從候選選「禿」照常可以換掉。
	s = newVariantReadingSession()
	typeBare(s, "ㄊㄨ ")
	snap = key(s, proto.KeyDown)
	id := slices.Index(texts(snap.Candidates.Items), "禿")
	s.Handle(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[id].ID})
	if snap = key(s, proto.KeyEnter); snap.Commit != "禿" {
		t.Fatalf("選禿後送出 %q", snap.Commit)
	}
	// 開了「不打聲調也能選字」、照樣打聲調：同一個結果。
	s = newVariantReadingSession()
	s.Toneless = true
	if got := loneCandidates(t, s, "ㄊㄨ "); !slices.Equal(got, []string{"突", "禿", "凸"}) {
		t.Errorf("開不打聲調、打了聲調的 ㄊㄨ 候選 %v", got)
	}
}

// 兩個以上的音節不套用；組字條的字本來就在候選裡、或別的聲調也沒有這個字時，清單不動。
func TestShownReachableLeavesOtherListsAlone(t *testing.T) {
	// 兩個音節：ㄊㄨ ㄖㄢˊ 是「突然」，第一個字的單字候選照舊只有讀 ㄊㄨ 的字。
	s := newVariantReadingSession()
	if snap := typeBare(s, "ㄊㄨ ㄖㄢˊ"); snap.Text() != "突然" {
		t.Fatalf("ㄊㄨ ㄖㄢˊ 顯示 %q，應為突然", snap.Text())
	}
	s.Handle(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.Handle(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil {
		t.Fatalf("應開候選：%+v", snap.Preedit)
	}
	if got := texts(snap.Candidates.Items); !slices.Equal(got[:len(got)-1], []string{"禿", "凸"}) {
		t.Errorf("兩個音節時第一個字的候選 %v，應照舊是禿、凸", got)
	}
	// 組字條的字在候選裡：ㄊㄨˊ 顯示「圖」，候選照原樣、沒有附註。
	s = newVariantReadingSession()
	if snap = typeBare(s, "ㄊㄨˊ"); snap.Text() != "圖" {
		t.Fatalf("ㄊㄨˊ 顯示 %q，應為圖", snap.Text())
	}
	snap = key(s, proto.KeyDown)
	if got := texts(snap.Candidates.Items); !slices.Equal(got[:len(got)-1], []string{"圖", "突"}) || snap.Candidates.Items[0].Note != "" {
		t.Errorf("ㄊㄨˊ 的候選 %v（附註 %q），應為圖、突，沒有附註", got, snap.Candidates.Items[0].Note)
	}
	// 不打聲調的單一音節：各個聲調的字本來就都在候選裡，不會多出一筆。
	s = newVariantReadingSession()
	s.Toneless = true
	typeBare(s, "ㄊㄨ")
	snap = key(s, proto.KeyDown)
	got := texts(snap.Candidates.Items)
	if n := len(got) - 1; snap.Text() != got[0] || n != 4 {
		t.Errorf("不打聲調的 ㄊㄨ：組字條 %q、候選 %v，第一個應是組字條上的字，四個字各出現一次", snap.Text(), got)
	}
}

// 組字條上的字已經在近音候選裡（開了模糊音）：移到第一個，連同它的讀音，不重複列。
func TestShownReachableMovesANearCandidateToTheFront(t *testing.T) {
	s := newVariantReadingSession()
	typeBare(s, "ㄊㄨ ")
	items := []decode.Candidate{{Entry: lexicon.Entry{Surface: "禿"}}, {Entry: lexicon.Entry{Surface: "凸"}}, {Entry: lexicon.Entry{Surface: "突"}}}
	items, matched := s.shownReachable(items, []string{"", "", "ㄊㄨˊ"}, 0)
	var got []string
	for _, c := range items {
		got = append(got, c.Entry.Surface)
	}
	if !slices.Equal(got, []string{"突", "禿", "凸"}) || !slices.Equal(matched, []string{"ㄊㄨˊ", "", ""}) {
		t.Errorf("候選 %v、讀音 %q，應為突（ㄊㄨˊ）、禿、凸", got, matched)
	}
	// 只打聲母的簡拼整列照舊。
	s = newVariantReadingSession()
	s.Toneless, s.Abbreviation = true, true
	typeBare(s, "ㄊ")
	before := []decode.Candidate{{Entry: lexicon.Entry{Surface: "禿"}}}
	if after, m := s.shownReachable(before, nil, 0); len(after) != 1 || m != nil {
		t.Errorf("只打聲母的簡拼不該動候選：%v %v", after, m)
	}
}
