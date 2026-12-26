package tables

import (
	"fmt"
	"strings"
)

// Behavior 是內建碼表（行列、大易）才有的打法，引擎不接受使用者匯入的碼表寫這些欄位。
type Behavior struct {
	Space   string `json:"space,omitempty"`   // list：空白只送唯一的字，同碼的字留著選；page：再加上不只一頁時空白翻頁
	Quick   string `json:"quick,omitempty"`   // 簡碼的前綴字元，數字鍵選第幾格
	Symbols string `json:"symbols,omitempty"` // 碼裡有這些鍵的是符號，列出來就能選
	Direct  string `json:"direct,omitempty"`  // 沒在打字時直接送出的鍵，第一個字是標點、第二個是地址
}

// emptySlot 在簡碼裡佔一格，不列出來。其他碼的「□」是字（行列的 w3）。
const emptySlot = "□"

// Builtin 是資料包內建的碼表。Rows 是碼與字，同碼的照順序。
type Builtin struct {
	Kind, Title, SelectionKeys string
	Names                      map[string]string
	Rows                       [][2]string
	Behavior
}

// Encode 寫成引擎用的格式，內容固定，不含時間。
func (b Builtin) Encode() ([]byte, error) {
	m := meta{Kind: b.Kind, Title: b.Title, Names: b.Names, SelectionKeys: b.SelectionKeys, Behavior: b.Behavior}
	seen := map[entry]bool{}
	entries := make([]entry, 0, len(b.Rows))
	for _, r := range b.Rows {
		code, ok := foldCode(r[0])
		e := entry{code, r[1]}
		if !ok || code != r[0] || len(code) > maxCode || !printable(r[1]) || (seen[e] && !(r[1] == emptySlot && m.quick(code))) {
			return nil, fmt.Errorf("%s：%q 的 %q 不合格式或重複", b.Kind, r[0], r[1])
		}
		seen[e] = true
		entries = append(entries, e)
	}
	return m.encode(entries)
}

func (m meta) quick(code string) bool { return m.Quick != "" && strings.HasPrefix(code, m.Quick) }

// root：code 的第 k 鍵是不是字根鍵。簡碼的前綴、直接送出的鍵，以及大易 = 後面的符號鍵都不是。
func (m meta) root(code string, k int) bool {
	if m.quick(code) || m.Direct != "" && len(code) == 1 && strings.Contains(m.Direct, code) {
		return false
	}
	return k == 0 || m.Symbols == "" || !strings.Contains(m.Symbols, code[:1])
}
