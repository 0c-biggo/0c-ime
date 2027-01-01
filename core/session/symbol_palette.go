package session

import (
	"slices"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/symbols"
)

// 符號選單（#290）：反引號（`）或 Shift＋' 開啟，Tab／Shift＋Tab 換分頁，比照 = 選單。
// 選單沿用一般候選的版面與翻頁（cand.kind 是空字串），只多記目前的分頁 cand.symbols
// 與入口 cand.symbolShift。
//
// 分頁來源只有一套：symbols.txt（SymbolsPath）解析成功時用檔案的分類，
// 不存在、空白或格式壞掉時用內建目錄 symbols.Tabs。兩個入口進同一張表，差別只在起點：
// 反引號照舊從「最近」（有紀錄時）或第一頁開；Shift＋' 從第一頁開，
// 內建目錄時第一頁是「常用」（原始定義的「；」打頭，後面是方向鍵符號），
// 且分頁不列「最近」，原始定義優先的順序不被最近使用打亂。

// SymbolFile 是宿主讀到的 symbols.txt：Present 為 false 表示檔案不存在；
// Stamp 是宿主的版本標記（例如內容雜湊或修改時間與大小合成），沒變時核心用解析快取。
type SymbolFile struct {
	Data    []byte
	Stamp   uint64
	Present bool
}

// maxSymbolsFile 是 symbols.txt 的大小上限；超過視為壞檔，退回內建目錄。
const maxSymbolsFile = 1 << 20

// loadSymbolTabs 在開選單時確認自訂檔：Stamp 沒變就用快取，改過檔下次開表生效，不必重啟。
// 檔案不存在或解析失敗都退回內建目錄（symbolTabs 為 nil）。
func (s *Session) loadSymbolTabs() {
	if s.SymbolFile == nil {
		s.symbolTabs, s.symbolLoaded = nil, true
		return
	}
	file := s.SymbolFile()
	if s.symbolLoaded && file.Present && file.Stamp == s.symbolStamp {
		return
	}
	s.symbolStamp, s.symbolLoaded = file.Stamp, true
	s.symbolTabs = nil
	if !file.Present || len(file.Data) > maxSymbolsFile {
		return
	}
	if tabs, ok := symbols.Parse(file.Data); ok {
		s.symbolTabs = tabs
	}
}

// symbolMenuAllows 回報這個入口目前能不能開符號選單（設定 symbol_menu_key）。
func (s *Session) symbolMenuAllows(shift bool) bool {
	switch s.SymbolMenuKey {
	case "backtick":
		return !shift
	case "shift_apostrophe":
		return shift
	default: // both、空字串與不認得的值
		return true
	}
}

// symbolMenuShiftKey 回報 Shift＋'（核心收到的字元是 "）這次能不能開符號選單。
// 全鍵面通用；衝突的既有習慣保留原行為、不觸發：微軟標點習慣（半形 "／全形「＂」）、
// 「Shift＋符號打半形」、「所有符號鍵打半形」、全形模式、英文模式。
// 微軟習慣與「所有符號鍵打半形」在 allSymbolsKey／styleKey 已先處理，這裡再擋一次是雙保險。
func (s *Session) symbolMenuShiftKey(k string) bool {
	return k == "\"" && s.symbolMenuAllows(true) && !s.english && !s.fullWidth &&
		!s.ShiftSymbolHalfwidth && !s.AllSymbolsHalfwidth &&
		s.InputStyle.Punctuation != "microsoft" && !s.symbolPrefix
}

// symbolTabNames 是目前可切換的分頁。私人欄位不列「最近」（個人資料），沒有紀錄時也不列；
// 暫停學習只是不記，照樣列出（同 = 選單的表情順序）。Shift＋' 入口不列「最近」。
func (s *Session) symbolTabNames(shift bool) []string {
	var out []string
	if !shift && !s.private && len(s.model.Store.SymbolRecent) > 0 {
		out = append(out, symbols.Recent)
	}
	if s.symbolTabs != nil {
		for _, tab := range s.symbolTabs {
			out = append(out, tab.Name)
		}
		return out
	}
	if shift {
		out = append(out, symbols.Common.Name)
	}
	for _, tab := range symbols.Tabs {
		out = append(out, tab.Name)
	}
	return out
}

func (s *Session) symbolTabItems(name string) (items []string, ids []int) {
	if name == symbols.Recent {
		recent := symbols.CleanRecent(s.model.Store.SymbolRecent)
		items = recent[:min(len(recent), s.pageSize())] // 只放一頁
		for _, item := range items {
			ids = append(ids, symbols.ID(item))
		}
		return items, ids
	}
	if s.symbolTabs != nil {
		for t, tab := range s.symbolTabs {
			if tab.Name == name {
				for i := range tab.Items {
					ids = append(ids, symbols.CustomID(s.symbolTabs, t, i))
				}
				return tab.Items, ids
			}
		}
		return nil, nil
	}
	if name == symbols.Common.Name {
		for _, item := range symbols.Common.Items {
			ids = append(ids, symbols.ID(item))
		}
		return symbols.Common.Items, ids
	}
	for _, tab := range symbols.Tabs {
		if tab.Name == name {
			for _, item := range tab.Items {
				ids = append(ids, symbols.ID(item))
			}
			return tab.Items, ids
		}
	}
	return nil, nil
}

