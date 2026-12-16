//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"path/filepath"

	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// passiveMinorWords 是 #375 的測試詞庫：三組「前字＋次要讀音的字＋後字」。次要讀音（0.1）的字單獨接在前字後面時
// 輸給同音的常用字，後面再接後字時才贏（系統的詞對）：
//
//	跑｜得（ㄉㄜ˙，主讀音 ㄉㄜˊ）｜快　　同音：的
//	苗｜長（ㄓㄤˇ，主讀音 ㄔㄤˊ）｜高　　同音：掌
//	建｜都（ㄉㄨ，主讀音 ㄉㄡ）｜於　　　同音：督
func passiveMinorWords() (*lexicon.Mem, *lm.Mem) {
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
	sys.SetUni(lm.BOS, lm.Unseen)
	return lex, sys
}

// #375：被動送出、累積在次要讀音上的計數現在記得（#373 的封頂把它們擋掉，要手選一次才學得到）。
// 打過幾次「跑得快」（得 是 ㄉㄜ˙，系統因為後面的「快」選了它）的人，之後打 ㄆㄠˇ ㄉㄜ˙ 就是「跑得」。
func TestPassiveCountsOnMinorReadingAreRemembered(t *testing.T) {
	for _, c := range []struct{ pair, full, want, clean, sentence string }{
		{"ㄆㄠˇㄉㄜ˙", "ㄆㄠˇㄉㄜ˙ㄎㄨㄞˋ", "跑得", "跑的", "跑得快"},
		{"ㄇㄧㄠˊㄓㄤˇ", "ㄇㄧㄠˊㄓㄤˇㄍㄠ ", "苗長", "苗掌", "苗長高"},
		{"ㄐㄧㄢˋㄉㄨ ", "ㄐㄧㄢˋㄉㄨ ㄩˊ", "建都", "建督", "建都於"},
	} {
		s := openBox(t, passiveMinorWords, 0)
		if snap := s.bare(c.pair); snap.Text() != c.clean {
			t.Fatalf("測試詞庫：沒學過時 %s 是 %q，應為 %q", c.pair, snap.Text(), c.clean)
		}
		s.send(proto.Request{Type: proto.Cancel})
		for range 3 {
			s.bare(c.full)
			if snap := s.key(proto.KeyEnter); snap.Commit != c.sentence {
				t.Fatalf("測試詞庫：%s 送出 %q，應為 %q", c.full, snap.Commit, c.sentence)
			}
		}
		if st := tonelessStore(t, s); len(st.Readings) != 0 {
			t.Fatalf("測試前提：都是被動送出，沒有手選紀錄 %v", st.Readings)
		}
		s.bare(c.pair)
		if snap := s.key(proto.KeyEnter); snap.Commit != c.want {
			t.Errorf("被動送出三次「%s」之後 %s 送出 %q，應為 %q", c.sentence, c.pair, snap.Commit, c.want)
		}
	}
}

// 同在最高一級的讀音共用學習：「不會」的 ㄅㄨˊ ㄏㄨㄟˋ 與 ㄅㄨˋ ㄏㄨㄟˋ 是變調，同一個人兩種都會打。多半用 ㄅㄨˊ 打的人
// 偶爾打 ㄅㄨˋ ㄏㄨㄟˋ 一樣是「不會」（沒學過時這個詞庫的 ㄅㄨˋ ㄏㄨㄟˋ 是「部會」），反過來也一樣。
func TestAlternatingTopReadingsShareLearning(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r string
			uni  float64
		}{{"不會", "ㄅㄨˊ ㄏㄨㄟˋ", 1e-4}, {"不會", "ㄅㄨˋ ㄏㄨㄟˋ", 1e-4}, {"部會", "ㄅㄨˋ ㄏㄨㄟˋ", 2e-4}, {"不惠", "ㄅㄨˊ ㄏㄨㄟˋ", 2e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.uni)
			sys.SetBi(lm.BOS, e.w, e.uni)
		}
		sys.SetUni(lm.BOS, lm.Unseen)
		return lex, sys
	}
	for _, c := range []struct{ learn, other, clean string }{
		{"ㄅㄨˊㄏㄨㄟˋ", "ㄅㄨˋㄏㄨㄟˋ", "部會"},
		{"ㄅㄨˋㄏㄨㄟˋ", "ㄅㄨˊㄏㄨㄟˋ", "不惠"},
	} {
		s := openBox(t, words, 0)
		if snap := s.bare(c.other); snap.Text() != c.clean {
			t.Fatalf("測試詞庫：沒學過時 %s 是 %q，應為 %q", c.other, snap.Text(), c.clean)
		}
		s.send(proto.Request{Type: proto.Cancel})
		// 用 learn 這個讀音手選一次「不會」，之後照預設送出幾次。
		s.bare(c.learn)
		s.key(proto.KeyDown)
		pickText(t, s, "不會")
		s.key(proto.KeyEnter)
		for range 3 {
			s.bare(c.learn)
			if snap := s.key(proto.KeyEnter); snap.Commit != "不會" {
				t.Fatalf("選過之後 %s 送出 %q，應為「不會」", c.learn, snap.Commit)
			}
		}
		if st := readingCounts(t, s); len(st.BiReadings)+len(st.UniReadings) != 0 {
			t.Errorf("同一級的讀音不另外記：%v %v", st.BiReadings, st.UniReadings)
		}
		s.bare(c.other)
		if snap := s.key(proto.KeyEnter); snap.Commit != "不會" {
			t.Errorf("用 %s 學過「不會」之後，%s 送出 %q，應為「不會」", c.learn, c.other, snap.Commit)
		}
	}
}

