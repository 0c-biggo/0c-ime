package session

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/suggest"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 同組符號可用 ↓ 重選；左右括號分組，避免把開括號換成閉括號。每一項是一個符號，可以是多個字元
// （刪節號「……」、破折號「——」各算一個，見 symbolUnits）。
//
// 符號出現在多組時，以最後一組為它的本組：↓ 列本組。反引號的符號選單另有分類目錄（core/symbols，#290），
// 這裡的每個符號都要列在選單的某個分頁裡（symbol_palette_test.go 檢查）。
// 所以「…」「⋯」歸刪節號組、「—」「－」歸破折號組、「←」「→」歸箭頭組（#118）。
// ^、_ 兩組參考新酷音（libchewing symbol.rs）與小麥注音（BPMFPunctuations.txt）的 ^、_ 符號組，
// 最後附半形原字元，讓中文模式要打半形 ^、_ 的人換得回來。
// 斜線和問號同一個實體鍵：標準排列的 / 是 ㄥ，Shift＋/ 打出「？」後按 ↓ 換全形「／」或半形「/」（#148）。
//
// 開頭十一組是微軟注音全形模式（Shift＋空白）下各符號鍵按 ↓ 的清單（#406，2026-12-09 在 Windows 11 25H2 實測）：
// 順序照微軟，全形字元在前，選字鍵的號碼才跟微軟一樣；最後附這一鍵的半形原字元，半形的 = + @ 上按 ↓ 也列同一組。
// 排在最前面，所以同時在後面各組的符號（〈《︿、↑↓、—）本組不變。
// 既有各組只在尾端補微軟有、這裡原本沒有的寫法（︰、直排與小寫括號、﹋﹌、… ‥ 等），原有項目的號碼不動；
// 刪節號組排在破折號組之後，「…」「‥」雖然也列在破折號組（微軟的 _ 清單有），本組仍是刪節號組。
var symbolGroups = [][]string{
	{"＝", "≒", "≠", "≡", "≦", "≧", "﹦", "="},
	{"＋", "±", "﹢", "+"},
	{"＠", "⊕", "⊙", "㊣", "﹫", "@"},
	{"＃", "﹟", "#"},
	{"＄", "€", "﹩", "￠", "￡", "￥", "$"},
	{"％", "﹪", "%"},
	{"＊", "×", "※", "╳", "﹡", "*"},
	{"＼", "↖", "↘", "﹨", "\\"},
	{"｜", "↑", "↓", "∣", "∥", "︱", "︳", "︴", "|"},
	{"＜", "〈", "《", "︽", "︿", "﹤", "<"},
	{"＞", "〉", "》", "︾", "﹀", "﹥", ">"},
	runes("「『﹁﹃“‘"), runes("」』﹂﹄”’"),
	runes("（〔【〈《［｛︵﹙︹︻﹝︷﹛"), runes("）〕】〉》］｝︶﹚︺︼﹞︸﹜"),
	runes("，、﹐､"), runes("。．｡⋯…"), runes("？！﹖﹗／/"), runes("：；﹕﹔︰"), runes("～〜—–－﹋﹌"), runes("＆&﹠"),
	{"——", "—", "―", "─", "－", "＿", "←", "→", "_", "…", "‥", "–", "￣", "¯", "ˍ", "╴", "﹉", "﹊"},
	{"……", "⋯⋯", "…", "⋯", "︿", "^", "‥"},
	runes("←→↑↓"),
	runes("ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄐㄑㄒㄓㄔㄕㄖㄗㄘㄙㄧㄨㄩㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥㄦˉˊˇˋ˙"),
}

// symbolUnits 是多字元的符號：在組字區裡像一個字一樣移動、刪除，按 ↓ 整個換掉。
var symbolUnits = func() []string {
	var out []string
	for _, group := range symbolGroups {
		for _, item := range group {
			if utf8.RuneCountInString(item) > 1 && !slices.Contains(out, item) {
				out = append(out, item)
			}
		}
	}
	return out
}()

