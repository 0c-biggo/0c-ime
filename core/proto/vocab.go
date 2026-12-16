package proto

import "github.com/0c-biggo/0c-ime/core/vocab"

// 自訂詞彙的管理指令（#122）。設定程式、本機 API 與 0c-update vocab 共用同一組指令，
// 由唯一的寫入者（引擎）在自己的鎖內執行；結果不含按鍵或句子，只有使用者加入或學到的詞。

// 指令。
const (
	VocabList         = "list"          // 自訂詞，可用 Query 篩選詞面或讀音、Offset／Limit 分頁
	VocabAdd          = "add"           // Words
	VocabRemove       = "remove"        // Texts
	VocabReadings     = "readings"      // Text、Readings：改寫一個詞的全部讀音
	VocabUndo         = "undo"          // Batch
	VocabBatches      = "batches"       // 最近的變更（新的在前）；Batch 不為 0 時只回傳那一批的明細
	VocabRank         = "rank"          // Texts（空白表示全部，最多 Limit 筆）：只打這組注音時排第幾、前面是哪個詞；只讀不學
	VocabLearned      = "learned"       // 自動學到的片語
	VocabKeep         = "keep"          // Texts：學到的片語轉成自訂詞
	VocabForget       = "forget"        // Texts：「不再學」：撤銷自動學到的詞並留下 tombstone（與輸入法的 Forget 相同）
	VocabUnlearn      = "unlearn"       // Texts：「移除」：撤銷自動學到的詞、不留 tombstone，之後照常學回來（#182）
	VocabForgotten    = "forgotten"     // 不再學的詞（tombstone），依字面排序
	VocabRelearn      = "relearn"       // Texts：「恢復學習」：刪掉 tombstone
	VocabLearnedUndo  = "learned-undo"  // Undo：復原一次 unlearn／forget／relearn（只在引擎記憶體，重新啟動後就沒了）
	VocabPhrases      = "phrases"       // 「我的片語」
	VocabPhraseAdd    = "phrase-add"    // Texts
	VocabPhraseRemove = "phrase-remove" // IDs
	VocabPhraseMove   = "phrase-move"   // ID、To
	VocabStatus       = "status"        // 版本與數量
)

// VocabRequest 是一個管理指令。
type VocabRequest struct {
	Op       string        `json:"op"`
	Source   string        `json:"source,omitempty"` // vocab.Source*；空白為 manual
	Words    []vocab.Entry `json:"words,omitempty"`
	Texts    []string      `json:"texts,omitempty"`
	Text     string        `json:"text,omitempty"`
	Readings []string      `json:"readings,omitempty"`
	// Expect 是 readings 指令時使用者看到的原讀音：目前的讀音已經不同（AI 助手或另一個視窗剛改過）就拒絕，
	// 回傳 conflict，不悄悄覆蓋別人的修改。nil 表示不檢查。
	Expect []string `json:"expect,omitempty"`
	Batch  uint64   `json:"batch,omitempty"`
	Undo   uint64   `json:"undo,omitempty"` // learned-undo：unlearn／forget／relearn 回傳的編號
	IDs    []uint64 `json:"ids,omitempty"`
	ID     uint64   `json:"id,omitempty"`
	To     int      `json:"to,omitempty"`
	Query  string   `json:"query,omitempty"`
	Offset int      `json:"offset,omitempty"`
	Limit  int      `json:"limit,omitempty"`
}

