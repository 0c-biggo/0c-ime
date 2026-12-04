package session

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newPassiveMinorSession 是 #375 的測試詞庫：三組「前字＋次要讀音的字＋後字」。次要讀音（0.1）的字單獨接在前字後面時
// 輸給同音的常用字，後面再接後字時才贏（系統的詞對）：
//
//	跑｜得（ㄉㄜ˙，主讀音 ㄉㄜˊ）｜快　　同音：的
//	苗｜長（ㄓㄤˇ，主讀音 ㄔㄤˊ）｜高　　同音：掌
//	建｜都（ㄉㄨ，主讀音 ㄉㄡ）｜於　　　同音：督
func newPassiveMinorSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	add := func(w, r string, prw, uni float64) {
		lex.Add(lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: prw})
		sys.SetUni(w, uni)
	}
	for _, c := range [][8]string{
		{"跑", "ㄆㄠˇ", "得", "ㄉㄜˊ", "ㄉㄜ˙", "的", "快", "ㄎㄨㄞˋ"},
		{"苗", "ㄇㄧㄠˊ", "長", "ㄔㄤˊ", "ㄓㄤˇ", "掌", "高", "ㄍㄠ"},
		{"建", "ㄐㄧㄢˋ", "都", "ㄉㄡ", "ㄉㄨ", "督", "於", "ㄩˊ"},
	} {
		left, word, rival, right := c[0], c[2], c[5], c[6]
		add(left, c[1], 1, 1e-4)
		add(word, c[3], 1, 2e-3)
		add(word, c[4], 0.1, 2e-3)
		add(rival, c[4], 1, 3e-3)
		add(right, c[7], 1, 1e-3)
		sys.SetBi(lm.BOS, left, 1e-4)
		sys.SetBi(left, rival, 0.05)
		sys.SetBi(left, word, 0.2)
		sys.SetBi(word, right, 0.1)
		sys.SetBi(rival, right, 0.001)
	}
	return New(personal.NewModel(lex, sys))
}

// #375：被動送出、累積在次要讀音上的計數現在記得（#373 的封頂把它們擋掉，要手選一次才學得到）。
// 打過幾次「跑得快」（得 是 ㄉㄜ˙，系統因為後面的「快」選了它）的人，之後打 ㄆㄠˇ ㄉㄜ˙ 就是「跑得」。
func TestPassiveCountsOnMinorReadingAreRemembered(t *testing.T) {
	for _, c := range []struct{ pair, full, want, clean, sentence string }{
		{"ㄆㄠˇㄉㄜ˙", "ㄆㄠˇㄉㄜ˙ㄎㄨㄞˋ", "跑得", "跑的", "跑得快"},
		{"ㄇㄧㄠˊㄓㄤˇ", "ㄇㄧㄠˊㄓㄤˇㄍㄠ ", "苗長", "苗掌", "苗長高"},
		{"ㄐㄧㄢˋㄉㄨ ", "ㄐㄧㄢˋㄉㄨ ㄩˊ", "建都", "建督", "建都於"},
	} {
		s := newPassiveMinorSession()
		if snap := typeBare(s, c.pair); snap.Text() != c.clean {
			t.Fatalf("測試詞庫：沒學過時 %s 是 %q，應為 %q", c.pair, snap.Text(), c.clean)
		}
		s.Handle(proto.Request{Type: proto.Cancel})
		for range 3 {
			typeBare(s, c.full)
			if snap := key(s, proto.KeyEnter); snap.Commit != c.sentence {
				t.Fatalf("測試詞庫：%s 送出 %q，應為 %q", c.full, snap.Commit, c.sentence)
			}
		}
		if len(s.model.Store.Readings) != 0 {
			t.Fatalf("測試前提：都是被動送出，沒有手選紀錄 %v", s.model.Store.Readings)
		}
		typeBare(s, c.pair)
		if snap := key(s, proto.KeyEnter); snap.Commit != c.want {
			t.Errorf("被動送出三次「%s」之後 %s 送出 %q，應為 %q", c.sentence, c.pair, snap.Commit, c.want)
		}
	}
}

