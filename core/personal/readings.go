package personal

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 學到的計數帶讀音（#375，user.json 格式 8）。
//
// Bi、Uni 以詞面為鍵：語言模型問的是「這個前文後面接哪個詞」，分母（Ctx、Total）、清理、補全證據與「靈犀學到的」
// 都以詞為單位，這些不變。但計數是用某一個讀音打出來的：單獨回過幾次「喔」（ㄛ）的人，打 ㄨㄛˋ 時並沒有更想要
// 「喔」；學過「都市」（ㄉㄨ ㄕˋ）的人打 ㄉㄡ ㄕˋ 要的是「都是」（#373 只在解碼時把單字的次要讀音封頂）。
// BiReadings、UniReadings 記下每筆計數裡各讀音佔多少，解碼時一條弧只算屬於它的讀音的部分（ReadingProb）。
//
// 讀音分三級（learnedKey）：
//
//   - 最高一級：讀音權重等於這個詞最大的權重。同一級的讀音共用計數——不會 ㄅㄨˋ／ㄅㄨˊ、我們 ㄇㄣ˙／ㄇㄣˊ 是變調
//     與輕聲，同一個人兩種都會打，分開記只會稀釋學習；#373 的問題是低一級的讀音搶位，同級之間沒有。
//   - 較低的非次要讀音（規則讀音 0.2、通行音 0.5）與單字的次要讀音（0.1 以下）：各記各的。
//
// 沒有記讀音的部分（計數減去各筆紀錄的和）是「不分讀音」：格式 7 以前留下的計數、聯想詞（LearnFollow，沒有打讀音），
// 以及用最高一級打、而這個詞沒有別的非次要讀音時（絕大多數的詞，兩種算法結果相同，不另外記）。
// 不分讀音的計數照 0.2.16 的規則：算在這個詞所有非次要讀音的弧上，單字的次要讀音不算。
// 升級時不必轉換舊資料，舊計數的效果跟 0.2.16 相同，之後隨衰減淡出、由新計數取代。

// ReadingCount 是某個讀音（zhuyin.Key）下的權重和。
type ReadingCount struct {
	Reading string
	N       float64
}

// ReadingCounts 是一筆計數裡各讀音的部分，依讀音鍵排序（存檔再讀回來順序相同）。存檔寫成 {"讀音鍵": 權重和}。
// 內容不就地修改（每次改動換一份新的），Store.Clone 與復原用的複本可以共用。
type ReadingCounts []ReadingCount

