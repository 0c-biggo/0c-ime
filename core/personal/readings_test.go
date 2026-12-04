package personal

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// newReadingModel 是 #375 的測試詞庫，讀音權重照 0.2.16 資料包：
//   - 喔：ㄛ 1，次要讀音 ㄨㄛˋ（0.1）——沒有別的非次要讀音。
//   - 得：ㄉㄜˊ 1，次要讀音 ㄉㄜ˙（0.1）。
//   - 不會：ㄅㄨˊ ㄏㄨㄟˋ 與 ㄅㄨˋ ㄏㄨㄟˋ 都是 1（變調，同一級）；ㄅㄨˋ ㄏㄨㄟˋ 另有「部會」。
//   - 還：ㄏㄞˊ 1、ㄏㄨㄢˊ 0.5（通行音，低一級）。
//   - 都市：ㄉㄨ ㄕˋ 1，另有破音字用常用音打的規則讀音 ㄉㄡ ㄕˋ（0.2），跟「都是」同音。
func newReadingModel() *Model {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		prw  float64
	}{
		{"喔", "ㄛ", 1}, {"喔", "ㄨㄛˋ", 0.1}, {"沃", "ㄨㄛˋ", 1},
		{"得", "ㄉㄜˊ", 1}, {"得", "ㄉㄜ˙", 0.1}, {"的", "ㄉㄜ˙", 1}, {"德", "ㄉㄜˊ", 1},
		{"不會", "ㄅㄨˊ ㄏㄨㄟˋ", 1}, {"不會", "ㄅㄨˋ ㄏㄨㄟˋ", 1}, {"部會", "ㄅㄨˋ ㄏㄨㄟˋ", 1},
		{"還", "ㄏㄞˊ", 1}, {"還", "ㄏㄨㄢˊ", 0.5}, {"環", "ㄏㄨㄢˊ", 1}, {"孩", "ㄏㄞˊ", 1},
		{"都市", "ㄉㄨ ㄕˋ", 1}, {"都市", "ㄉㄡ ㄕˋ", 0.2}, {"都是", "ㄉㄡ ㄕˋ", 1},
		{"跑", "ㄆㄠˇ", 1}, {"要", "ㄧㄠˋ", 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, 1e-4)
	}
	return NewModel(lex, sys)
}

// learnReading 被動送出一個詞（前面接 left；空字串是句首）。
func learnReading(m *Model, left, leftReading, w, reading string) {
	var c Commit
	if left != "" {
		c.Syls = zhuyin.ParseReading(leftReading)
		c.Path = append(c.Path, Seg{Word: left, Start: 0, End: len(c.Syls)})
	}
	start := len(c.Syls)
	c.Syls = append(c.Syls, zhuyin.ParseReading(reading)...)
	c.Path = append(c.Path, Seg{Word: w, Start: start, End: len(c.Syls)})
	m.Learn(c)
}

// arcEntry 是 w 讀音 reading 的詞條（個人化視圖：親手選過的讀音權重是 1）。
func arcEntry(t *testing.T, m *Model, w, reading string) lexicon.Entry {
	t.Helper()
	for _, e := range m.Source().Exact(zhuyin.ParseReading(reading)) {
		if e.Surface == w {
			return e
		}
	}
	t.Fatalf("測試詞庫沒有 %s %s", w, reading)
	return lexicon.Entry{}
}

func arcProb(t *testing.T, m *Model, left, w, reading string) float64 {
	t.Helper()
	return m.ReadingProb(left, arcEntry(t, m, w, reading))
}