func runes(group string) []string {
	var out []string
	for _, r := range group {
		out = append(out, string(r))
	}
	return out
}

// symbolHomeKept：補進後面某一組尾端的符號，本組仍是原本那組（#406）。「–」照微軟 _ 的清單補進破折號組，
// 本組留在 ～ 組：在 ～ 上選了 – 之後按 ↓ 還換得回 ～，清單跟 0.2.17 一樣（值是原本那組裡的另一個符號）。
var symbolHomeKept = map[string]string{"–": "～"}

// symbolHome 回傳符號的本組（最後一個列出它的組，symbolHomeKept 例外）；不在任何組時回傳 -1。
func symbolHome(item string) int {
	if mate, ok := symbolHomeKept[item]; ok {
		item = mate
	}
	for i := len(symbolGroups) - 1; i >= 0; i-- {
		if slices.Contains(symbolGroups[i], item) {
			return i
		}
	}
	return -1
}

func symbolAlternatives(current string) []string {
	out := []string{current}
	if home := symbolHome(current); home >= 0 {
		for _, item := range symbolGroups[home] {
			if item != current {
				out = append(out, item)
			}
		}
	}
	return out
}

// openMixedSymbol（#406）：中英混打時單獨一個符號鍵（= + @ # $ % * |）還是待定的英數，↓ 原本只列它自己。
// 這個符號有同組寫法時，先照字面放進組字區，再跟沒開混打時一樣列同組符號（= 的 ＝ ≒ ≠ …）。
// 注音鍵（標準排列的 / - , . ;）、字母、數字與兩鍵以上的待定按鍵照舊走混打的候選；沒處理時回 false。
func (s *Session) openMixedSymbol() bool {
	raw := s.mixed.raw
	if len(raw) != 1 || s.mixed.accepted != "" || s.englishWord || raw[0] <= ' ' || raw[0] > '~' ||
		unicode.IsLetter(rune(raw[0])) || unicode.IsDigit(rune(raw[0])) || symbolHome(raw) < 0 {
		return false
	}
	if _, phonetic := s.layout.Symbol(rune(raw[0])); phonetic {
		return false
	}
	s.flushMixedAsTyped()
	start := s.cursor - 1
	if start < 0 || !s.literals[start] || string(s.syls[start]) != raw {
		return true
	}
	s.openSymbols(s.literalKeyAlternatives(symbolAlternatives(raw), start, 1), start, 1, false)
	return true
}

func rawCandidate(text string) decode.Candidate {
	return decode.Candidate{Entry: lexicon.Entry{Surface: text}}
}

func (s *Session) openSymbols(items []string, start, length int, pending bool) {
	c := &candState{start: start, length: length, literal: true, pending: pending}
	for _, text := range items {
		c.items = append(c.items, rawCandidate(text))
	}
	s.cand = c
}

func (s *Session) insertLiteral(text string) {
	if text == "" {
		return
	}
	s.refresh()
	at := s.cursor
	var split *decode.Seg
	for _, g := range s.path {
		if g.Start < at && at < g.End {
			copy := g
			split = &copy
			break
		}
	}
	// 被切開的詞若含跨音鎖定，兩半各帶走自己的詞庫讀音；要在 insert 改動鎖定之前算好。
	var leftMatched, rightMatched string
	if split != nil {
		leftMatched = s.matchedFor(split.Start, at-split.Start)
		rightMatched = s.matchedFor(at, split.End-at)
	}
	for _, r := range text {
		at := s.cursor
		s.insert(zhuyin.Syllable(string(r)))
		if s.literals == nil {
			s.literals = map[int]bool{}
		}
		s.literals[at] = true
	}
	if split != nil {
		// 插入英數只改文字位置，不能趁斷詞把「麻煩」重選成「麻1凡」。
		word, cut := []rune(split.Word), at-split.Start
		s.locks[split.Start] = decode.Lock{Word: string(word[:cut]), Len: cut, LiteralBoundary: 1, Matched: leftMatched}
		s.locks[s.cursor] = decode.Lock{Word: string(word[cut:]), Len: split.End - at, LiteralBoundary: -1, Matched: rightMatched}
	}
}