// VocabResponse 是指令的結果。Error 不為 nil 時其他欄位沒有意義（Version、Count 仍正確）。
type VocabResponse struct {
	OK          bool           `json:"ok"`
	Error       *vocab.Error   `json:"error,omitempty"`
	Version     uint64         `json:"version"`
	Count       int            `json:"count"` // 有效的自訂詞數
	Limit       int            `json:"limit"` // vocab.MaxWords
	Stored      int            `json:"stored,omitempty"`
	Notes       []string       `json:"notes,omitempty"` // 載入時沒有使用的內容（手動改壞、超過上限）
	Total       int            `json:"total,omitempty"` // 篩選後的總數（分頁用）
	Words       []vocab.Word   `json:"words,omitempty"`
	Batch       *vocab.Batch   `json:"batch,omitempty"`
	Batches     []BatchSummary `json:"batches,omitempty"`
	Ranks       []Rank         `json:"ranks,omitempty"`
	Learned     []Learned      `json:"learned,omitempty"`
	Phrases     []vocab.Phrase `json:"phrases,omitempty"`
	Annotations []Annotation   `json:"annotations,omitempty"`
	Changed     bool           `json:"changed,omitempty"` // 這個指令改了資料，宿主要存檔
	// Undo 是 unlearn／forget／relearn 改了學習資料時的復原編號（learned-undo）；0 表示沒有改到。
	Undo      uint64   `json:"undo,omitempty"`
	Forgotten []string `json:"forgotten,omitempty"` // forgotten：不再學的詞
	// ForgottenCount 是不再學的詞有幾個，學到的詞相關指令都附上：0 時頁面不顯示「不再學的詞」。
	ForgottenCount int `json:"forgotten_count,omitempty"`
}

// BatchSummary 是批次清單的一項；明細用 VocabBatches 加 Batch 查詢。
type BatchSummary struct {
	ID      uint64   `json:"id"`
	Time    int64    `json:"time"`
	Source  string   `json:"source"`
	Op      string   `json:"op"`
	UndoOf  uint64   `json:"undo_of,omitempty"`
	Undone  bool     `json:"undone,omitempty"`
	Count   int      `json:"count"`
	Preview []string `json:"preview"` // 前幾個詞（片語取前 20 字）
}

// Rank 是一個詞在只打它的注音時的位置。
type Rank struct {
	Text    string `json:"word"`
	Reading string `json:"reading"`
	First   bool   `json:"first"`            // 整段解碼直接是這個詞
	Page    int    `json:"page"`             // 在候選窗第幾頁（從 1 起）；0 表示不在候選裡
	Index   int    `json:"index"`            // 在候選裡第幾個（從 1 起）
	Ahead   string `json:"ahead,omitempty"`  // 排在它前面的第一個詞（First 時為空）
	Output  string `json:"output,omitempty"` // 整段解碼的結果
	Learned bool   `json:"learned"`          // 使用者用這個讀音選過它
}

// Learned 是自動學到的詞：晉升的個人片語，或使用者親手選過讀音的多字詞。
type Learned struct {
	Text    string `json:"word"`
	Reading string `json:"reading"`
	Kind    string `json:"kind"`  // phrase：相鄰手選累積晉升的片語；reading：親手選過這個讀音的詞
	Uses    int    `json:"uses"`  // 片語累積出現的次數；reading 為 0
	Vocab   bool   `json:"vocab"` // 已經是自訂詞
}

// VocabAnnotate（指令 annotate）：依詞庫幫一串詞標注音，標出破音字讓使用者點選，不悄悄猜。
const VocabAnnotate = "annotate"

// Annotation 是一個詞的建議讀音。
type Annotation struct {
	Text    string          `json:"word"`
	Reading string          `json:"reading"` // 建議的讀音；有字查不到時為空
	Chars   []CharAnnotated `json:"chars"`
	Unknown bool            `json:"unknown,omitempty"` // 有詞庫查不到讀音的字，要使用者自己填
	Exists  bool            `json:"exists,omitempty"`  // 系統詞庫已有這個詞（加入後當作偏好）
	English bool            `json:"english,omitempty"` // 英文詞（#146）：沒有讀音，加入時不給讀音
}

// CharAnnotated 是一個字的讀音建議。Ambiguous 表示這個字有其他常見讀音、而且不是靠整個詞決定的，要使用者確認。
type CharAnnotated struct {
	Char      string   `json:"char"`
	Reading   string   `json:"reading,omitempty"`
	Options   []string `json:"options,omitempty"` // 這個字的所有讀音，常見的在前
	Ambiguous bool     `json:"ambiguous,omitempty"`
}

// LearningOp 回報這個詞彙指令改的是學習資料（user.json），宿主要照輸入法的忘記處理（盡快存檔），
// 而不是存 vocab.json。
func LearningOp(op string) bool {
	switch op {
	case VocabForget, VocabUnlearn, VocabRelearn, VocabLearnedUndo:
		return true
	}
	return false
}