// 那些計數是用次要讀音打的，不算在主讀音上：打過「跑得快」（ㄉㄜ˙）不會讓 ㄉㄜˊ 的「得」多加分。
func TestPassiveMinorCountsDoNotLeakToMajorReading(t *testing.T) {
	s := newPassiveMinorSession()
	for range 3 {
		typeBare(s, "ㄆㄠˇㄉㄜ˙ㄎㄨㄞˋ")
		key(s, proto.KeyEnter)
	}
	m := s.model
	entry := func(r string, prw float64) lexicon.Entry {
		return lexicon.Entry{Surface: "得", Reading: zhuyin.ParseReading(r), PRW: prw}
	}
	if got, limit := m.ReadingProb("跑", entry("ㄉㄜˊ", 1)), m.PriorMass("跑", "得"); got > limit {
		t.Errorf("ㄉㄜˊ 的「得」%g 不該超過沒學過時的量 %g", got, limit)
	}
	if got, want := m.ReadingProb("跑", entry("ㄉㄜ˙", 0.1)), m.Prob("跑", "得"); got != want {
		t.Errorf("ㄉㄜ˙ 的「得」%g，應是全部的計數 %g", got, want)
	}
}

// 同在最高一級的讀音共用學習：「不會」的 ㄅㄨˊ ㄏㄨㄟˋ 與 ㄅㄨˋ ㄏㄨㄟˋ 是變調，同一個人兩種都會打。多半用 ㄅㄨˊ 打的人
// 偶爾打 ㄅㄨˋ ㄏㄨㄟˋ 一樣是「不會」（沒學過時這個詞庫的 ㄅㄨˋ ㄏㄨㄟˋ 是「部會」），反過來也一樣。
func TestAlternatingTopReadingsShareLearning(t *testing.T) {
	newSession := func() *Session {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			uni  float64
		}{{"不會", "ㄅㄨˊ ㄏㄨㄟˋ", 1e-4}, {"不會", "ㄅㄨˋ ㄏㄨㄟˋ", 1e-4}, {"部會", "ㄅㄨˋ ㄏㄨㄟˋ", 2e-4}, {"不惠", "ㄅㄨˊ ㄏㄨㄟˋ", 2e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.uni)
			sys.SetBi(lm.BOS, e.w, e.uni)
		}
		return New(personal.NewModel(lex, sys))
	}
	for _, c := range []struct{ learn, other, clean string }{
		{"ㄅㄨˊㄏㄨㄟˋ", "ㄅㄨˋㄏㄨㄟˋ", "部會"},
		{"ㄅㄨˋㄏㄨㄟˋ", "ㄅㄨˊㄏㄨㄟˋ", "不惠"},
	} {
		s := newSession()
		if snap := typeBare(s, c.other); snap.Text() != c.clean {
			t.Fatalf("測試詞庫：沒學過時 %s 是 %q，應為 %q", c.other, snap.Text(), c.clean)
		}
		s.Handle(proto.Request{Type: proto.Cancel})
		// 用 learn 這個讀音手選一次「不會」，之後照預設送出幾次。
		typeBare(s, c.learn)
		key(s, proto.KeyDown)
		id := slices.Index(texts(s.snapshot().Candidates.Items), "不會")
		if id < 0 {
			t.Fatalf("%s 的候選應有「不會」：%v", c.learn, texts(s.snapshot().Candidates.Items))
		}
		s.Handle(proto.Request{Type: proto.Select, Index: s.snapshot().Candidates.Items[id].ID})
		key(s, proto.KeyEnter)
		for range 3 {
			typeBare(s, c.learn)
			if snap := key(s, proto.KeyEnter); snap.Commit != "不會" {
				t.Fatalf("選過之後 %s 送出 %q，應為「不會」", c.learn, snap.Commit)
			}
		}
		if n := len(s.model.Store.BiReadings) + len(s.model.Store.UniReadings); n != 0 {
			t.Errorf("同一級的讀音不另外記：%v %v", s.model.Store.BiReadings, s.model.Store.UniReadings)
		}
		typeBare(s, c.other)
		if snap := key(s, proto.KeyEnter); snap.Commit != "不會" {
			t.Errorf("用 %s 學過「不會」之後，%s 送出 %q，應為「不會」", c.learn, c.other, snap.Commit)
		}
	}
}