// bracketFamilies 是成對標點（#232）：閉括號鍵、半形的開／閉括號，與 ↓ 換得到的全形開／閉括號（同 symbolGroups 的括號組）。
// [ ] 與 { } 打出的「」『』同一組，巢狀時一起算層數。
var bracketFamilies = []struct{ closeKeys, halfOpen, halfClose, fullOpen, fullClose string }{
	{")", "(", ")", "（〔【〈《［｛︵﹙︹︻﹝︷﹛", "）〕】〉》］｝︶﹚︺︼﹞︸﹜"},
	{"]}", "[{", "]}", "「『﹁﹃“‘", "」』﹂﹄”’"},
}

// bracketPair 回報全形成對符號 text 屬於 bracketFamilies 的哪一族、是不是前半，與它的另一半（同一位置的那個字）。
// 半形的 ( ) [ ] { } 不算（#386）：混打的半形括號在英文、程式碼裡，寬度跟另一半各自決定（#232 的 ↓ 第二項
// 就是用來只換一邊的寬度）；左右同字形的 " ' 分不出前後半，也不算。不是時 ok=false。
func bracketPair(text string) (family int, opening bool, partner string, ok bool) {
	if utf8.RuneCountInString(text) != 1 {
		return 0, false, "", false
	}
	for i, f := range bracketFamilies {
		open, close := []rune(f.fullOpen), []rune(f.fullClose)
		for j := range open {
			switch text {
			case string(open[j]):
				return i, true, string(close[j]), true
			case string(close[j]):
				return i, false, string(open[j]), true
			}
		}
	}
	return 0, false, "", false
}

// matchingBracket 找組字區裡跟 pos 那個全形成對符號配對的另一半：前半往右、後半往左，同一族的前後半一起算層數
// （同 openingBracketHalf，「『 是同一族；半形括號不算，見 bracketPair）。找不到時回 -1；找到的不一定是同一種括號
// （「今天』），由呼叫的人判斷。
func (s *Session) matchingBracket(pos int) int {
	if pos < 0 || pos >= len(s.syls) || !s.literals[pos] {
		return -1
	}
	family, opening, _, ok := bracketPair(string(s.syls[pos]))
	if !ok {
		return -1
	}
	step := 1
	if !opening {
		step = -1
	}
	depth := 0
	for at := pos + step; at >= 0 && at < len(s.syls); at += step {
		if !s.literals[at] {
			continue
		}
		f, o, _, ok := bracketPair(string(s.syls[at]))
		if !ok || f != family {
			continue
		}
		if o == opening {
			depth++
		} else if depth == 0 {
			return at
		} else {
			depth--
		}
	}
	return -1
}

// followBracketPair（#386）：組字區 pos 的全形成對符號 old 要換成 text 時，配對的另一半跟著換成 text 的另一半：
// 「（今天）」的（換成【，）跟著變】；改後半時前半也一樣（對稱）。只在另一半還在組字區、而且還是 old 原本的配對時換
// （「（今天〕」這種已經不成對的不動）；text 不是同一邊的全形成對符號（換成逗號、半形、前半換成後半）也不動。
// 位置不變（都是一個字），在選取替換 pos 之前呼叫，畫面上已顯示的路徑一起改，選取的 keepLiteralEdit 照它保留其他字。
func (s *Session) followBracketPair(pos int, old, text string) {
	_, opening, partner, ok := bracketPair(old)
	_, newOpening, newPartner, newOK := bracketPair(text)
	if !ok || !newOK || opening != newOpening || old == text {
		return
	}
	at := s.matchingBracket(pos)
	if at < 0 || string(s.syls[at]) != partner {
		return
	}
	// 外殼會淺複製整個 session 試查候選（copy_session_test.go）：音節、路徑與按鍵表都另開新的，不原地改。
	s.syls = slices.Clone(s.syls)
	s.syls[at] = zhuyin.Syllable(newPartner)
	s.path = slices.Clone(s.path)
	for i, g := range s.path {
		if g.Start == at && g.End == at+1 {
			s.path[i].Word = newPartner
		}
	}
	// 混打配對出的括號記著半形（↓ 第二項，#232）：換成別的括號後那已不是它的半形，拿掉。
	if _, ok := s.literalKeys[at]; ok {
		s.literalKeys = maps.Clone(s.literalKeys)
		delete(s.literalKeys, at)
	}
}

