package lm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/binfmt"
)

// Compact 是緊湊的唯讀語言模型。詞依字串排序，unigram 以二分搜尋查詢。
//
// bigram 依（前詞, 後詞）排序，前詞由 leftStart 隱含：每筆只存後詞 ID（v2 為 24 bits，v3 為 18 bits）與
// 量化後的機率（1 位元組，log10 刻度），仍可在同一前詞的一段內二分搜尋。
type Compact struct {
	bucket    map[rune][2]uint32 // 首字 → 以該字開頭的詞在排序陣列中的範圍（載入時重建）
	strs      string
	off       []uint32 // 第 i 個詞 = strs[off[i]:off[i+1]]；len = 詞數+1
	uni       []float32
	leftStart []uint32 // 以第 i 個詞為前詞的 bigram 位於 [leftStart[i], leftStart[i+1])；len = 詞數+1
	right     []byte   // 後詞 ID（小端序）
	packed    bool     // v3 連續排列 18 位元
	q         []byte   // 每筆 1 位元組的量化 log10 機率

	charMass     []float32 // 基本漢字區，含詞中各位置的字頻（#380）
	quantileOnce sync.Once // UniQuantileByLen 第一次用到時才算
	quantile     []float64
	baselineOnce sync.Once // UniBaseline 第一次用到時才算
	baseline     float64
}

// 量化：log10 P ∈ [−qRange, 0] 對應到 0..255；一階約 0.031（相對誤差至多約 ±3.6%）。
const qRange = 8.0

func quantize(p float64) byte {
	x := -math.Log10(p) / qRange * 255
	return byte(math.Min(255, math.Max(0, math.Round(x))))
}

func dequantize(b byte) float64 { return math.Pow(10, -float64(b)/255*qRange) }

// qTable 預先算好 256 個量化值的機率。
var qTable = func() (t [256]float64) {
	for i := range t {
		t[i] = dequantize(byte(i))
	}
	return
}()

// BuildCompact 由 unigram 與 bigram 建出 Compact。bigram 的兩個詞都必須有 unigram。
func BuildCompact(uni map[string]float64, bi map[[2]string]float64) (*Compact, error) {
	words := make([]string, 0, len(uni))
	for w, p := range uni {
		if !(p > 0 && p <= 1) {
			return nil, fmt.Errorf("%q 的機率 %g 不在 (0,1]", w, p)
		}
		words = append(words, w)
	}
	sort.Strings(words)
	if len(words) >= 1<<24 {
		return nil, errors.New("詞數超過 3 位元組 ID 的上限")
	}
	c := &Compact{}
	var sb strings.Builder
	for _, w := range words {
		c.off = append(c.off, uint32(sb.Len()))
		sb.WriteString(w)
		c.uni = append(c.uni, float32(uni[w]))
	}
	c.off = append(c.off, uint32(sb.Len()))
	c.strs = sb.String()
	c.index()
	type pair struct {
		l, r uint32
		q    byte
	}
	ps := make([]pair, 0, len(bi))
	for k, p := range bi {
		l, okl := c.find(k[0])
		w, okw := c.find(k[1])
		if !okl || !okw {
			return nil, fmt.Errorf("bigram %q→%q 的詞沒有 unigram", k[0], k[1])
		}
		if !(p > 0 && p <= 1) {
			return nil, fmt.Errorf("bigram %q→%q 的機率 %g 不在 (0,1]", k[0], k[1], p)
		}
		ps = append(ps, pair{uint32(l), uint32(w), quantize(p)})
	}
	sort.Slice(ps, func(a, b int) bool {
		if ps[a].l != ps[b].l {
			return ps[a].l < ps[b].l
		}
		return ps[a].r < ps[b].r
	})
	c.leftStart = make([]uint32, len(words)+1)
	c.right = make([]byte, 3*len(ps))
	c.q = make([]byte, len(ps))
	k := 0
	for i := range words {
		c.leftStart[i] = uint32(k)
		for k < len(ps) && int(ps[k].l) == i {
			c.right[3*k], c.right[3*k+1], c.right[3*k+2] = byte(ps[k].r), byte(ps[k].r>>8), byte(ps[k].r>>16)
			c.q[k] = ps[k].q
			k++
		}
	}
	c.leftStart[len(words)] = uint32(k)
	return c, nil
}

