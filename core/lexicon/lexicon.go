// Package lexicon 提供依讀音查詞條的介面與記憶體內實作。
//
// 每筆詞條是一個（詞面, 讀音）配對，帶讀音模型的機率 P(r|w)（docs/13）。
// M0 直接讀 TSV；編譯後的二進位格式與 L2／L3 讀音展開屬 M1 的 0c-compile。
package lexicon

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// Entry 是一筆（詞面, 讀音）。
type Entry struct {
	Surface string
	Reading []zhuyin.Syllable
	// PRW 是讀音相容權重，沿用讀音模型欄位名；目前由來源等級與詞內相對校準產生，
	// 並非已量測的 P(讀音 | 詞)。合法低偏好讀音仍保持可達。
	PRW float64
	// Correction 表示此讀音是自動修正用的錯誤讀音。
	Correction bool
	// Rare 表示罕用字（只來自罕用來源，即全字庫獨有或不在 Big5 的字）：候選視窗排在其他字之後；整句解碼不受影響。
	Rare bool
}

// Source 依讀音查詞條。
type Source interface {
	// Exact 回傳讀音恰為 syls 的詞條。
	Exact(syls []zhuyin.Syllable) []Entry
	// Prefixed 回傳讀音以 syls 開頭的詞條（含恰好相等者）。
	Prefixed(syls []zhuyin.Syllable) []Entry
	// HasPrefix 回報是否存在讀音以 syls 開頭的詞條；供搜尋剪枝。
	HasPrefix(syls []zhuyin.Syllable) bool
	// Has 回報詞面是否存在（任一讀音）。
	Has(surface string) bool
}

// Long 是 Source 的選用擴充：回報詞條讀音的最長音節數。解碼器依它決定搜尋多長的讀音（decode.MaxLen）；
// 系統詞庫可以收超過一般上限的長詞（#142），自訂詞也可以（#122）。
type Long interface {
	LongestWord() int
}

// Longest 回傳 src 最長的詞條讀音音節數；src 沒有實作 Long 時回傳 0（由呼叫端套用預設上限）。
func Longest(src Source) int {
	if l, ok := src.(Long); ok {
		return l.LongestWord()
	}
	return 0
}

// BySurface 是 Source 的選用擴充：每個詞面呼叫一次 fn，entries 是它全部的詞條（各個讀音）；詞面的先後固定。
// entries 只在這次呼叫內有效。給「含詞內的字頻」用（personal.Model.CharUnigrams，#374）：一個字讀某個音時常不常用，
// 要連它在詞裡出現的次數一起算，同一個詞的幾個讀音只能算一次。
type BySurface interface {
	EachSurface(fn func(surface string, entries []Entry))
}

// Continuer 是 Source 的選用擴充：對每個讀音以 prefix 加上 y 開頭的詞條的下一個音節 y 呼叫 add
// （可能重複），回報是否支援。結果與「對每個 y 問 HasPrefix(prefix+y)」相同；簡拼展開的位置有上百個讀音，
// 解碼器改順著詞庫裡實際接得上的音節走，不逐一試。prefix 是空的時候不必支援。
type Continuer interface {
	Continuations(prefix []zhuyin.Syllable, add func(zhuyin.Syllable)) bool
}

// Continuations 照 Continuer 列出 prefix 之後接得上的音節；src 不支援時回傳 false，呼叫端改用 HasPrefix。
func Continuations(src Source, prefix []zhuyin.Syllable, add func(zhuyin.Syllable)) bool {
	if c, ok := src.(Continuer); ok && len(prefix) > 0 {
		return c.Continuations(prefix, add)
	}
	return false
}

type node struct {
	children map[zhuyin.Syllable]*node
	order    []zhuyin.Syllable // 子節點的插入順序，確保走訪結果可重現
	entries  []Entry
}

// Mem 是記憶體內的讀音 trie。
type Mem struct {
	root     node
	surfaces map[string]bool
	longest  int
}

// NewMem 建立空詞庫。
func NewMem() *Mem { return &Mem{surfaces: map[string]bool{}} }

// Add 加入一筆詞條。
func (m *Mem) Add(e Entry) {
	n := &m.root
	for _, s := range e.Reading {
		if n.children == nil {
			n.children = map[zhuyin.Syllable]*node{}
		}
		c, ok := n.children[s]
		if !ok {
			c = &node{}
			n.children[s] = c
			n.order = append(n.order, s)
		}
		n = c
	}
	n.entries = append(n.entries, e)
	m.surfaces[e.Surface] = true
	m.longest = max(m.longest, len(e.Reading))
}