// 多字詞的破音：學過「都市」（ㄉㄨ ㄕˋ）的人打 ㄉㄡ ㄕˋ 要的是「都是」。「都市」另有破音字用常用音打的
// 規則讀音 ㄉㄡ ㄕˋ（0.2），以前學到的計數不分讀音，單獨送出幾次「都市」之後 ㄉㄡ ㄕˋ 就變成「都市」。
func TestLearnedWordDoesNotTakeOverItsRuleReading(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct {
			w, r     string
			prw, uni float64
		}{{"都市", "ㄉㄨ ㄕˋ", 1, 2e-4}, {"都市", "ㄉㄡ ㄕˋ", 0.2, 2e-4}, {"都是", "ㄉㄡ ㄕˋ", 1, 1e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
			sys.SetUni(e.w, e.uni)
			sys.SetBi(lm.BOS, e.w, e.uni)
		}
		sys.SetUni(lm.BOS, lm.Unseen)
		return lex, sys
	}
	s := openBox(t, words, 0)
	if snap := s.bare("ㄉㄡ ㄕˋ"); snap.Text() != "都是" {
		t.Fatalf("測試詞庫：沒學過時 ㄉㄡ ㄕˋ 是 %q", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cancel})
	for range 5 {
		s.bare("ㄉㄨ ㄕˋ")
		if snap := s.key(proto.KeyEnter); snap.Commit != "都市" {
			t.Fatalf("測試詞庫：ㄉㄨ ㄕˋ 送出 %q", snap.Commit)
		}
	}
	s.bare("ㄉㄡ ㄕˋ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "都是" {
		t.Errorf("學過「都市」（ㄉㄨ ㄕˋ）之後 ㄉㄡ ㄕˋ 送出 %q，應為「都是」", snap.Commit)
	}
	// 真的用 ㄉㄡ ㄕˋ 打「都市」的人（手選一次）照常學得到。
	s.bare("ㄉㄡ ㄕˋ")
	s.key(proto.KeyDown)
	pickText(t, s, "都市")
	s.key(proto.KeyEnter)
	s.bare("ㄉㄡ ㄕˋ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "都市" {
		t.Errorf("用 ㄉㄡ ㄕˋ 選過「都市」之後送出 %q，應為「都市」", snap.Commit)
	}
}

