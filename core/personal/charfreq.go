package personal

import (
	"reflect"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
	"weak"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 含詞內的字頻（#374）。
//
// 語言模型的 unigram 是「詞」的頻率：語料先照詞庫斷詞再計數，匯入的字頻也先扣掉這個字在已收的詞裡出現的次數
// （importer.FreeCounts）。單字的 unigram 因此是它「不在任何已收的詞裡」的次數。整句解碼要的就是這個數字；
// 但只打一個音節、沒有任何前後文時，使用者要哪個字跟它有沒有被收進詞裡無關，拿它來排會把常用字排到後面：
//
//   - 常用字多半出現在詞裡，剩下的次數反而少：ㄇㄧㄣ 的「民」（人民、民主、民眾）輸給「敏」。
//   - 幾乎不成詞的字，全部的次數都算在單字上：新聞裡的「卅」（五時卅分）贏過「薩」（披薩、菩薩）。
//   - 破音字的單字詞頻不分讀音：ㄓㄠ 的「著」拿的是 ㄓㄜ˙ 的次數乘上讀音權重。
//
// 字頻把詞裡的次數加回來，而且照讀音分開：字 c 讀 base（不分聲調）的字頻，是讀音裡 c 讀 base 的每個詞的詞頻
// 乘上那個讀音的權重，全部加起來（單字自己也算一個詞）。小麥注音的單字頻率本來就是字在語料裡出現的總次數
// （phrase.occ），扣掉詞是我們匯入時做的。
//
// 資料包裡沒有這張表，由詞庫與 unigram 算出來：整份詞庫照詞面走一遍（lexicon.BySurface），所有音節的表一次建好，
// 之後只查表。建表要幾十毫秒，不該落在按鍵上：宿主在載入後、會用到的時候（開了「不打聲調也能選字」、漢語拼音）
// 先在背景呼叫 PrepareCharFrequency。還沒建好就用到時原地建（或等背景那一次建完），所以結果跟有沒有預先建、
// 誰先到無關，測試與重播都是確定的。同一份詞庫與語言模型的 Model 共用一張表（charTables）。

// charStat 是一個字讀一個音節（不分聲調）的統計。
type charStat struct {
	char rune
	mass float64 // 含這個字讀這個音的詞的詞頻（扣掉平滑值）× 讀音權重，全部加起來
	top  float64 // 這個字的單字詞條在這個音節各聲調裡最大的讀音權重
}

// charTable 是一份詞庫＋語言模型的字頻表。建好之後 byBase 不再改動；rows 在 charFreqMu 底下讀寫。
// 每個音節是一段連續的陣列（一個字 24 個位元組），不用字串當鍵的 map，省記憶體。
type charTable struct {
	lex, lm  any
	baseline float64
	// byBase 不分聲調（鍵是不帶聲調的音節），給沒打聲調的單一音節用（#374）。
	byBase map[zhuyin.Syllable][]charStat
	// rows 是 CharUnigrams 對一組音節算好的結果（鍵是音節接起來）。自訂詞的下限每個 Model 不同，不在裡面（見 Of）。
	rows map[string]map[string]float64
}

// charFreqMu 保護 charTables 與每張表的 rows。建表時握著，同時要用字頻的按鍵等它。
var charFreqMu sync.Mutex

// charTables 是整個程序共用的字頻表：同一份詞庫與語言模型的 Model（手機的 bridge 有兩個引擎）共用一張，只建一次。
// 這裡只留弱參照，真正拿著表的是用過它的 Model（Model.charFreq）：換了資料包、舊的 Model 都放掉之後，舊的表
// 連同它參照的詞庫一起被回收，不會一直留在這裡。
var charTables []weak.Pointer[charTable]

// maxCharRows 是 rows 最多記幾組音節；超過就清掉重記（一組是一個音節，或簡拼、九宮格的一串音節）。
const maxCharRows = 512

// uniBaseline 是語言模型裡「沒有觀察到次數的詞」的 unigram（編譯時的平滑值）；字頻不算這一份，否則出現在上萬個
// 路名、里名裡的字（路、里、安）光靠平滑值就排到前面。模型沒有這項資訊時是 0。
func (m *Model) uniBaseline() float64 {
	if b, ok := m.LM.(interface{ UniBaseline() float64 }); ok {
		return b.UniBaseline()
	}
	return 0
}

// PrepareCharFrequency 建好字頻表（已經建好就什麼都不做，別的 Model 用同一份詞庫與語言模型建過也算）。可以跟按鍵處理同時在另一個 goroutine 呼叫：它只讀
// 詞庫與語言模型，建好才整份換上；這時按鍵剛好要用字頻的話等它建完。詞庫不能照詞面走訪時不建，字頻一律查不到。
func (m *Model) PrepareCharFrequency() {
	charFreqMu.Lock()
	defer charFreqMu.Unlock()
	m.charTableLocked()
}

// charTableLocked 回傳這個 Model 的字頻表：自己拿著的、別的 Model 建過的，都沒有才建。呼叫時握著 charFreqMu。
func (m *Model) charTableLocked() *charTable {
	scan, ok := m.Lex.(lexicon.BySurface)
	if !ok || !reflect.ValueOf(m.Lex).Comparable() || !reflect.ValueOf(m.LM).Comparable() {
		return nil // 身分無法比較時沒辦法知道表是不是還有效
	}
	baseline := m.uniBaseline()
	fits := func(t *charTable) bool {
		return t != nil && t.lex == any(m.Lex) && t.lm == any(m.LM) && t.baseline == baseline
	}
	if fits(m.charFreq) {
		return m.charFreq
	}
	live := charTables[:0]
	var found *charTable
	for _, w := range charTables {
		if t := w.Value(); t != nil {
			live = append(live, w)
			if fits(t) {
				found = t
			}
		}
	}
	clear(charTables[len(live):])
	charTables = live
	if found == nil {
		found = &charTable{lex: m.Lex, lm: m.LM, baseline: baseline, byBase: buildCharTable(scan, m.LM, baseline)}
		charTables = append(charTables, weak.Make(found))
	}
	m.charFreq = found
	return found
}

// buildCharTable 照詞面走一遍詞庫，算出每個音節（不分聲調）每個單字的統計。
func buildCharTable(scan lexicon.BySurface, sys lm.System, baseline float64) map[zhuyin.Syllable][]charStat {
	// 帶聲調的音節 → 不帶聲調的寫法的編號（names 的索引）；次數依（編號、字）累加，鍵是一個整數。
	var names []zhuyin.Syllable
	ids, toned := map[zhuyin.Syllable]uint32{}, map[zhuyin.Syllable]uint32{}
	baseOf := func(y zhuyin.Syllable) uint32 {
		id, ok := toned[y]
		if !ok {
			b := y.Base()
			if id, ok = ids[b]; !ok {
				id = uint32(len(names))
				ids[b], names = id, append(names, b)
			}
			toned[y] = id
		}
		return id
	}
	key := func(base uint32, c rune) uint64 { return uint64(base)<<32 | uint64(uint32(c)) }
	type occurrence struct {
		pos    int
		base   uint32
		weight float64
	}
	mass := map[uint64]float64{}
	byBase := map[zhuyin.Syllable][]charStat{}
	var seen []occurrence
	// see 記下這個詞在 pos 讀 id 的權重：同一個位置、同一個音節只留最大的。
	see := func(pos int, id uint32, weight float64) {
		for j := range seen {
			if seen[j].pos == pos && seen[j].base == id {
				seen[j].weight = max(seen[j].weight, weight)
				return
			}
		}
		seen = append(seen, occurrence{pos, id, weight})
	}
	scan.EachSurface(func(surface string, entries []lexicon.Entry) {
		n := utf8.RuneCountInString(surface)
		// 同一個詞有好幾個讀音（輕聲、變調、破音字的規則讀音）時，同一個位置、同一個音節只算一次，取權重最大的讀音。
		seen = seen[:0]
		for _, e := range entries {
			if e.Correction || n != len(e.Reading) {
				continue
			}
			for i, y := range e.Reading {
				see(i, baseOf(y), e.PRW)
			}
		}
		if len(seen) == 0 {
			return
		}
		if n == 1 {
			r, _ := utf8.DecodeRuneInString(surface)
			for _, o := range seen {
				byBase[names[o.base]] = append(byBase[names[o.base]], charStat{char: r, top: o.weight})
			}
		}
		u := sys.Uni(surface) - baseline
		if u <= 0 {
			return
		}
		pos := 0
		for _, c := range surface {
			for _, o := range seen {
				if o.pos == pos {
					mass[key(o.base, c)] += u * o.weight
				}
			}
			pos++
		}
	})
	// 只有自己能當單字候選的字才留；只在詞裡讀這個音的字不會出現在單字候選。
	for y, t := range byBase {
		t = slices.Clip(t)
		for i := range t {
			t[i].mass = mass[key(ids[y], t[i].char)]
		}
		byBase[y] = t
	}
	return byBase
}

// CharUnigrams 是單字讀某幾個音節（不帶聲調）時，代替單字詞頻的 unigram：含詞內的字頻。
type CharUnigrams struct {
	m   *Model
	row map[string]float64
}

// CharUnigrams 回傳 bases 這幾個音節的字頻；詞庫不能照詞面走訪時每個字都查不到，呼叫端照原來的詞頻。
//
// 一個字的值是它讀這幾個音節裡最高的字頻，除以它在這幾個音節最大的讀音權重：解碼照常乘上讀音權重之後，權重最大的
// 那個讀音剛好是字頻，其他讀音不會超過它。單字自己那一份平滑值照留，所以不低於原來的單字詞頻，沒有次數的字彼此的
// 順序也不變。
func (m *Model) CharUnigrams(bases []zhuyin.Syllable) CharUnigrams {
	out := CharUnigrams{m: m}
	if len(bases) == 0 {
		return out
	}
	charFreqMu.Lock()
	defer charFreqMu.Unlock()
	f := m.charTableLocked()
	if f == nil {
		return out
	}
	var b strings.Builder
	for _, y := range bases {
		b.WriteString(string(y))
		b.WriteByte(' ')
	}
	id := b.String()
	if row, ok := f.rows[id]; ok {
		out.row = row
		return out
	}
	// score 是乘上讀音權重之後的分數（字頻加上單字自己那一份平滑值）。
	score := func(c string, st charStat) float64 { return min(m.LM.Uni(c), f.baseline)*st.top + st.mass }
	type best struct{ score, top float64 }
	chars := map[string]best{}
	for _, y := range bases {
		for _, st := range f.byBase[y] {
			if st.top <= 0 {
				continue
			}
			c := string(st.char)
			cur := chars[c]
			chars[c] = best{max(cur.score, score(c, st)), max(cur.top, st.top)}
		}
	}
	row := make(map[string]float64, len(chars))
	for c, x := range chars {
		row[c] = x.score / x.top
	}
	if f.rows == nil || len(f.rows) >= maxCharRows {
		f.rows = map[string]map[string]float64{}
	}
	f.rows[id] = row
	out.row = row
	return out
}

// Of 回傳單字 w 的字頻；自訂詞的下限照算。w 不是單字，或在這幾個音節沒有單字詞條時回傳 false。
func (c CharUnigrams) Of(w string) (float64, bool) {
	u, ok := c.row[w]
	if ok && c.m.vocabLen() > 0 {
		u = max(u, c.m.sysUni(w))
	}
	return u, ok
}

// UnigramProbOf、UnigramSystemProbOf、UnigramPriorMassOf 是 UnigramProb、UnigramSystemProb、UnigramPriorMass，
// 系統的詞頻由呼叫端給（CharUnigrams 的字頻）。
func (m *Model) UnigramProbOf(left, w string, uni float64) float64 {
	return m.probWith(left, w, 0, uni)
}

func (m *Model) UnigramSystemProbOf(uni float64) float64 { return m.systemWith(0, uni) }

func (m *Model) UnigramPriorMassOf(left string, uni float64) float64 {
	return m.priorMassWith(left, m.systemWith(0, uni))
}