func (c *Compact) rightAt(i int) uint32 {
	if c.packed {
		// 四筆佔九個位元組，起點依序偏移 0、2、4、6 bits。最大也只跨三個位元組。
		j := 2*i + i/4
		v := uint32(c.right[j]) | uint32(c.right[j+1])<<8 | uint32(c.right[j+2])<<16
		return (v >> (2 * (i % 4))) & ((1 << 18) - 1)
	}
	return uint32(c.right[3*i]) | uint32(c.right[3*i+1])<<8 | uint32(c.right[3*i+2])<<16
}

// index 建立首字分桶：以同一個字開頭的詞在排序後是連續的一段。
func (c *Compact) index() {
	c.bucket = map[rune][2]uint32{}
	c.charMass = make([]float32, hanEnd-hanStart)
	for i, p := range c.uni {
		word := c.word(i)
		if !strings.HasPrefix(word, "<#") {
			for _, ch := range word {
				if ch >= hanStart && ch < hanEnd {
					c.charMass[ch-hanStart] += p
				}
			}
		}
		r, _ := utf8.DecodeRuneInString(word)
		b, ok := c.bucket[r]
		if !ok {
			b[0] = uint32(i)
		}
		b[1] = uint32(i + 1)
		c.bucket[r] = b
	}
}

func (c *Compact) word(i int) string { return c.strs[c.off[i]:c.off[i+1]] }

func (c *Compact) find(w string) (int, bool) {
	r, _ := utf8.DecodeRuneInString(w)
	b, ok := c.bucket[r]
	if !ok {
		return 0, false
	}
	lo, hi := int(b[0]), int(b[1])
	i := lo + sort.Search(hi-lo, func(k int) bool { return c.word(lo+k) >= w })
	return i, i < hi && c.word(i) == w
}

// ID 回傳詞在排序陣列中的位置（C 讀端的詞 ID），沒有這個詞回傳 false。
func (c *Compact) ID(w string) (uint32, bool) {
	i, ok := c.find(w)
	return uint32(i), ok
}

// FileCRC 回傳資料檔結尾的 CRC32（詞庫檔用它記錄配對的語言模型）；檔案太短回傳 0。
func FileCRC(b []byte) uint32 {
	if len(b) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(b[len(b)-4:])
}

func (c *Compact) Uni(w string) float64 {
	if i, ok := c.find(w); ok {
		return float64(c.uni[i])
	}
	return Unseen
}

func (c *Compact) Bi(left, w string) float64 {
	if len(c.q) == 0 {
		return 0
	}
	l, okl := c.find(left)
	if !okl || c.leftStart[l] == c.leftStart[l+1] {
		return 0
	}
	r, okr := c.find(w)
	if !okr {
		return 0
	}
	lo, hi := int(c.leftStart[l]), int(c.leftStart[l+1])
	i := lo + sort.Search(hi-lo, func(k int) bool { return c.rightAt(lo+k) >= uint32(r) })
	if i < hi && c.rightAt(i) == uint32(r) {
		return qTable[c.q[i]]
	}
	return 0
}

// HasLeft 回報是否有以 left 為前詞的 bigram。
func (c *Compact) HasLeft(left string) bool {
	if len(c.q) == 0 {
		return false
	}
	l, ok := c.find(left)
	return ok && c.leftStart[l] != c.leftStart[l+1]
}

// Successors 列出以 left 為前詞的 bigram 後詞與量化後的機率。
func (c *Compact) Successors(left string, fn func(w string, p float64)) {
	l, ok := c.find(left)
	if !ok || len(c.q) == 0 {
		return
	}
	for i := int(c.leftStart[l]); i < int(c.leftStart[l+1]); i++ {
		fn(c.word(int(c.rightAt(i))), qTable[c.q[i]])
	}
}

// EachBigram 依前詞、後詞的順序列出所有 bigram 與量化後的機率，供離線檢查（例如單字排序閘門）使用。
func (c *Compact) EachBigram(fn func(left, w string, p float64)) {
	for l := 0; l+1 < len(c.leftStart); l++ {
		for i := int(c.leftStart[l]); i < int(c.leftStart[l+1]); i++ {
			fn(c.word(l), c.word(int(c.rightAt(i))), qTable[c.q[i]])
		}
	}
}