// 沒有別的非次要讀音的詞：用最高一級打的不另外記，計數算在最高一級上，次要讀音的弧跟沒學過一樣（#373）。
func TestTopReadingAloneIsNotRecorded(t *testing.T) {
	m := newReadingModel()
	clean := arcProb(t, m, lm.BOS, "喔", "ㄨㄛˋ")
	for range 5 {
		learnReading(m, "", "", "喔", "ㄛ")
	}
	s := m.Store
	if len(s.BiReadings) != 0 || len(s.UniReadings) != 0 {
		t.Fatalf("喔只有 ㄛ 一個非次要讀音，不該另外記讀音：%v %v", s.BiReadings, s.UniReadings)
	}
	if got, want := arcProb(t, m, lm.BOS, "喔", "ㄛ"), m.Prob(lm.BOS, "喔"); got != want {
		t.Errorf("主讀音的弧 %g，應與 Prob 相同 %g", got, want)
	}
	minor := arcProb(t, m, lm.BOS, "喔", "ㄨㄛˋ")
	if minor > clean || minor > m.PriorMass(lm.BOS, "喔") {
		t.Errorf("次要讀音的弧 %g 不該高於沒學過時 %g 與 PriorMass %g", minor, clean, m.PriorMass(lm.BOS, "喔"))
	}
	if other := arcProb(t, m, lm.BOS, "沃", "ㄨㄛˋ"); minor*0.1 >= other {
		t.Errorf("學過喔（ㄛ）之後 ㄨㄛˋ 的喔 %g×0.1 不該贏過沃 %g", minor, other)
	}
}

// 次要讀音打出來的計數記在那個讀音上：那條弧照常加分，主讀音的弧不沾。
func TestMinorReadingCountsStayOnThatReading(t *testing.T) {
	m := newReadingModel()
	for range 4 {
		learnReading(m, "跑", "ㄆㄠˇ", "得", "ㄉㄜ˙")
	}
	k := pair("跑", "得")
	if got := m.Store.BiReadings[k]; len(got) != 1 || got[0].Reading != "ㄉㄜ˙" || got[0].N != m.Store.Bi[k] {
		t.Fatalf("BiReadings[跑,得] = %v，應為 ㄉㄜ˙ 全部 %g", got, m.Store.Bi[k])
	}
	if got := m.Store.UniReadings["得"]; len(got) != 1 || got[0].N != m.Store.Uni["得"] {
		t.Fatalf("UniReadings[得] = %v", got)
	}
	if _, ok := m.Store.UniReadings["跑"]; ok {
		t.Errorf("跑只有一個讀音，不該記")
	}
	if got, want := arcProb(t, m, "跑", "得", "ㄉㄜ˙"), m.Prob("跑", "得"); got != want {
		t.Errorf("ㄉㄜ˙ 打出來的計數應全算在 ㄉㄜ˙ 的弧上：%g，Prob %g", got, want)
	}
	if got, other := arcProb(t, m, "跑", "得", "ㄉㄜ˙")*0.1, arcProb(t, m, "跑", "的", "ㄉㄜ˙"); got <= other {
		t.Errorf("被動送出四次「跑得」之後，跑後面的 ㄉㄜ˙ 應該是得（%g 對 的 %g）", got, other)
	}
	if got, limit := arcProb(t, m, "跑", "得", "ㄉㄜˊ"), m.PriorMass("跑", "得"); got > limit {
		t.Errorf("ㄉㄜ˙ 打出來的計數不該算在 ㄉㄜˊ 的弧上：%g > %g", got, limit)
	}
}

// 同在最高一級的讀音共用計數：交替用 ㄅㄨˊ、ㄅㄨˋ 打「不會」，兩種打法都吃得到同一份學習，不另外記讀音。
func TestTopTierReadingsShareCounts(t *testing.T) {
	m := newReadingModel()
	if a, b := arcProb(t, m, lm.BOS, "不會", "ㄅㄨˋ ㄏㄨㄟˋ"), arcProb(t, m, lm.BOS, "部會", "ㄅㄨˋ ㄏㄨㄟˋ"); a != b {
		t.Fatalf("測試詞庫：沒學過時 不會 %g、部會 %g 應相同", a, b)
	}
	for range 3 {
		learnReading(m, "", "", "不會", "ㄅㄨˊ ㄏㄨㄟˋ")
	}
	learnReading(m, "", "", "不會", "ㄅㄨˋ ㄏㄨㄟˋ")
	if len(m.Store.BiReadings) != 0 || len(m.Store.UniReadings) != 0 {
		t.Fatalf("不會的兩個讀音同一級，不該另外記：%v %v", m.Store.BiReadings, m.Store.UniReadings)
	}
	want := m.Prob(lm.BOS, "不會")
	for _, r := range []string{"ㄅㄨˊ ㄏㄨㄟˋ", "ㄅㄨˋ ㄏㄨㄟˋ"} {
		if got := arcProb(t, m, lm.BOS, "不會", r); got != want {
			t.Errorf("%s 的弧 %g，應是全部的計數 %g", r, got, want)
		}
	}
	if a, b := arcProb(t, m, lm.BOS, "不會", "ㄅㄨˋ ㄏㄨㄟˋ"), arcProb(t, m, lm.BOS, "部會", "ㄅㄨˋ ㄏㄨㄟˋ"); a <= 10*b {
		t.Errorf("多半用 ㄅㄨˊ 打的學習，ㄅㄨˋ ㄏㄨㄟˋ 也該是不會（%g 對 部會 %g）", a, b)
	}
}