// openSymbolMenu 開符號選單：反引號入口有最近使用的符號時從「最近」開，否則從第一頁開；
// Shift＋' 入口一律從第一頁開（「常用」或自訂檔第一頁），第一顆是原始定義的「；」。
// start、length、pending 同 openSymbols：選取時替換的區間，pending 表示替換未完成的注音。
func (s *Session) openSymbolMenu(shift bool, start, length int, pending bool) {
	s.loadSymbolTabs()
	s.openSymbolTab(s.symbolTabNames(shift)[0], shift, start, length, pending)
}

func (s *Session) openSymbolTab(name string, shift bool, start, length int, pending bool) {
	items, ids := s.symbolTabItems(name)
	s.openSymbols(items, start, length, pending)
	s.cand.symbols = name
	s.cand.symbolShift = shift
	s.cand.ids = ids
}

// cycleSymbolTab 往後（Tab）或往前（Shift＋Tab）換分頁，頭尾相接；替換的區間不變。
func (s *Session) cycleSymbolTab(step int) {
	c := s.cand
	tabs := s.symbolTabNames(c.symbolShift)
	at := max(0, slices.Index(tabs, c.symbols))
	s.openSymbolTab(tabs[(at+step+len(tabs))%len(tabs)], c.symbolShift, c.start, c.length, c.pending)
}

// symbolTitle 是提示列：目前分頁與 Tab 的下一個分頁。↑ 會直接開在某個分類，所以比 = 選單多列目前的分頁。
func (s *Session) symbolTitle() string {
	tabs := s.symbolTabNames(s.cand.symbolShift)
	at := max(0, slices.Index(tabs, s.cand.symbols))
	return s.cand.symbols + " · Tab → " + tabs[(at+1)%len(tabs)]
}

func (s *Session) symbolMenuKey(k string) bool {
	if s.cand.symbols == "" {
		return false
	}
	switch k {
	case proto.KeyTab:
		s.cycleSymbolTab(1)
	case proto.KeyBackTab:
		s.cycleSymbolTab(-1)
	case "`":
		// 靈犀的標點習慣：` 開的選單再按一次 ` 打出半形 `（#387，比照 = 選單再按 = 打等號，paletteKey）。
		// 沒在組字時直接送出；組字中插在游標處，未打完的注音同 = 留成符號。↑ 開的選單（length>0）是替換游標上的符號用的，
		// ` 照舊沒有作用；其他標點習慣的 ` 選單也照舊（它們的 ` 本來就打不出 `）。微軟參考的 ` 是全形前導，不會開到這裡。
		if s.cand.length != 0 || s.InputStyle.Punctuation != "" && s.InputStyle.Punctuation != "0c" {
			return false
		}
		s.cand = nil
		s.flushMixed()
		s.insertPendingLiteral()
		direct := !s.composing()
		s.insertLiteral("`")
		s.paletteCommit = direct
	default:
		return false
	}
	return true
}

// openSymbolMenuAt：組字中游標所在（同 ↓ 的位置規則）是選單裡的符號時，按 ↑ 開完整符號選單，
// 停在那個符號所在的分類、反白它；選了就替換它（#290）。不是選單裡的符號時回傳 false。
// 自訂檔生效時只認自訂分類裡的項目，選單的分頁跟著檔案走。
func (s *Session) openSymbolMenuAt() bool {
	if s.english || !s.comp.Empty() || s.mixed.raw != "" || len(s.syls) == 0 {
		return false
	}
	pos := min(s.cursor, len(s.syls)-1)
	if s.candidateBefore() {
		pos = max(0, s.cursor-1)
	}
	if !s.literals[pos] {
		return false
	}
	if _, ok := s.syllableLiteralAt(pos); ok {
		return false // 原樣留下的音節是注音文字，↓ 換聲調
	}
	start := s.literalFloor(pos)
	end := s.literalStep(start, 1)
	text := ""
	for _, r := range s.syls[start:end] {
		text += string(r)
	}
	s.loadSymbolTabs()
	var name string
	var index int
	var ok bool
	if s.symbolTabs != nil {
		var tab int
		if tab, index, ok = symbols.LocateIn(s.symbolTabs, text); ok {
			name = s.symbolTabs[tab].Name
		}
	} else {
		var tab int
		if tab, index, ok = symbols.Locate(text); ok {
			name = symbols.Tabs[tab].Name
		}
	}
	if !ok {
		return false
	}
	s.openSymbolTab(name, false, start, end-start, false)
	s.cand.cursor = index
	return true
}

// rememberSymbol 記下從符號選單選的符號；私人欄位、暫停學習、關閉「記住我選的字詞」（#297）時不記。
// 只記內建目錄裡的符號：自訂檔的慣用詞句（電話、地址）不寫進個人資料。
func (s *Session) rememberSymbol(c *candState, text string) {
	if c.symbols == "" || s.paused || s.private || s.localBlocked || s.NoLearning || !symbols.Contains(text) {
		return
	}
	s.model.RememberSymbol(text)
	s.paletteChanged = true // 個人資料變了，宿主要存檔
}