// openingBracketHalf（#232）：中英混打打閉括號鍵 k 時，往左找組字區內最近、還沒配對的同組開括號，回報它是不是半形。
// 混打的標點寬度看前文（緊接在照字面英數後面是半形），開括號與閉括號前文不同時會打出「我（DNS)」「DNS(我）」，
// 所以閉括號改跟著開括號。核心不讀游標前已送出的文字（document_context.go），開括號已經送出、或沒開混打時回 ok=false，照舊。
func (s *Session) openingBracketHalf(k string) (half, ok bool) {
	if !s.mixedInput() || len(k) != 1 {
		return false, false
	}
	for _, f := range bracketFamilies {
		if !strings.Contains(f.closeKeys, k) {
			continue
		}
		depth := 0
		for at := s.cursor - 1; at >= 0; at-- {
			if !s.literals[at] {
				continue
			}
			t := string(s.syls[at])
			if utf8.RuneCountInString(t) != 1 {
				continue
			}
			switch {
			case strings.Contains(f.halfClose+f.fullClose, t):
				depth++
			case strings.Contains(f.halfOpen+f.fullOpen, t):
				if depth == 0 {
					return strings.Contains(f.halfOpen, t), true
				}
				depth--
			}
		}
	}
	return false, false
}

// insertPairedBracket（#232）：混打的閉括號鍵 k 跟著組字區裡配對的開括號用同一種寬度；找不到開括號時回 false，照舊。
// 另一種寬度記在 literalKeys，↓ 第二項換得回來：半形 ) ] } 不在任何符號組裡（symbolGroups），全形的組裡也沒有半形，
// 不記的話選錯寬度就換不回來（比照 #190 的「，」記 <）。
func (s *Session) insertPairedBracket(k string) bool {
	if s.halfwidthShift(k) {
		return false // Shift＋符號打半形（#258）：) } 一律半形，全形改用 Ctrl＋Shift＋0 或 ↓
	}
	half, ok := s.openingBracketHalf(k)
	if !ok {
		return false
	}
	full, ok := s.layout.Punct([]rune(k)[0])
	if !ok {
		return false
	}
	if half {
		s.insertMixedLiteral(k, false, false)
		s.setLiteralKey(s.cursor-1, full)
	} else {
		s.insertLiteral(full)
		s.setLiteralKey(s.cursor-1, k)
	}
	return true
}

// insertPunctKey 在游標處插入標點鍵 k 打出的全形標點 p。中英混打時 Shift＋, Shift＋. 的「，」「。」記下原按鍵，
// ↓ 第二項是半形 < >（#190）：混打的注音鍵、數字鍵出字後 ↓ 第二項都是原按鍵（#162、#175、#187），這兩個鍵比照辦理，
// 不切英文也打得出大於、小於。只限這兩個鍵在混打下；一般注音模式與其他標點維持全形（#177），Ctrl＋標點（#168）也不附。
// 混打的閉括號跟著配對的開括號（#232，insertPairedBracket）。設定「Shift＋符號打半形」開著時 Shift 符號打半形的 k（#258）。
func (s *Session) insertPunctKey(k, p string) {
	if s.halfwidthShift(k) {
		s.insertHalfwidthShift(k, p)
		return
	}
	if s.insertPairedBracket(k) {
		return
	}
	s.insertLiteral(p)
	if s.mixedInput() && (k == "<" || k == ">") || s.halfwidthAlternative(k, p) {
		s.setLiteralKey(s.cursor-1, k)
	}
}