// 低一級的讀音各記各的：有低一級讀音的詞，最高一級打的記在 TopReading，才不會算到低一級的弧上。
func TestLowerTierReadingsAreSeparate(t *testing.T) {
	m := newReadingModel()
	for range 3 {
		learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄞˊ")
	}
	learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄨㄢˊ")
	k := pair("要", "還")
	total := m.Store.Bi[k]
	if got := m.Store.BiReadings[k]; len(got) != 2 || got[0] != (ReadingCount{TopReading, 0.75}) || got[1] != (ReadingCount{"ㄏㄨㄢˊ", 0.25}) {
		t.Fatalf("BiReadings[要,還] = %v", got)
	}
	if got := m.portion(m.Store.BiReadings[k], total, arcEntry(t, m, "還", "ㄏㄞˊ")); math.Abs(got-0.75) > 1e-12 {
		t.Errorf("ㄏㄞˊ 的部分 %g，應為 0.75", got)
	}
	if got := m.portion(m.Store.BiReadings[k], total, arcEntry(t, m, "還", "ㄏㄨㄢˊ")); math.Abs(got-0.25) > 1e-12 {
		t.Errorf("ㄏㄨㄢˊ 的部分 %g，應為 0.25", got)
	}

	for range 6 {
		learnReading(m, "", "", "都市", "ㄉㄨ ㄕˋ")
	}
	if got := m.Store.UniReadings["都市"]; len(got) != 1 || got[0].Reading != TopReading {
		t.Fatalf("UniReadings[都市] = %v", got)
	}
	if got, want := arcProb(t, m, lm.BOS, "都市", "ㄉㄨ ㄕˋ"), m.Prob(lm.BOS, "都市"); got != want {
		t.Errorf("都市（ㄉㄨ ㄕˋ）%g，應與 Prob 相同 %g", got, want)
	}
	if got, other := arcProb(t, m, lm.BOS, "都市", "ㄉㄡ ㄕˋ")*0.2, arcProb(t, m, lm.BOS, "都是", "ㄉㄡ ㄕˋ"); got >= other {
		t.Errorf("學過都市（ㄉㄨ ㄕˋ）之後 ㄉㄡ ㄕˋ 的都市 %g 不該贏過都是 %g", got, other)
	}
}

// 讀音不是真的讀音（沒打聲調的記號沒換回來）、聯想詞：不分讀音，算在每個非次要讀音上。
func TestUnknownReadingIsLoose(t *testing.T) {
	m := newReadingModel()
	m.Learn(Commit{Syls: []zhuyin.Syllable{zhuyin.Untone("ㄏㄞ")}, Path: []Seg{{Word: "還", Start: 0, End: 1}}})
	m.LearnFollow("要", "還")
	if len(m.Store.BiReadings) != 0 || len(m.Store.UniReadings) != 0 {
		t.Fatalf("不該記讀音：%v %v", m.Store.BiReadings, m.Store.UniReadings)
	}
	for _, r := range []string{"ㄏㄞˊ", "ㄏㄨㄢˊ"} {
		if got, want := arcProb(t, m, "要", "還", r), m.Prob("要", "還"); got != want {
			t.Errorf("不分讀音的計數應算在 %s 上：%g，Prob %g", r, got, want)
		}
	}
}