// 多字詞的破音：學過「都市」（ㄉㄨ ㄕˋ）的人打 ㄉㄡ ㄕˋ 要的是「都是」。「都市」另有破音字用常用音打的
// 規則讀音 ㄉㄡ ㄕˋ（0.2），以前學到的計數不分讀音，單獨送出幾次「都市」之後 ㄉㄡ ㄕˋ 就變成「都市」。
func TestLearnedWordDoesNotTakeOverItsRuleReading(t *testing.T) {
	newSession := func() *Session {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r     string
			prw, uni float64
		}{{"都市", "ㄉㄨ ㄕˋ", 1, 2e-4}, {"都市", "ㄉㄡ ㄕˋ", 0.2, 2e-4}, {"都是", "ㄉㄡ ㄕˋ", 1, 1e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
			sys.SetUni(e.w, e.uni)
			sys.SetBi(lm.BOS, e.w, e.uni)
		}
		return New(personal.NewModel(lex, sys))
	}
	s := newSession()
	if snap := typeBare(s, "ㄉㄡ ㄕˋ"); snap.Text() != "都是" {
		t.Fatalf("測試詞庫：沒學過時 ㄉㄡ ㄕˋ 是 %q", snap.Text())
	}
	s.Handle(proto.Request{Type: proto.Cancel})
	for range 5 {
		typeBare(s, "ㄉㄨ ㄕˋ")
		if snap := key(s, proto.KeyEnter); snap.Commit != "都市" {
			t.Fatalf("測試詞庫：ㄉㄨ ㄕˋ 送出 %q", snap.Commit)
		}
	}
	typeBare(s, "ㄉㄡ ㄕˋ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "都是" {
		t.Errorf("學過「都市」（ㄉㄨ ㄕˋ）之後 ㄉㄡ ㄕˋ 送出 %q，應為「都是」", snap.Commit)
	}
	// 真的用 ㄉㄡ ㄕˋ 打「都市」的人（手選一次）照常學得到。
	typeBare(s, "ㄉㄡ ㄕˋ")
	key(s, proto.KeyDown)
	id := slices.Index(texts(s.snapshot().Candidates.Items), "都市")
	if id < 0 {
		t.Fatalf("ㄉㄡ ㄕˋ 的候選應有「都市」：%v", texts(s.snapshot().Candidates.Items))
	}
	s.Handle(proto.Request{Type: proto.Select, Index: s.snapshot().Candidates.Items[id].ID})
	key(s, proto.KeyEnter)
	typeBare(s, "ㄉㄡ ㄕˋ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "都市" {
		t.Errorf("用 ㄉㄡ ㄕˋ 選過「都市」之後送出 %q，應為「都市」", snap.Commit)
	}
}

// 舊格式 user.json 升級：0.2.16 以前的計數沒有讀音，升級後選字跟 0.2.16 一樣——學過的字在自己的主讀音照常排前面
// （握；不打聲調的 ㄨㄛ 也是它），單獨送出過的字不搶次要讀音（喔 對 ㄨㄛˋ、ㄨ；哈 對 ㄎㄚ）。存成新格式再讀回來結果相同。
// 同一個測試（除了最後存成新格式那一段）拿到 v0.2.16 的原始碼跑也通過，升級前後的選字相同。
func TestLegacyStoreUpgradeKeepsSelection(t *testing.T) {
	old := `{"Format":7,"Bi":{"<s>\t喔":2.5,"<s>\t握":0.5,"<s>\t哈":1.25},"Ctx":{"<s>":4.25},` +
		`"Uni":{"喔":2.5,"握":0.5,"哈":1.25},"Total":4.25,"Uses":{"喔":10,"握":2,"哈":5},"Time":0,"TimeSet":false}`
	check := func(when string, store *personal.Store) {
		t.Helper()
		for _, c := range []struct {
			typed    string
			toneless bool
			want     string
		}{
			{"ㄨㄛˋ", false, "握"}, {"ㄛ ", false, "喔"}, {"ㄨ ", false, "烏"}, {"ㄎㄚ ", false, "咖"}, {"ㄏㄚ ", false, "哈"},
			{"ㄨㄛ", true, "握"}, {"ㄨ", true, "無"},
		} {
			s := newMinorReadingSession(c.toneless)
			s.model.Store = store.Clone()
			s.model.Gen++
			got := loneCandidates(t, s, c.typed)
			if got[0] != c.want {
				t.Errorf("%s：%s（聲調選填 %v）的候選 %v，第一個應為 %q", when, c.typed, c.toneless, got, c.want)
			}
			s.Handle(proto.Request{Type: proto.Cancel})
			typeBare(s, c.typed)
			if snap := key(s, proto.KeyEnter); snap.Commit != c.want {
				t.Errorf("%s：%s（聲調選填 %v）送出 %q，應為 %q", when, c.typed, c.toneless, snap.Commit, c.want)
			}
		}
	}
	store, err := personal.LoadStore(strings.NewReader(old))
	if err != nil {
		t.Fatal(err)
	}
	// 測試前提：沒有這些舊計數時 ㄨㄛˋ 的第一個是「沃」，「握」是學到的。
	if got := loneCandidates(t, newMinorReadingSession(false), "ㄨㄛˋ"); got[0] != "沃" {
		t.Fatalf("測試詞庫：沒學過時 ㄨㄛˋ 的候選 %v", got)
	}
	check("舊格式讀進來", store)
	var b bytes.Buffer
	if err := store.Save(&b); err != nil {
		t.Fatal(err)
	}
	saved, err := personal.LoadStore(&b)
	if err != nil || saved.Format != personal.StoreFormat {
		t.Fatalf("存成新格式再讀回：%v %d", err, saved.Format)
	}
	check("存成新格式再讀回", saved)
}