// 舊格式 user.json 升級：0.2.16 以前的計數沒有讀音，升級後選字跟 0.2.16 一樣——學過的字在自己的主讀音照常排前面
// （握；不打聲調的 ㄨㄛ 也是它），單獨送出過的字不搶次要讀音（喔 對 ㄨㄛˋ、ㄨ；哈 對 ㄎㄚ）。存成新格式再讀回來結果相同。
// 同一個測試（除了最後存成新格式那一段）拿到 v0.2.16 的原始碼跑也通過，升級前後的選字相同。
func TestLegacyStoreUpgradeKeepsSelection(t *testing.T) {
	old := `{"Format":7,"Bi":{"<s>\t喔":2.5,"<s>\t握":0.5,"<s>\t哈":1.25},"Ctx":{"<s>":4.25},` +
		`"Uni":{"喔":2.5,"握":0.5,"哈":1.25},"Total":4.25,"Uses":{"喔":10,"握":2,"哈":5},"Time":0,"TimeSet":false}`
	data := sessionData(t, minorReadingWords)
	check := func(when string, store string) {
		t.Helper()
		for _, c := range []struct {
			typed    string
			toneless bool
			want     string
		}{
			{"ㄨㄛˋ", false, "握"}, {"ㄛ ", false, "喔"}, {"ㄨ ", false, "烏"}, {"ㄎㄚ ", false, "咖"}, {"ㄏㄚ ", false, "哈"},
			{"ㄨㄛ", true, "握"}, {"ㄨ", true, "無"},
		} {
			s := mixedDataBox(t, data, toneOption(c.toneless), false, store)
			got := loneCandidates(t, s, c.typed)
			if got[0] != c.want {
				t.Errorf("%s：%s（聲調選填 %v）的候選 %v，第一個應為 %q", when, c.typed, c.toneless, got, c.want)
			}
			s.send(proto.Request{Type: proto.Cancel})
			s.bare(c.typed)
			if snap := s.key(proto.KeyEnter); snap.Commit != c.want {
				t.Errorf("%s：%s（聲調選填 %v）送出 %q，應為 %q", when, c.typed, c.toneless, snap.Commit, c.want)
			}
		}
	}
	if got := loneCandidates(t, minorReadingBox(t, false), "ㄨㄛˋ"); got[0] != "沃" {
		t.Fatalf("測試詞庫：沒學過時 ㄨㄛˋ 的候選 %v", got)
	}
	check("舊格式讀進來", old)
	probe := &learningProbe{t: t, dir: data}
	probe.load(old, 0)
	id := probe.roundtrip()
	probe.run()
	probe.checkedStore(id)
	check("存成新格式再讀回", probe.replies[id])
}

// 沒打聲調的位置，跟主讀音只差聲調的低一級讀音照最高一級算（同 0.2.16 的結果）：用 ㄨㄟˊ 學過「為」的人不打聲調打
// ㄨㄟ ㄌㄜ 仍然是「為了」。「為」的計數記在最高一級（ㄨㄟˊ）之後 ㄨㄟˋ（0.5）那條弧自己沒有計數；這個位置被更長的詞
// 跨過時前綴保護依帶聲調的讀音分組，ㄨㄟˊ 那一組只有那一組的系統量，要靠 ㄨㄟˋ 那條弧才贏得過「未」。
func TestTonelessLowerTierReadingCountsAsTyped(t *testing.T) {
	words := func() (*lexicon.Mem, *lm.Mem) {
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
		sys.SetUni(lm.BOS, lm.Unseen)
		return lex, sys
	}
	s := openBox(t, words, ipcToneOptional)
	s.bare("ㄨㄟㄌㄜ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "未了" {
		t.Fatalf("測試詞庫：沒學過時不打聲調送出 %q，應為「未了」", snap.Commit)
	}
	s = openBox(t, words, ipcToneOptional)
	for range 3 {
		s.bare("ㄨㄟˊㄌㄜ˙")
		if snap := s.key(proto.KeyEnter); snap.Commit != "為了" {
			t.Fatalf("測試詞庫：打聲調送出 %q，應為「為了」", snap.Commit)
		}
	}
	if got := readingCounts(t, s).UniReadings["為"]; len(got) != 1 || got["="] <= 0 {
		t.Fatalf("測試前提：為 的計數記在最高一級 %v", got)
	}
	s.bare("ㄨㄟㄌㄜ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "為了" {
		t.Errorf("用 ㄨㄟˊ 學過「為了」之後不打聲調送出 %q，應為「為了」", snap.Commit)
	}
	// 明確打四聲 ㄨㄟˋ 時「為」是低一級的讀音，ㄨㄟˊ 學到的不算：單打 ㄨㄟˋ 照舊是「未」。
	s.bare("ㄨㄟˋ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "未" {
		t.Errorf("單打 ㄨㄟˋ 送出 %q，應為「未」", snap.Commit)
	}
}

type sessionReadingCounts struct {
	UniReadings, BiReadings map[string]map[string]float64
}

func readingCounts(t *testing.T, s *sessionBox) sessionReadingCounts {
	t.Helper()
	s.engine.advance(s.engine.conn)
	var st sessionReadingCounts
	if err := json.Unmarshal(dataRead(t, filepath.Dir(s.engine.user), "user.json"), &st); err != nil {
		t.Fatal(err)
	}
	return st
}