// 舊格式（7 以前）沒有讀音：讀進來全部不分讀音，效果與 0.2.16 相同——非次要讀音的弧是 Prob，
// 單字次要讀音的弧不超過 PriorMass；存檔寫成格式 8，再學到的才帶讀音，舊計數留著。
func TestLegacyStoreCountsAreLoose(t *testing.T) {
	old := `{"Format":7,"Bi":{"<s>\t喔":1.25,"跑\t得":1,"要\t還":0.5,"<s>\t都市":1},"Ctx":{"<s>":2.25,"跑":1,"要":0.5},` +
		`"Uni":{"喔":1.25,"得":1,"還":0.5,"都市":1},"Total":3.75,"Time":3600,"TimeSet":true}`
	if lm.BOS != "<s>" {
		t.Fatalf("測試前提：句首記號 %q", lm.BOS)
	}
	s, err := LoadStore(strings.NewReader(old))
	if err != nil {
		t.Fatal(err)
	}
	if s.BiReadings == nil || s.UniReadings == nil || len(s.BiReadings)+len(s.UniReadings) != 0 {
		t.Fatalf("舊檔讀進來應是空的讀音紀錄：%v %v", s.BiReadings, s.UniReadings)
	}
	m := newReadingModel()
	m.Store = s
	for _, c := range []struct{ left, w, r string }{{lm.BOS, "喔", "ㄛ"}, {"跑", "得", "ㄉㄜˊ"}, {"要", "還", "ㄏㄞˊ"}, {"要", "還", "ㄏㄨㄢˊ"}, {lm.BOS, "都市", "ㄉㄡ ㄕˋ"}} {
		if got, want := arcProb(t, m, c.left, c.w, c.r), m.Prob(c.left, c.w); got != want {
			t.Errorf("舊計數：%s %s 的弧 %g，應與 Prob 相同 %g", c.w, c.r, got, want)
		}
	}
	for _, c := range []struct{ left, w, r string }{{lm.BOS, "喔", "ㄨㄛˋ"}, {"跑", "得", "ㄉㄜ˙"}} {
		if got, limit := arcProb(t, m, c.left, c.w, c.r), m.PriorMass(c.left, c.w); got > limit {
			t.Errorf("舊計數：次要讀音 %s %s 的弧 %g 不該超過 PriorMass %g", c.w, c.r, got, limit)
		}
	}

	// 升級後再學：新計數帶讀音，舊計數仍不分讀音（兩個讀音都還算得到）。
	before := arcProb(t, m, "要", "還", "ㄏㄨㄢˊ")
	learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄞˊ")
	k := pair("要", "還")
	if got := m.Store.BiReadings[k]; len(got) != 1 || got[0] != (ReadingCount{TopReading, m.P.WPassive}) {
		t.Fatalf("BiReadings[要,還] = %v", got)
	}
	if got := m.portion(m.Store.BiReadings[k], m.Store.Bi[k], arcEntry(t, m, "還", "ㄏㄨㄢˊ")); got != 0.5 {
		t.Errorf("舊的 0.5 仍算在 ㄏㄨㄢˊ 上：%g", got)
	}
	if after := arcProb(t, m, "要", "還", "ㄏㄨㄢˊ"); after <= 0 || after > before {
		t.Errorf("ㄏㄨㄢˊ 的弧 %g → %g：新學到的 ㄏㄞˊ 不該算進來", before, after)
	}

	var b bytes.Buffer
	if err := m.Store.Save(&b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b.Bytes(), []byte(fmt.Sprintf(`"Format":%d`, StoreFormat))) || !bytes.Contains(b.Bytes(), []byte(`"BiReadings":{"要\t還":{"=":0.25}}`)) {
		t.Fatalf("存檔：%s", b.String())
	}
	back, err := LoadStore(&b)
	if err != nil || !reflect.DeepEqual(back, m.Store) {
		t.Fatalf("來回一致：%v\n%+v\n%+v", err, back, m.Store)
	}
}

// 降版：格式 7 的版本讀到格式 8 只照常輸入、不讀入也不寫回；這裡確認格式真的調高了，而且比本版新的檔案照樣被拒絕。
// 實際拿 0.2.16 的 0c-server 讀格式 8 的檔另見 CHANGELOG 的驗證紀錄。
func TestReadingCountsBumpStoreFormat(t *testing.T) {
	if StoreFormat < 8 {
		t.Fatalf("計數的讀音加在格式 8：%d", StoreFormat)
	}
	_, err := LoadStore(strings.NewReader(fmt.Sprintf(`{"Format":%d,"BiReadings":{"要\t還":{"ㄏㄞˊ":1}}}`, StoreFormat+1)))
	var newer *NewerFormatError
	if !errors.As(err, &newer) {
		t.Fatalf("較新格式應回傳 NewerFormatError：%v", err)
	}
}