// 沒打聲調的位置，跟主讀音只差聲調的低一級讀音照最高一級算（同 0.2.16 的結果）：用 ㄨㄟˊ 學過「為」的人不打聲調打
// ㄨㄟ ㄌㄜ 仍然是「為了」。「為」的計數記在最高一級（ㄨㄟˊ）之後 ㄨㄟˋ（0.5）那條弧自己沒有計數；這個位置被更長的詞
// 跨過時前綴保護依帶聲調的讀音分組，ㄨㄟˊ 那一組只有那一組的系統量，要靠 ㄨㄟˋ 那條弧才贏得過「未」。
func TestTonelessLowerTierReadingCountsAsTyped(t *testing.T) {
	newSession := func() *Session {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r     string
			prw, uni float64
		}{
			{"為", "ㄨㄟˊ", 1, 1e-3}, {"為", "ㄨㄟˋ", 0.5, 1e-3}, {"圍", "ㄨㄟˊ", 1, 1e-4}, {"未", "ㄨㄟˋ", 1, 2e-3},
			{"了", "ㄌㄜ˙", 1, 5e-3}, {"圍勒", "ㄨㄟˊ ㄌㄜˋ", 1, 1e-9},
		} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
			sys.SetUni(e.w, e.uni)
			sys.SetBi(lm.BOS, e.w, e.uni)
		}
		for _, w := range []string{"為", "圍", "未"} {
			sys.SetBi(w, "了", 0.05)
		}
		s := New(personal.NewModel(lex, sys))
		s.Toneless = true
		return s
	}
	s := newSession()
	typeBare(s, "ㄨㄟㄌㄜ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "未了" {
		t.Fatalf("測試詞庫：沒學過時不打聲調送出 %q，應為「未了」", snap.Commit)
	}
	s = newSession()
	for range 3 {
		typeBare(s, "ㄨㄟˊㄌㄜ˙")
		if snap := key(s, proto.KeyEnter); snap.Commit != "為了" {
			t.Fatalf("測試詞庫：打聲調送出 %q，應為「為了」", snap.Commit)
		}
	}
	if got := s.model.Store.UniReadings["為"]; len(got) != 1 || got[0].Reading != personal.TopReading {
		t.Fatalf("測試前提：為 的計數記在最高一級 %v", got)
	}
	typeBare(s, "ㄨㄟㄌㄜ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "為了" {
		t.Errorf("用 ㄨㄟˊ 學過「為了」之後不打聲調送出 %q，應為「為了」", snap.Commit)
	}
	// 明確打四聲 ㄨㄟˋ 時「為」是低一級的讀音，ㄨㄟˊ 學到的不算：單打 ㄨㄟˋ 照舊是「未」。
	typeBare(s, "ㄨㄟˋ")
	if snap := key(s, proto.KeyEnter); snap.Commit != "未" {
		t.Errorf("單打 ㄨㄟˋ 送出 %q，應為「未」", snap.Commit)
	}
}