// Words 與 Bigrams 回傳規模，供報告使用。
func (c *Compact) Words() int   { return len(c.uni) }
func (c *Compact) Bigrams() int { return len(c.q) }

const (
	magic          = "ZUINLM\x00\x00"
	version        = 2
	packedVersion  = 3
	maxPackedWords = 1 << 18
)

// EncodeDesktop 只在桌面打包時重排後詞 ID，機率與索引逐位元保留。
// 詞表過大時沿用 v2，不截斷 ID。每四筆剛好九個 bytes，尾端不足四筆補零。
func (c *Compact) EncodeDesktop() []byte {
	if c.packed || len(c.uni) > maxPackedWords {
		return c.Encode()
	}
	n := len(c.q)
	right := make([]byte, 2*n+(n+3)/4)
	for i := range c.q {
		j := 2*i + i/4
		v := c.rightAt(i) << (2 * (i % 4))
		right[j] |= byte(v)
		right[j+1], right[j+2] = byte(v>>8), byte(v>>16)
	}
	return c.encode(packedVersion, right)
}

func (c *Compact) Encode() []byte {
	v := uint32(version)
	if c.packed {
		v = packedVersion
	}
	return c.encode(v, c.right)
}

func (c *Compact) encode(v uint32, right []byte) []byte {
	w := binfmt.NewWriter(magic, v)
	w.String(c.strs)
	w.U32s(c.off)
	w.F32s(c.uni)
	w.U32s(c.leftStart)
	w.Bytes8(right)
	w.Bytes8(c.q)
	return w.Finish()
}

func DecodeCompact(b []byte) (*Compact, error) {
	v := uint32(version)
	if len(b) >= 12 && binary.LittleEndian.Uint32(b[8:]) == packedVersion {
		v = packedVersion
	}
	r := binfmt.NewReader(b, magic, v)
	c := &Compact{packed: v == packedVersion, strs: r.String(), off: r.U32s(), uni: r.F32s(), leftStart: r.U32s(), right: r.Bytes8(), q: r.Bytes8()}
	if err := r.Done(); err != nil {
		return nil, err
	}
	n := len(c.uni)
	count := uint64(len(c.q))
	size := 3 * count
	if c.packed {
		size = (18*count + 7) / 8
	}
	if n >= 1<<24 || (c.packed && n > maxPackedWords) || len(c.off) != n+1 || len(c.leftStart) != n+1 ||
		uint64(len(c.right)) != size || c.leftStart[0] != 0 || uint64(c.leftStart[n]) != count {
		return nil, errors.New("資料檔各欄長度不一致")
	}
	if c.off[0] != 0 || uint64(c.off[n]) != uint64(len(c.strs)) {
		return nil, errors.New("詞表起迄位移不符")
	}
	if c.packed && count%4 != 0 && c.right[len(c.right)-1]>>(2*(count%4)) != 0 {
		return nil, errors.New("bigram 後詞 ID 的尾端補位非零")
	}
	for i := 0; i < n; i++ {
		// 用 uint64 比較：32 位元平台上 int(uint32) 會把大位移變成負數而通過檢查
		if c.off[i] > c.off[i+1] || uint64(c.off[i+1]) > uint64(len(c.strs)) {
			return nil, fmt.Errorf("詞 %d 的位移超出範圍", i)
		}
		if i > 0 && c.word(i-1) >= c.word(i) {
			return nil, errors.New("詞表未排序")
		}
		if c.leftStart[i] > c.leftStart[i+1] || uint64(c.leftStart[i+1]) > count {
			return nil, errors.New("bigram 索引未排序")
		}
		for k := int(c.leftStart[i]); k < int(c.leftStart[i+1]); k++ {
			if int(c.rightAt(k)) >= n || (k > int(c.leftStart[i]) && c.rightAt(k-1) >= c.rightAt(k)) {
				return nil, errors.New("bigram 後詞 ID 超出範圍或未排序")
			}
		}
	}
	c.index()
	return c, nil
}

// Entries 讓 Mem 可以轉成 Compact。
func (m *Mem) Entries() (map[string]float64, map[[2]string]float64) { return m.uni, m.bi }
