//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 混打的注音文紀錄依提交當下顯示的前字建立。實際回選、提交、另開欄位再打一次。
func habitNeural(t *testing.T, words sessionWords) *sessionBox {
	t.Helper()
	return modelBox(t, words, ipcMixedInput, rankModel{Bonus: map[string]float64{"窩": 1000}})
}

func pickedHabit(t *testing.T, e *engineIPC, left, symbol string) bool {
	t.Helper()
	e.advance(e.conn)
	b, err := os.ReadFile(e.user)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	var store struct{ ZhuyinKeys map[string]json.RawMessage }
	if err := json.Unmarshal(b, &store); err != nil {
		t.Fatal(err)
	}
	return store.ZhuyinKeys[left+"\t"+symbol] != nil
}

func TestZhuyinHabitFollowsNeuralDisplay(t *testing.T) {
	s := habitNeural(t, sessiontest.ZhuyinHabit)
	if snap := s.typeKeys("5p ji32 "); snap.Text() != "真窩2 " {
		t.Fatalf("神經把我換成窩：%q", snap.Text())
	}
	if snap := downPick(t, s, 2, "ㄉ"); snap.Text() != "真窩ㄉ" {
		t.Fatalf("選 ㄉ 不改前面的字：%q", snap.Text())
	}
	if snap := downPick(t, s, 2, "2 "); snap.Text() != "真窩2 " {
		t.Fatalf("選回 2 不改前面的字：%q", snap.Text())
	}
	if snap := downPick(t, s, 2, "ㄉ"); snap.Text() != "真窩ㄉ" {
		t.Fatalf("再選 ㄉ：%q", snap.Text())
	}
	s.key(proto.KeyEnter)

	records := habitRecords(s.engine)
	if records["窩\tㄉ"] == nil || records["我\tㄉ"] != nil {
		t.Fatalf("記的是畫面上的字：%v", records)
	}
	if got := habitBox(s.engine).typeKeys("5p ji32 ").Text(); got != "真窩ㄉ" {
		t.Fatalf("套用看畫面上的字：%q", got)
	}
	plain := mixedDataBox(t, sessionData(t, sessiontest.ZhuyinHabit), ipcMixedInput, false, `{"Format":6,"ZhuyinKeys":{"窩\tㄉ":{"Short":1,"Long":1}}}`)
	if got := plain.typeKeys("5p ji32 ").Text(); got != "真我2 " {
		t.Fatalf("畫面上是我，窩的紀錄不套用：%q", got)
	}
}

// #303：神經選字把前字換成「窩」時，在鍵接空白出的中文字（t␣ 吃、-␣ 兒）↓ 選原樣注音，前面的字不換回統計首選「我」；
// 在換出來的注音上 ↓ 選回原按鍵也一樣。
func TestZhuyinHabitPickOverCharKeepsNeuralDisplay(t *testing.T) {
	for _, c := range []struct{ keys, typed, symbol, picked, key string }{
		{"5p ji3t ", "真窩吃", "ㄔ", "真窩ㄔ", "t "},
		{"5p ji3- ", "真窩兒", "ㄦ", "真窩ㄦ", "- "},
	} {
		s := habitNeural(t, sessiontest.ZhuyinHabit)
		if snap := s.typeKeys(c.keys); snap.Text() != c.typed {
			t.Fatalf("%q 神經把我換成窩：%q", c.keys, snap.Text())
		}
		if snap := downPick(t, s, 2, c.symbol); snap.Text() != c.picked {
			t.Errorf("%q 選 %s 不改前面的字：%q", c.keys, c.symbol, snap.Text())
		}
		if snap := downPick(t, s, 2, c.key); !strings.HasPrefix(snap.Text(), "真窩") {
			t.Errorf("%q 選回原按鍵不改前面的字：%q", c.keys, snap.Text())
		}
		s.key(proto.KeyEscape)

		s = habitBox(s.engine)
		s.typeKeys(c.keys)
		downPick(t, s, 2, c.symbol)
		s.key(proto.KeyEnter)
		records := habitRecords(s.engine)
		if records["窩\t"+c.symbol] == nil || records["我\t"+c.symbol] != nil {
			t.Errorf("%q 記的是畫面上的字：%v", c.keys, records)
		}

		// 同一個原因：在出來的字上直接選回原按鍵。
		s = habitNeural(t, sessiontest.ZhuyinHabit)
		s.typeKeys(c.keys)
		if snap := downPick(t, s, 2, c.key); snap.Text() != "真窩"+c.key {
			t.Errorf("%q 在字上選回原按鍵不改前面的字：%q", c.keys, snap.Text())
		}
	}

	// 原樣注音換聲調（c␣ 的 ㄏ ↓ ㄏˋ）也不改前面的字。
	s := habitNeural(t, sessiontest.ZhuyinHabit)
	if snap := s.typeKeys("5p ji3c "); snap.Text() != "真窩ㄏ" {
		t.Fatalf("真窩ㄏ：%q", snap.Text())
	}
	if snap := downPick(t, s, 2, "ㄏˋ"); snap.Text() != "真窩ㄏˋ" {
		t.Errorf("換聲調不改前面的字：%q", snap.Text())
	}

	// 換掉的字在神經選的詞裡（窩兒）：詞的另一半留著。
	s = habitNeural(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := lexicon.NewMem(), lm.NewMem()
		for _, e := range []struct{ w, r string }{{"真", "ㄓㄣ"}, {"我", "ㄨㄛˇ"}, {"窩", "ㄨㄛˇ"}, {"兒", "ㄦ"}, {"窩兒", "ㄨㄛˇ ㄦ"}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, 1e-3)
		}
		sys.SetUni("窩", 1e-5)
		sys.SetUni("窩兒", 1e-6)
		return lex, sys
	})
	if snap := s.typeKeys("5p ji3- "); snap.Text() != "真窩兒" {
		t.Fatalf("真窩兒：%q", snap.Text())
	}
	if snap := downPick(t, s, 2, "ㄦ"); snap.Text() != "真窩ㄦ" {
		t.Errorf("詞裡的字換成注音：%q", snap.Text())
	}
}