func (s *Session) insertPendingLiteral() {
	if s.comp.Empty() || s.finishUntoned() { // 聲調選填：已是完整音節的注音不打聲調就完成，不留成符號（#150）
		return
	}
	pending := pendingLiteral{start: s.cursor, composer: s.comp}
	text := s.comp.String()
	s.comp.Reset()
	s.insertLiteral(text)
	s.pendingLiterals = append(s.pendingLiterals, pending)
}

func (s *Session) shiftLiterals(at, delta int) {
	if len(s.literals) == 0 {
		s.literals = nil // 接著的插入另開新表：外殼複製整個 session 試查候選（APP 的 frontStep）時，空表是共用的
		return
	}
	next := map[int]bool{}
	for pos := range s.literals {
		switch {
		case pos < at:
			next[pos] = true
		case delta > 0 || pos > at:
			next[pos+delta] = true
		}
	}
	s.literals = next
}

func (s *Session) selectLiteral(id int) bool {
	if s.cand.kind != "" {
		return s.selectEmoji(id)
	}
	c := s.cand
	text := c.items[id].Entry.Surface
	if c.pending {
		s.comp.Reset()
	}
	// 先移除被選區間，再逐字插入；游標停在新符號後，可直接繼續輸入。
	start, length := c.span(id) // 混合清單的原樣注音只替換游標那個字（#161）
	s.cursor = start + length
	// 原樣音節按 ↓ 又選回它自己：什麼都沒換，原按鍵（↓ 第二項）與選過的注音文紀錄都留著（#208）。
	if c.syllable != nil && text == c.syllable.syllable().Text() {
		s.cand = nil
		return true
	}
	if c.syllable != nil && c.chars > 0 && id >= c.chars {
		s.selectSyllableChar(*c.syllable, start, length, text)
		return true
	}
	if s.pickKeySymbol(start, length, text) {
		s.cand = nil
		return true
	}
	if length == 1 && !c.pending && c.syllable == nil && s.literals[start] {
		s.followBracketPair(start, string(s.syls[start]), text) // #386：成對符號的另一半跟著換
	}
	// 換掉已組好的字（吃 ↓ 選回原按鍵 t␣、ㄏ ↓ 換成 ㄏˋ）時，其他字照畫面保留（#303）；打字中途插入的符號照舊。
	var shown []decode.Seg
	if !c.pending {
		shown = s.shownBeforeLiteralEdit()
	}
	for range length {
		s.eraseBeforeCursor()
	}
	if c.keyLiterals[id] != "" {
		s.insertMixedLiteral(text, false, true)
	} else if c.syllable != nil {
		s.insertSyllableLiteral(c.syllable.composer, zhuyin.Syllable(text))
	} else {
		s.insertLiteral(text)
	}
	s.keepLiteralEdit(shown, start, start+length)
	s.rememberSymbol(c, text)
	s.cand = nil
	return true
}