// 讀音紀錄跟著計數走：衰減同比例、清理與移除一起刪、復原放得回來；手改過的檔裡沒有對應計數的紀錄讀檔時拿掉。
func TestReadingCountsFollowCounts(t *testing.T) {
	m := newReadingModel()
	now := int64(3600)
	m.Now = func() int64 { return now }
	m.SyncTime()
	for range 4 {
		learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄨㄢˊ")
	}
	k := pair("要", "還")
	consistent := func(when string) {
		t.Helper()
		s := m.Store
		sum := 0.0
		for _, x := range s.BiReadings[k] {
			sum += x.N
		}
		if math.Abs(sum-s.Bi[k]) > 1e-12 {
			t.Fatalf("%s：BiReadings 合計 %g，Bi %g", when, sum, s.Bi[k])
		}
		sum = 0
		for _, x := range s.UniReadings["還"] {
			sum += x.N
		}
		if math.Abs(sum-s.Uni["還"]) > 1e-12 {
			t.Fatalf("%s：UniReadings 合計 %g，Uni %g", when, sum, s.Uni["還"])
		}
	}
	consistent("學習後")
	snapshot := m.Store.Clone()
	now += 45 * daySeconds
	m.SyncTime()
	consistent("衰減後")
	if m.Store.Bi[k] >= 1 || snapshot.BiReadings[k][0].N != 1 {
		t.Fatalf("衰減：Bi %g；衰減前的複本不該被改到 %v", m.Store.Bi[k], snapshot.BiReadings[k])
	}

	u := m.Undoable(func() { m.Unlearn("還") })
	if len(m.Store.BiReadings) != 0 || len(m.Store.UniReadings) != 0 {
		t.Fatalf("移除後應沒有讀音紀錄：%v %v", m.Store.BiReadings, m.Store.UniReadings)
	}
	if !m.Restore(u) {
		t.Fatal("復原失敗")
	}
	consistent("復原後")

	u = m.Undoable(func() { learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄞˊ") })
	if len(m.Store.BiReadings[k]) != 2 {
		t.Fatalf("學到第二筆：%v", m.Store.BiReadings[k])
	}
	if !m.Restore(u) || len(m.Store.BiReadings[k]) != 1 || len(m.Store.UniReadings["還"]) != 1 {
		t.Fatalf("復原學習（undo_learn）後應回到一筆：%v %v", m.Store.BiReadings[k], m.Store.UniReadings["還"])
	}
	consistent("復原學習後")

	if st := m.PruneWith(PrunePolicy{Share: 1e9}); st.Bi == 0 || st.Uni == 0 {
		t.Fatalf("測試前提：應清掉計數 %+v", st)
	}
	if len(m.Store.BiReadings) != 0 || len(m.Store.UniReadings) != 0 {
		t.Fatalf("清理後應沒有讀音紀錄：%v %v", m.Store.BiReadings, m.Store.UniReadings)
	}

	s, err := LoadStore(strings.NewReader(`{"Format":8,"Bi":{"要\t還":1},"Uni":{"還":1},"BiReadings":{"要\t還":{"ㄏㄞˊ":1},"要\t環":{"ㄏㄨㄢˊ":1}},"UniReadings":{"環":{"ㄏㄨㄢˊ":1},"還":{}}}`))
	if err != nil || len(s.BiReadings) != 1 || len(s.UniReadings) != 0 {
		t.Fatalf("沒有對應計數或空的讀音紀錄應拿掉：%v %v %v", err, s.BiReadings, s.UniReadings)
	}
}

// 親手選過次要讀音之後，個人化視圖把它的權重改成 1（Readings）：它跟最高一級共用計數，照常學習（同 0.2.16）。
func TestPickedMinorReadingJoinsTopTier(t *testing.T) {
	m := newReadingModel()
	learnReading(m, "", "", "喔", "ㄛ")
	m.Learn(Commit{Syls: zhuyin.ParseReading("ㄨㄛˋ"), Path: []Seg{{Word: "喔", Start: 0, End: 1, Manual: true}}})
	if !m.Store.Readings[pair("喔", "ㄨㄛˋ")] {
		t.Fatal("測試前提：手選應記下個人讀音")
	}
	if len(m.Store.UniReadings) != 0 {
		t.Fatalf("選過的讀音算最高一級，不另外記：%v", m.Store.UniReadings)
	}
	if got, want := arcProb(t, m, lm.BOS, "喔", "ㄨㄛˋ"), m.Prob(lm.BOS, "喔"); got != want {
		t.Errorf("選過 ㄨㄛˋ 之後它的弧 %g，應是全部的計數 %g", got, want)
	}
}

// 詞庫不能依詞面查讀音（沒有 Lookup）：分不出級，照實記讀音鍵，弧只算自己讀音的那一筆。
type noLookup struct{ lexicon.Source }

func TestReadingsWithoutSurfaceLookup(t *testing.T) {
	m := newReadingModel()
	m.Lex = noLookup{m.Lex}
	for range 2 {
		learnReading(m, "", "", "不會", "ㄅㄨˊ ㄏㄨㄟˋ")
	}
	if got := m.Store.UniReadings["不會"]; len(got) != 1 || got[0].Reading != "ㄅㄨˊ ㄏㄨㄟˋ" {
		t.Fatalf("UniReadings[不會] = %v", got)
	}
	e := lexicon.Entry{Surface: "不會", Reading: zhuyin.ParseReading("ㄅㄨˊ ㄏㄨㄟˋ"), PRW: 1}
	if got, want := m.ReadingProb(lm.BOS, e), m.Prob(lm.BOS, "不會"); got != want {
		t.Errorf("打的那個讀音 %g，應是全部的計數 %g", got, want)
	}
}

func TestSameReading(t *testing.T) {
	for _, c := range []struct {
		key, reading string
		want         bool
	}{
		{"ㄏㄞˊ", "ㄏㄞˊ", true}, {"ㄏㄞˊ", "ㄏㄞ", false}, {"ㄏㄞ", "ㄏㄞˊ", false},
		{"ㄔㄨㄥˊ ㄒㄧㄣ", "ㄔㄨㄥˊ ㄒㄧㄣ", true}, {"ㄔㄨㄥˊ ㄒㄧㄣ", "ㄔㄨㄥˊ", false}, {"ㄔㄨㄥˊ", "ㄔㄨㄥˊ ㄒㄧㄣ", false},
		{"ㄔㄨㄥˊㄒㄧㄣ", "ㄔㄨㄥˊ ㄒㄧㄣ", false}, {"", "", false}, {TopReading, "ㄏㄞˊ", false},
	} {
		if got := sameReading(c.key, zhuyin.ParseReading(c.reading)); got != c.want {
			t.Errorf("sameReading(%q, %q) = %v", c.key, c.reading, got)
		}
	}
}

// 格式來回：幾筆紀錄存檔、讀回、再存檔，內容與位元組都相同（依鍵排序，不看學到的先後）。
func TestReadingCountsRoundTrip(t *testing.T) {
	m := newReadingModel()
	learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄨㄢˊ")
	learnReading(m, "要", "ㄧㄠˋ", "還", "ㄏㄞˊ")
	learnReading(m, "跑", "ㄆㄠˇ", "得", "ㄉㄜ˙")
	var first bytes.Buffer
	if err := m.Store.Save(&first); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(first.Bytes(), []byte(`"UniReadings":{"得":{"ㄉㄜ˙":0.25},"還":{"=":0.25,"ㄏㄨㄢˊ":0.25}}`)) {
		t.Fatalf("存檔：%s", first.String())
	}
	saved := bytes.Clone(first.Bytes())
	back, err := LoadStore(&first)
	if err != nil || !reflect.DeepEqual(back, m.Store) {
		t.Fatalf("讀回應相同：%v\n%+v\n%+v", err, back.BiReadings, m.Store.BiReadings)
	}
	var second bytes.Buffer
	if err := back.Save(&second); err != nil || !bytes.Equal(second.Bytes(), saved) {
		t.Fatalf("再存一次位元組應相同：%v", err)
	}
}