func (c ReadingCounts) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, x := range c {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(x.Reading)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(x.N)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (c *ReadingCounts) UnmarshalJSON(data []byte) error {
	var m map[string]float64
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	out := make(ReadingCounts, 0, len(m))
	for k, v := range m {
		if k != "" && v > 0 {
			out = append(out, ReadingCount{k, v})
		}
	}
	slices.SortFunc(out, func(a, b ReadingCount) int { return strings.Compare(a.Reading, b.Reading) })
	*c = out
	return nil
}

// sameReading 回報 key（zhuyin.Key 的格式）是不是 reading，不另外配置字串。
func sameReading(key string, reading []zhuyin.Syllable) bool {
	for i, y := range reading {
		if i > 0 {
			if len(key) == 0 || key[0] != ' ' {
				return false
			}
			key = key[1:]
		}
		if !strings.HasPrefix(key, string(y)) {
			return false
		}
		key = key[len(y):]
	}
	return key == "" && len(reading) > 0
}

// add 回傳加上 reading 的 weight 之後的新內容。
func (c ReadingCounts) add(reading string, weight float64) ReadingCounts {
	out := make(ReadingCounts, len(c), len(c)+1)
	copy(out, c)
	for i := range out {
		if out[i].Reading == reading {
			out[i].N += weight
			return out
		}
	}
	out = append(out, ReadingCount{reading, weight})
	slices.SortFunc(out, func(a, b ReadingCount) int { return strings.Compare(a.Reading, b.Reading) })
	return out
}

func (c ReadingCounts) scaled(factor float64) ReadingCounts {
	out := make(ReadingCounts, len(c))
	for i, x := range c {
		out[i] = ReadingCount{x.Reading, x.N * factor}
	}
	return out
}

func sameReadingCounts(a, b ReadingCounts) bool { return slices.Equal(a, b) }

// cleanReadings 在讀檔後補上空的表，並拿掉沒有對應計數的讀音紀錄（手改過的檔）。
func (s *Store) cleanReadings() {
	if s.BiReadings == nil {
		s.BiReadings = map[string]ReadingCounts{}
	}
	if s.UniReadings == nil {
		s.UniReadings = map[string]ReadingCounts{}
	}
	for k, v := range s.BiReadings {
		if _, ok := s.Bi[k]; !ok || len(v) == 0 {
			delete(s.BiReadings, k)
		}
	}
	for w, v := range s.UniReadings {
		if _, ok := s.Uni[w]; !ok || len(v) == 0 {
			delete(s.UniReadings, w)
		}
	}
}

// minorWeight 是單字次要讀音的讀音權重上限（同 decode 的 minorReading）：詞庫的可考讀音（#320 之後是 min(0.1, …)）。
const minorWeight = 0.1

// TopReading 是讀音紀錄裡「最高一級的讀音」那一筆的鍵（不是合法的音節，不會跟讀音鍵相撞）。
const TopReading = "="

// minorEntry 回報 e 是不是單字的次要讀音（同 decode 的 minorReading）。
func minorEntry(e lexicon.Entry) bool {
	return len(e.Reading) == 1 && !e.Correction && float32(e.PRW) <= float32(minorWeight)
}

// wordTiers 是一個詞在詞庫裡的讀音分級：top 是最大的讀音權重（最高一級）；lower 是另有低於最高一級、但不是次要讀音的
// 讀音（都市 的規則讀音 ㄉㄡ ㄕˋ 0.2、還 的 ㄏㄨㄢˊ 0.5）；known 是詞庫查得到這個詞。
type wordTiers struct {
	top   float32
	lower bool
	known bool
}

// maxTierMemo 是 tierMemo 的上限，超過就清掉重查。
const maxTierMemo = 4096

// tiers 查 w 的讀音分級；詞庫不能依詞面查讀音時 ok 為 false。結果只跟詞庫有關，記在 tierMemo。
func (m *Model) tiers(w string) (t wordTiers, ok bool) {
	lookup, can := m.Lex.(interface{ Lookup(string) []lexicon.Entry })
	if !can {
		return wordTiers{}, false
	}
	if reflect.ValueOf(m.Lex).Comparable() {
		if m.tierLex != m.Lex {
			m.tierMemo, m.tierLex = nil, m.Lex
		}
		if t, hit := m.tierMemo[w]; hit {
			return t, true
		}
	}
	es := lookup.Lookup(w)
	for _, e := range es {
		if !e.Correction {
			t.top, t.known = max(t.top, float32(e.PRW)), true
		}
	}
	for _, e := range es {
		if !e.Correction && float32(e.PRW) < t.top && !minorEntry(e) {
			t.lower = true
		}
	}
	if reflect.ValueOf(m.Lex).Comparable() {
		if m.tierMemo == nil || len(m.tierMemo) >= maxTierMemo {
			m.tierMemo = map[string]wordTiers{}
		}
		m.tierMemo[w] = t
	}
	return t, true
}

// learnedKey 是用讀音 rk 打出 w 的這筆計數要記在哪個鍵：空字串是不另外記（不分讀音），TopReading 是最高一級的
// 讀音共用的那一筆，其餘是讀音鍵本身。
//
//   - 最高一級（讀音權重等於這個詞最大的權重；親手選過的讀音、自訂詞與個人片語的讀音在個人化視圖是 1，也算）：
//     這個詞沒有別的非次要讀音時不另外記——不分讀音的計數只會算在最高一級上；有的話記在 TopReading，才不會算到
//     那些較低的讀音上。
//   - 較低的讀音（規則讀音、通行音）與單字的次要讀音：記在自己的讀音鍵。
//   - 詞庫不能依詞面查讀音、或查不到這個讀音：照實記讀音鍵。
func (m *Model) learnedKey(w, rk string) string {
	if rk == "" {
		return ""
	}
	t, ok := m.tiers(w)
	if !ok {
		return rk
	}
	weight := float32(-1)
	if m.Store.Readings[pair(w, rk)] || m.Store.Phrases[w] == rk || m.vocabLen() > 0 && m.Vocab.HasReading(w, rk) {
		weight = 1
	} else if lookup, can := m.Lex.(interface{ Lookup(string) []lexicon.Entry }); can {
		for _, e := range lookup.Lookup(w) {
			if !e.Correction && zhuyin.Key(e.Reading) == rk {
				weight = max(weight, float32(e.PRW))
			}
		}
	}
	switch {
	case weight < 0:
		return rk
	case weight >= t.top:
		if t.lower {
			return TopReading
		}
		return ""
	}
	return rk
}

// learnedReading 是學習時的讀音鍵：syls 不是真的讀音（空的、帶沒打聲調或簡拼的記號、不是合法音節）時是空字串，
// 這筆計數就不分讀音。
func learnedReading(syls []zhuyin.Syllable) string {
	if len(syls) == 0 {
		return ""
	}
	for _, y := range syls {
		if y.Untoned() || !y.Valid() {
			return ""
		}
	}
	return zhuyin.Key(syls)
}

// noteReading 記下剛加在 Bi[left, w]、Uni[w] 的 weight 是用讀音 rk 打出來的（observe 之後呼叫）。
func (m *Model) noteReading(left, w, rk string, weight float64) {
	if weight <= 0 {
		return
	}
	key := m.learnedKey(w, rk)
	if key == "" {
		return
	}
	s := m.Store
	r := m.recording()
	k := pair(left, w)
	note(r.biReadings, s.BiReadings, k)
	note(r.uniReadings, s.UniReadings, w)
	if s.BiReadings == nil {
		s.BiReadings = map[string]ReadingCounts{}
	}
	if s.UniReadings == nil {
		s.UniReadings = map[string]ReadingCounts{}
	}
	s.BiReadings[k] = s.BiReadings[k].add(key, weight)
	s.UniReadings[w] = s.UniReadings[w].add(key, weight)
}

// portion 是總量 total 的計數裡算在詞條 e 這個讀音上的部分（c 是那筆計數的讀音紀錄）。
// 沒有紀錄時全部不分讀音：單字的次要讀音不算，其餘全算。有紀錄時，最高一級的讀音算 TopReading 那一筆，
// 其餘算自己讀音鍵那一筆；剩下不分讀音的部分一樣只有次要讀音不算。
func (m *Model) portion(c ReadingCounts, total float64, e lexicon.Entry) float64 {
	minor := minorEntry(e)
	if len(c) == 0 {
		if minor {
			return 0
		}
		return total
	}
	top := false
	if !minor && !e.Correction {
		if t, ok := m.tiers(e.Surface); ok && float32(e.PRW) >= t.top {
			top = true
		}
	}
	mine, sum := 0.0, 0.0
	for _, x := range c {
		sum += x.N
		if top && x.Reading == TopReading || sameReading(x.Reading, e.Reading) {
			mine += x.N
		}
	}
	if sum > total { // 不該發生（手改過的檔）：等比例縮回
		if sum <= 0 {
			return 0
		}
		return mine * total / sum
	}
	if !minor {
		mine += total - sum
	}
	return mine
}

// ReadingProb 是 Prob(left, e.Surface)，但學到的計數只算屬於詞條 e 這個讀音的（見本檔開頭）。解碼器對每條弧用它的
// 詞條查（decode.ReadingAware）。沒有讀音紀錄的詞（絕大多數）：e 不是單字的次要讀音時與 Prob 相同，是的話與沒學過
// 這個詞相同。
func (m *Model) ReadingProb(left string, e lexicon.Entry) float64 {
	return m.readingProbWith(left, e, m.LM.Bi(left, e.Surface), m.sysUni(e.Surface))
}

// UnigramReadingProb 是 ReadingProb 對應 UnigramProb 的版本（系統語言模型不看 left 的配對）。
func (m *Model) UnigramReadingProb(left string, e lexicon.Entry) float64 {
	return m.readingProbWith(left, e, 0, m.sysUni(e.Surface))
}

// UnigramReadingProbOf 是 UnigramReadingProb，系統的詞頻由呼叫端給（CharUnigrams 的字頻，同 UnigramProbOf）。
func (m *Model) UnigramReadingProbOf(left string, e lexicon.Entry, uni float64) float64 {
	return m.readingProbWith(left, e, 0, uni)
}

func (m *Model) readingProbWith(left string, e lexicon.Entry, bi, uni float64) float64 {
	s := m.Store
	w := e.Surface
	plain := !minorEntry(e) // 沒有任何讀音紀錄時，非次要讀音就是全部的計數，不必查
	cu := s.Uni[w]
	if cu != 0 && (!plain || len(s.UniReadings) > 0) {
		cu = m.portion(s.UniReadings[w], cu, e)
	}
	pUni := (cu + m.P.KappaUni*uni) / (s.Total + m.P.KappaUni)
	pSys := m.P.Mu*bi + (1-m.P.Mu)*pUni
	ctx := s.Ctx[left]
	if ctx == 0 {
		return pSys
	}
	kappa := m.kappa(left)
	k := pair(left, w)
	cb := s.Bi[k]
	if cb != 0 && (!plain || len(s.BiReadings) > 0) {
		cb = m.portion(s.BiReadings[k], cb, e)
	}
	return (cb + kappa*pSys) / (ctx + kappa)
}

// ReadingTerms 實作 decode.ReadingAware：(PriorMass(left, w), ReadingProb(left, e))，系統的 bigram 與 unigram 只查一次。
// self 不是 m 本身時（包著 Model 的評分器沿用了這個方法，它自己的 Prob、PriorMass 可能不同）回傳 false，
// 解碼器改用不看讀音的算法。
func (m *Model) ReadingTerms(self any, left string, e lexicon.Entry) (prior, prob float64, ok bool) {
	if self != any(m) {
		return 0, 0, false
	}
	bi, uni := m.LM.Bi(left, e.Surface), m.sysUni(e.Surface)
	return m.priorMassWith(left, m.systemWith(bi, uni)), m.readingProbWith(left, e, bi, uni), true
}

// ArcProb 實作 decode.ReadingAware：ReadingProb，self 的意義同 ReadingTerms。
func (m *Model) ArcProb(self any, left string, e lexicon.Entry) (float64, bool) {
	if self != any(m) {
		return 0, false
	}
	return m.readingProbWith(left, e, m.LM.Bi(left, e.Surface), m.sysUni(e.Surface)), true
}