// 字面符號是解碼邊界，兩側的中文各自從句首計算，不把標點塞進詞庫或語言模型。
func (s *Session) decodeWithLiterals() []decode.Seg {
	s.configureDocumentContext(0)
	lat := s.lattice()
	s.basePath = nil
	// 移動游標只改變編輯位置，不能因此換一套解碼、改寫畫面上的字。
	prefix := s.Opt.PrefixAware
	if len(s.literals) == 0 {
		s.dec.Evidence = nil
		s.configureCorrections(0, len(s.syls), false)
		s.basePath = s.decodeSegment(0, lat, s.locks, prefix)
		s.dec.Evidence = s.localEvidence(0)
		s.configureCorrections(0, len(s.syls), true)
		if s.dec.Evidence == nil && len(s.locks) == 0 {
			return s.basePath
		}
		return s.decodeSegment(-1, lat, s.locks, prefix)
	}
	var path []decode.Seg
	for start := 0; start < len(lat); {
		if s.literals[start] {
			path = append(path, decode.Seg{Word: string(s.syls[start]), Start: start, End: start + 1})
			start++
			continue
		}
		end := start + 1
		for end < len(lat) && !s.literals[end] {
			end++
		}
		locks := s.locksIn(start, end)
		// 標點前保留原本尾端的前綴顯示，避免「麻」加標點突然被換成「嘛」。
		s.configureDocumentContext(start)
		s.dec.Evidence = nil
		s.configureCorrections(start, end, false)
		part := s.decodeSegment(2*start, lat[start:end], locks, prefix)
		for _, g := range part {
			g.Start += start
			g.End += start
			s.basePath = append(s.basePath, g)
		}
		s.dec.Evidence = s.localEvidence(start)
		s.configureCorrections(start, end, true)
		if s.dec.Evidence != nil || len(s.locks) > 0 {
			part = s.decodeSegment(2*start+1, lat[start:end], locks, prefix)
		}
		if len(part) == 0 {
			return nil // 保留既有的原樣注音保底，任何文字都不消失
		}
		for _, seg := range part {
			seg.Start, seg.End = seg.Start+start, seg.End+start
			path = append(path, seg)
		}
		start = end
	}
	return path
}

// decodeSegment 是 decodeWithLiterals 的一次解碼。自動切字（nine_segment.go）有九宮格音節時，每按一顆鍵都要重解，
// 改用依 key 保存的逐鍵增量解碼（decode.Search，結果同 Decode）；其他時候照舊 Decode。
//
// 自動切字時組字最後是還沒按聲調鍵的九宮格音節（還可能接上鍵）時不算尾端「更長的詞的前綴」：那個音節本身已經展開成
// 以它的鍵開頭的音節，前綴再對每個起點彙總一次詞條，是每一鍵最貴的一步（手機上每鍵上百 ms）。
func (s *Session) decodeSegment(key int, lat input.Lattice, locks map[int]decode.Lock, prefix bool) []decode.Seg {
	if prefix && s.mixed.raw == "" && s.loneToned() && len(lat[0]) == 1 && s.dec.Score == s.model &&
		len(s.Fuzzy.AutoOnly().Alternatives(s.syls[0])) == 0 {
		return s.dec.DecodeLone(lat, s.preferLoneCharacter)
	}
	if !s.NineSegment || len(s.nineSeg) == 0 {
		return s.dec.Decode(lat, locks, prefix)
	}
	if last := max(key, 0)/2 + len(lat) - 1; prefix && last == len(s.syls)-1 && s.inRun(last) && s.nineSegTail(last) {
		prefix = false
	}
	search := searchCopy(s.sylSearch[key])
	s.sylSearch = maps.Clone(s.sylSearch) // 寫時複製，見 searchCopy
	if s.sylSearch == nil {
		s.sylSearch = map[int]*decode.Search{}
	}
	s.sylSearch[key] = search
	path, _ := s.dec.BestSearch(search, lat, locks, prefix)
	return path
}

func (s *Session) suggestAfterLiteral() *suggest.Suggestion {
	opts := s.Opt.Suggest
	opts.RewritePrefix = opts.RewritePrefix || s.previewRewrite
	start := 0
	for pos := range s.literals {
		start = max(start, pos+1)
	}
	s.configureDocumentContext(start)
	s.configureCorrections(start, len(s.syls), true)
	s.dec.CorrectionUsage = s.model.CorrectionUsage(s.syls[start:])
	if start == 0 {
		return suggest.ForWithLocks(s.dec, s.lattice(), s.path, s.locks, opts)
	}
	var path []decode.Seg
	for _, seg := range s.path {
		if seg.Start >= start {
			seg.Start, seg.End = seg.Start-start, seg.End-start
			path = append(path, seg)
		}
	}
	locks := map[int]decode.Lock{}
	for at, lock := range s.locks {
		if at >= start {
			locks[at-start] = lock
		}
	}
	g := suggest.ForWithLocks(s.dec, s.lattice()[start:], path, locks, opts)
	if g != nil {
		g.Start += start
	}
	return g
}