// 在神經改選的「窩」之後，先選原樣注音、再選回中文字。反悔也要記在「窩」。
func TestZhuyinHabitSyllableBackToCharKeepsNeuralDisplay(t *testing.T) {
	s := habitNeural(t, sessiontest.ZhuyinChars)
	if snap := s.typeKeys("5p ji3t "); snap.Text() != "真窩吃" {
		t.Fatalf("神經把我換成窩：%q", snap.Text())
	}
	downPick(t, s, 2, "ㄔ")
	s.key(proto.KeyEnter)
	if !pickedHabit(t, s.engine, "窩", "ㄔ") {
		t.Fatal("沒有記下窩ㄔ")
	}
	s = habitBox(s.engine)
	if snap := s.typeKeys("5p ji3t "); snap.Text() != "真窩ㄔ" {
		t.Fatalf("紀錄套用：%q", snap.Text())
	}
	if snap := downPick(t, s, 2, "吃"); snap.Text() != "真窩吃" {
		t.Fatalf("換回吃不改前面的字：%q", snap.Text())
	}
	s.key(proto.KeyEnter)

	if pickedHabit(t, s.engine, "窩", "ㄔ") {
		t.Fatal("選回吃應刪除窩ㄔ")
	}
}

// #296 (b)：鍵接空白本來就出中文字的（5␣ 之、t␣ 吃），在句首選了原樣注音不記成習慣；句首的舊紀錄也不再套用，
// 已經受影響的人更新後 5␣ 直接回到「之」。中文後面照記照用；句首本來就照字面的（2␣、-␣）照舊記。
func TestZhuyinHabitStartKeepsChars(t *testing.T) {
	m := zhuyinCharsEngine(t)
	learnBackPick(t, m, "5 ", 0, "ㄓ")
	if pickedHabit(t, m, "", "ㄓ") {
		t.Errorf("句首之 ↓ ㄓ 不記：%v", habitRecords(m))
	}
	if got := habitBox(m).typeKeys("5 fu06").Text(); got != "之前" {
		t.Errorf("句首 5␣fu06：%q", got)
	}

	// 句首 t␣ 吃 ↓ ㄔ 不記。
	learnBackPick(t, m, "t ", 0, "ㄔ")
	if got := habitBox(m).typeKeys("t ").Text(); pickedHabit(t, m, "", "ㄔ") || got != "吃" {
		t.Errorf("句首吃 ↓ ㄔ 不記：%q %v", got, habitRecords(m))
	}

	// 中文後面照記照用。
	if got := habitBox(m).typeKeys("ji35 fu06").Text(); got != "我之前" {
		t.Fatalf("沒有紀錄時 我5␣fu06：%q", got)
	}
	learnBackPick(t, m, "ji35 ", 1, "ㄓ")
	if !pickedHabit(t, m, "我", "ㄓ") {
		t.Fatalf("我之 ↓ ㄓ 照記：%v", habitRecords(m))
	}
	if got := habitBox(m).typeKeys("ji35 fu06").Text(); got != "我ㄓ前" {
		t.Errorf("我後面照用：%q", got)
	}
	if got := habitBox(m).typeKeys("5 fu06").Text(); got != "之前" {
		t.Errorf("我ㄓ 不影響句首：%q", got)
	}

	// 舊版留下的句首紀錄（user.json 原樣）不套用。

	old := mixedDataBox(t, sessionData(t, sessiontest.ZhuyinChars), ipcMixedInput, false, `{"Format":6,"ZhuyinKeys":{"\tㄓ":{"Short":1,"Long":1},"\tㄔ":{"Short":1,"Long":1}}}`).engine
	for keys, want := range map[string]string{"5 fu06": "之前", "5 ": "之", "t ": "吃", "ji35 ": "我之"} {
		if got := habitBox(old).typeKeys(keys).Text(); got != want {
			t.Errorf("舊的句首紀錄 %q：%q，要 %q", keys, got, want)
		}
	}

	// 句首本來就照字面的鍵照舊：2␣ 選 ㄉ、-␣ 選 ㄦ 都記，之後句首直接出注音。
	m = openBox(t, sessiontest.ZhuyinHabit, ipcMixedInput).engine
	for _, c := range []struct{ keys, symbol string }{{"2 ", "ㄉ"}, {"- ", "ㄦ"}} {
		if got := habitBox(m).typeKeys(c.keys).Text(); got != c.keys {
			t.Fatalf("句首 %q 照字面：%q", c.keys, got)
		}
		learnBackPick(t, m, c.keys, 0, c.symbol)
		if !pickedHabit(t, m, "", c.symbol) {
			t.Errorf("句首 %q 選 %s 照記：%v", c.keys, c.symbol, habitRecords(m))
		}
		if got := habitBox(m).typeKeys(c.keys).Text(); got != c.symbol {
			t.Errorf("句首 %q 照用：%q", c.keys, got)
		}
	}
}