// LongestWord 回報最長的詞條讀音音節數。
func (m *Mem) LongestWord() int { return m.longest }

func (m *Mem) find(syls []zhuyin.Syllable) *node {
	n := &m.root
	for _, s := range syls {
		c, ok := n.children[s]
		if !ok {
			return nil
		}
		n = c
	}
	return n
}

func (m *Mem) Continuations(prefix []zhuyin.Syllable, add func(zhuyin.Syllable)) bool {
	if n := m.find(prefix); n != nil {
		for _, y := range n.order {
			add(y)
		}
	}
	return true
}

func (m *Mem) Exact(syls []zhuyin.Syllable) []Entry {
	if n := m.find(syls); n != nil {
		return n.entries
	}
	return nil
}

func (m *Mem) Prefixed(syls []zhuyin.Syllable) []Entry {
	n := m.find(syls)
	if n == nil {
		return nil
	}
	var out []Entry
	var walk func(*node)
	walk = func(n *node) {
		out = append(out, n.entries...)
		for _, s := range n.order {
			walk(n.children[s])
		}
	}
	walk(n)
	return out
}

// Walk 依插入順序走訪所有詞條。
func (m *Mem) Walk(fn func(Entry)) {
	var walk func(*node)
	walk = func(n *node) {
		for _, e := range n.entries {
			fn(e)
		}
		for _, s := range n.order {
			walk(n.children[s])
		}
	}
	walk(&m.root)
}

func (m *Mem) HasPrefix(syls []zhuyin.Syllable) bool { return m.find(syls) != nil }

func (m *Mem) Has(surface string) bool { return m.surfaces[surface] }

// Lookup 回傳某詞面的所有讀音（與 Compact.Lookup 相同；逐筆走訪，只供測試規模的詞庫）。
func (m *Mem) Lookup(surface string) []Entry {
	if !m.surfaces[surface] {
		return nil
	}
	var out []Entry
	m.Walk(func(e Entry) {
		if e.Surface == surface {
			out = append(out, e)
		}
	})
	return out
}

// All 走訪所有詞條（與 Compact.All 相同的介面）。
func (m *Mem) All(fn func(Entry)) { m.Walk(fn) }

// EachSurface 實作 BySurface：詞面依走訪時第一次出現的順序（只供測試規模的詞庫）。
func (m *Mem) EachSurface(fn func(surface string, entries []Entry)) {
	var order []string
	groups := map[string][]Entry{}
	m.Walk(func(e Entry) {
		if _, ok := groups[e.Surface]; !ok {
			order = append(order, e.Surface)
		}
		groups[e.Surface] = append(groups[e.Surface], e)
	})
	for _, w := range order {
		fn(w, groups[w])
	}
}

// Load 讀取 TSV：詞面、讀音（空白分隔）、P(r|w)（可省略，預設 1）、旗標（可省略；correction）。
// 以 # 起始的行與空行略過。
func Load(r io.Reader) (*Mem, error) {
	m := NewMem()
	sc := bufio.NewScanner(r)
	for ln := 1; sc.Scan(); ln++ {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 {
			return nil, fmt.Errorf("第 %d 行：至少需要詞面與讀音", ln)
		}
		e := Entry{Surface: f[0], Reading: zhuyin.ParseReading(f[1]), PRW: 1}
		for _, s := range e.Reading {
			if !s.Valid() {
				return nil, fmt.Errorf("第 %d 行：音節 %q 不合法", ln, s)
			}
		}
		if n := len([]rune(e.Surface)); n != len(e.Reading) {
			return nil, fmt.Errorf("第 %d 行：%q 有 %d 字但讀音有 %d 個音節", ln, e.Surface, n, len(e.Reading))
		}
		if len(f) > 2 && f[2] != "" {
			p, err := strconv.ParseFloat(f[2], 64)
			if err != nil || p <= 0 || p > 1 {
				return nil, fmt.Errorf("第 %d 行：P(r|w) %q 須在 (0,1]", ln, f[2])
			}
			e.PRW = p
		}
		if len(f) > 3 {
			e.Correction = strings.Contains(f[3], "correction")
		}
		m.Add(e)
	}
	return m, sc.Err()
}
