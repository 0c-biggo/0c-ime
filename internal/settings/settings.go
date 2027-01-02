// Package settings 是使用者可切換的引擎設定；Linux 標準目錄使用 0c/settings.json，缺檔時相容 zuin/settings.json。
// 引擎只在啟動時讀取；檔案不存在或欄位缺漏時使用預設值。
//
// 檔案前後相容：較新版本寫入本版不認得的欄位、已知欄位的未知值，都不會讓整份設定被拒收或重設，
// 只有讀不懂的那個欄位退回預設；存檔時原文保留，回復到舊版再改任何設定，新版的設定也不會消失。
// 檔案的 schema 比本版新時只讀不寫（ErrReadOnly）。
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/robustio"
)

const (
	Neural      = "neural"      // 神經模型依前文重排統計引擎的候選（預設）
	Statistical = "statistical" // 只用統計引擎
	FileName    = "settings.json"

	// SchemaVersion 是本版寫入、也完全理解的檔案格式。
	SchemaVersion = 2

	LayoutStandard = "standard" // 標準（大千）注音鍵盤排列
	LayoutETen     = "eten"     // 倚天 41 鍵（#83）
	LayoutHsu      = "hsu"      // 許氏（#183）
	LayoutPinyin   = "pinyin"   // 漢語拼音（#324）
	LayoutXiaohe   = "xiaohe"   // 小鶴雙拼
)

// 讀取結果的檔案狀態。
const (
	StateOK         = "ok"
	StateMissing    = "missing"
	StateCorrupt    = "corrupt"
	StateUnreadable = "unreadable"
)

// SetError 的代碼，供機器可讀的輸出使用。
const (
	CodeUnknownKey   = "unknown_key"
	CodeInvalidValue = "invalid_value"
)

var (
	// ErrReadOnly：設定檔來自較新版本，本版不覆寫。
	ErrReadOnly = errors.New("設定檔來自較新版本，本版只讀不寫")
	// ErrCorrupt：設定檔不是可解析的 JSON 物件。
	ErrCorrupt = errors.New("設定檔無法解析")
)

type Settings struct {
	Selection           string `json:"selection"`
	Punctuation         bool   `json:"punctuation"`
	DocumentContext     bool   `json:"document_context"`
	MixedInput          bool   `json:"mixed_input"`
	EnglishAutocomplete bool   `json:"english_autocomplete"`
	LeftShift           bool   `json:"left_shift"` // 舊欄位：ToggleKey 含左 Shift。讀新檔時由 ToggleKey 推出，存檔時一併寫回給舊版讀
	// ToggleKey 是單按哪個 Shift 切換注音／英文（#117）：right、both、left、none。macOS 預設 none，Windows both（#206），Linux right。
	// 檔案沒有這個欄位時沿用平台預設；舊欄位 left_shift=true 保留為 both。Shift 加字母一律打大寫，不算切換。
	ToggleKey string `json:"toggle_key"`
	// ShiftTapMS 是單按 Shift 切換中英的時限（毫秒，#319）：按下到放開在這個時間內才算單按。只接受 ShiftTapChoices，
	// 預設 300（缺欄位時也是）。外殼從 health 的 shift_tap_ms 拿到它。不屬於輸入習慣風格。
	ShiftTapMS int `json:"shift_tap_ms"`
	// ModeMemory 是切換視窗或輸入框後的中英模式（#115）：native 照平台原本的做法（Windows 每個程式各自記住、
	// Linux 回到注音），shared 全部共用同一個模式（macOS 的預設，同系統輸入方式全域共用）。
	ModeMemory string `json:"mode_memory"`
	// StartMode 是開始時的中英模式（#160）：zhuyin（預設，檔案沒有這個欄位時也是）或 english。沒有記住的模式時
	// 從它開始：Windows 每個新開的程式、macOS／Linux 每次換到輸入框（mode_memory=native），或登入後
	// 第一個模式（mode_memory=shared）。
	StartMode          string `json:"start_mode"`
	EscClear           bool   `json:"esc_clear"`            // 按 Esc 清除整段組字（多數注音輸入法的預設）；false 時只清未打完的注音
	SpaceSelects       bool   `json:"space_selects"`        // 注音打完後空白開候選（預設）；false 時空白輸入空格、↓ 選字（#107、#110）
	AdvanceAfterSelect bool   `json:"advance_after_select"` // 從候選窗選字後游標移到所選詞後面；預設 false 游標留在原處（#133）
	ChineseCompletion  bool   `json:"chinese_completion"`   // 中文組字時提示可接在後面的字，預設開啟
	AutoCandidates     bool   `json:"auto_candidates"`      // 組字時顯示候選，Shift＋數字選字，預設關閉
	// RightAcceptsRewrite：游標在組字最後時，→ 也接受會改已打文字的建議（同音替換、次佳提示、拼字修正），同 Tab；
	// 預設 false，這些建議只有 Tab 能接受，→ 只接受往後補的補全。
	RightAcceptsRewrite bool   `json:"right_accepts_rewrite"`
	CandidateCursor     string `json:"candidate_cursor"`
	CandidateLayout     string `json:"candidate_layout"`
	// CandidateSize 是候選字大小（#396，只有 macOS、Windows）：standard（預設，缺欄位時也是）、large 或 extra-large。
	// 外殼畫的候選窗整個跟著放大（候選字、選字鍵、附註、頁碼、提示與 macOS 的浮動組字）；引擎不看，health／open 的
	// candidate_font_size 告訴外殼候選字幾點（CandidateFontSize）。Linux 的候選窗由 Fcitx5／IBus 畫，字型在它們自己的設定。
	CandidateSize string `json:"candidate_size"`
	// CandidateRows 是「多排」一頁排幾排（#474，只有 macOS、Windows）：2（預設，缺欄位時也是，照每頁候選數排）、4 或 6。
	CandidateRows    string `json:"candidate_rows"`
	EmojiShortcut    string `json:"emoji_shortcut"`
	EmojiEqualsFirst bool   `json:"emoji_equals_first"`
	KeyboardLayout   string `json:"keyboard_layout"` // standard（預設）、eten（倚天 41 鍵，#83）、hsu（許氏，#183）、pinyin（漢語拼音，#324）或 xiaohe（小鶴雙拼）
	// OutputSimplified：送出時把繁體轉成簡體（#118）；組字、候選與學習仍是繁體。預設 false。
	OutputSimplified bool `json:"output_simplified"`
	// SimplifiedHotkey：按 SimplifiedHotkeyLabel 的快捷鍵切換「輸出簡體字」（#192）。預設 false：外殼不攔這個鍵，
	// 照舊交給應用程式。切換跟輸入法選單同一條即時請求（output_simplified），不重啟引擎。
	SimplifiedHotkey bool `json:"simplified_hotkey"`
	// SelectionKeys 是候選窗的選字鍵（#112）：1234567890（預設，檔案沒有這個欄位時也是）、1234qweras、asdfghjkl;、
	// qwerasdfzx 或 asdfzxcvbn（#452）。
	// 換成字母鍵時數字 1–0 仍照位置選字。
	SelectionKeys string `json:"selection_keys"`
	// CtrlPunctuation：中文模式按 Ctrl＋, . ' ; 與 Ctrl＋Shift＋/ 1 ; 9 0 打全形標點（#168、#231）。預設 true；
	// 想保留程式快速鍵（VS Code 的 Ctrl＋, 等）時關閉，這些鍵照舊交給應用程式。
	CtrlPunctuation bool `json:"ctrl_punctuation"`
	// ShiftSymbolHalfwidth：注音模式的 Shift＋符號鍵打原本那個全形標點的半形版本（#258，Shift＋, 是 ,、Shift＋9 是 (），
	// 沒有對應半形的（『』……——）打鍵帽字元；全形標點改按 Ctrl＋符號。
	// 預設 false（缺欄位時也是），照舊打全形標點。不屬於輸入習慣風格，任何風格都能單獨開關。
	ShiftSymbolHalfwidth bool `json:"shift_symbol_halfwidth"`
	// DayiAddress：靈犀大易沒在打字時，' [ ] - \ ` 打號、路、街、鄉、鎮、巷，不打標點。只有靈犀字根讀寫這一欄。
	DayiAddress bool `json:"dayi_address,omitempty"`
	// DoubleBackspaceMS：打字根時，這段時間（毫秒）內連按兩次 Backspace 清掉整個碼。0 是關閉（預設，缺欄位時也是），
	// 其他只接受 DoubleBackspaceChoices。速成最多留一碼，不適用。只有靈犀字根讀寫這一欄。
	DoubleBackspaceMS int `json:"double_backspace_ms,omitempty"`
	// GuessAutoCommit：列出錯碼的猜測後，打下一個字根就送出反白的字。預設關閉，速成不適用。只有靈犀字根讀寫這一欄。
	GuessAutoCommit bool `json:"guess_auto_commit,omitempty"`
	// AllSymbolsHalfwidth：「標點寬度」選「所有符號鍵打半形」（#282）：注音模式所有排列有全形標點的鍵（含未按 Shift 的
	// [ ] ' \）都打鍵帽上的半形字元，全形標點用 Ctrl＋符號（這時 Ctrl＋標點固定開啟，標準注音的「不打聲調也能選字」暫停）。
	// 只在 ShiftSymbolHalfwidth 也是 true 時成立：舊版只認得那一個欄位，讀到的是最接近的「Shift＋符號打半形」；
	// 舊版把它關掉時，這一欄的殘值不會讓新版變回全部半形（讀取時兩者取 AND）。預設 false（缺欄位時也是）。
	AllSymbolsHalfwidth bool `json:"all_symbols_halfwidth"`
	// #145：只讓指定的符號鍵打鍵帽上的半形字元。所有符號鍵打半形時保留個別選擇。
	HalfwidthBackslash   bool `json:"halfwidth_backslash"`
	HalfwidthUnderscore  bool `json:"halfwidth_underscore"`
	HalfwidthDoubleQuote bool `json:"halfwidth_double_quote"`
	// CJKLatinSpace：送出時在同一次送出的文字裡，漢字與英文字母直接相連的地方補一個半形空格（#273，「用Python寫」送出
	// 「用 Python 寫」）。預設 false（缺欄位時也是）。不屬於輸入習慣風格，任何風格都能單獨開關。
	CJKLatinSpace bool `json:"cjk_latin_space"`
	// CJKDigitSpace：「自動加空格」選「中英文與數字之間」（#365）：漢字與半形數字直接相連的地方也補（「第2版」送出
	// 「第 2 版」）。只在 CJKLatinSpace 也是 true 時成立，同 AllSymbolsHalfwidth：舊版只認得那一個欄位，讀到的是最接近的
	// 「中英文之間」；舊版把它關掉時，這一欄的殘值不會讓新版變成兩種都補（讀取時兩者取 AND）。沒有「只補數字」這個選項。
	// 預設 false（缺欄位時也是）。
	CJKDigitSpace bool `json:"cjk_digit_space"`
	// ZhuyinErrorHint：打錯注音時提示（#300）。按了聲調但讀音沒有字（模糊音的近音也沒有）時不收這個聲調，注音停住等修改，
	// Windows、macOS 發出提示音，Linux 在組字區標示；緊接著再按一次同一個聲調照舊原樣留下。只有一個注音符號時不擋。預設 true（缺欄位時也是）。
	// 中英混打與不打聲調時不作用。不屬於輸入習慣風格，任何風格都能單獨開關。
	ZhuyinErrorHint bool `json:"zhuyin_error_hint"`
	// PersonalLearning：記住我選的字詞（#297，跟手機 App 的 personal_learning 同名）。預設 true（缺欄位時也是）。
	// 關閉時引擎照常選字（神經選字、依前文選字、已學到的資料都照用），只是送出與手選不再寫進個人資料（user.json）。
	// 「我的詞彙」不受影響。不屬於輸入習慣風格，任何風格都能單獨開關。
	PersonalLearning bool `json:"personal_learning"`
	// CapsLockEnglish：Caps Lock 開著時直接打英文（#173，Windows、Linux）。預設 false：注音模式不理 Caps Lock（#168）。
	// 開啟時 Caps Lock 是暫時的英文模式：字母大寫、數字與符號半形，關掉回到原本的模式。macOS 一律如此（#84），不用這一項。
	CapsLockEnglish bool `json:"caps_lock_english"`
	// #477 解除系統大寫鎖定只由外殼在手動切回注音時執行，不隨輸入習慣切換。
	CapsLockOffOnZhuyin bool `json:"caps_lock_off_on_zhuyin"`
	// ModeSwitchHint：切換中英時在游標旁提示（#388，只有 macOS）。單按 Shift 或開關 Caps Lock 切換時，macOS 外殼在游標旁
	// 顯示「中」或「英」約 0.8 秒；關閉時不顯示。預設 true（缺欄位時也是）。外殼從 health／open 的 mode_switch_hint 拿到它。
	// Fcitx5 的提示是 Fcitx 自己的（全域選項「顯示輸入法資訊」）；IBus、Windows 沒有游標旁的提示。不屬於輸入習慣風格。
	ModeSwitchHint bool `json:"mode_switch_hint"`
	// Toneless：不打聲調也能選字（#150，聲調選填）。預設 false。開啟時沒打聲調的音節由解碼決定、有打的照聲調；
	// 中英混打的自動判斷停用（與混打二選一），已儲存的 mixed_input 不動，關掉這一項就照舊。
	Toneless bool  `json:"toneless"`
	Fuzzy    Fuzzy `json:"fuzzy,omitzero"`
	// 0.2.0 開發期間的內部開關 preview_0_2（#128）已拿掉：自訂詞彙、加詞按鍵、「我的片語」、本機 API 等
	// 入口 0.2.0 起所有人都有。舊檔裡的 preview_0_2 不論值為何都忽略，存檔時移除（retiredKeys）。

	// extra 是本版沒有解讀、但存檔要原樣寫回的成員（JSON 物件，鍵已排序）：未知欄位，
	// 以及已知欄位中本版讀不懂的值。用原文字串保存，Settings 才能維持可比較。
	extra    string
	profiles string // canonical JSON keeps Settings comparable
	// readOnly：檔案的 schema 比本版新，或不是整數，所以不覆寫。
	readOnly       bool
	profileInvalid bool
}

// Fuzzy 是各組模糊音的啟用方式：off、select（預設，開候選時合併近音）或 auto（另在語境明顯支持近音時自動改字）。
// 欄位缺漏視為預設 select，關閉要明確寫 off；值不認得（包含不是字串的 JSON）時只有那一組當作 off。
// 本版不認得的成員（較新版本新增的配對、已知配對的非字串值、型別不同的整個 fuzzy 欄位）
// 原文保留到下次存檔：較新版本寫入的設定不被舊版沖掉，也不會讓整份設定檔被拒收。
type Fuzzy struct {
	ZZh   string // ㄗ／ㄓ
	CCh   string // ㄘ／ㄔ
	SSh   string // ㄙ／ㄕ
	EnEng string // ㄣ／ㄥ

	extra string // 其他成員的原文（JSON 物件，鍵已排序）；沒有時為空字串
	other string // fuzzy 欄位不是物件時的原文
}

func (f *Fuzzy) field(p fuzzy.Pair) *string {
	switch p {
	case fuzzy.ZZh:
		return &f.ZZh
	case fuzzy.CCh:
		return &f.CCh
	case fuzzy.SSh:
		return &f.SSh
	}
	return &f.EnEng
}

func (f *Fuzzy) UnmarshalJSON(b []byte) error {
	*f = Fuzzy{}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(b, &members); err != nil {
		f.other = string(b) // 型別不同：視為全部關閉，原文保留
		return nil
	}
	for _, p := range fuzzy.Pairs() {
		raw, ok := members[p.ID()]
		var value string
		if ok && json.Unmarshal(raw, &value) == nil {
			*f.field(p) = value
			delete(members, p.ID())
		}
	}
	if len(members) > 0 {
		extra, err := json.Marshal(members)
		if err != nil {
			return err
		}
		f.extra = string(extra)
	}
	return nil
}

func (f Fuzzy) MarshalJSON() ([]byte, error) {
	members := map[string]json.RawMessage{}
	if f.extra != "" {
		if err := json.Unmarshal([]byte(f.extra), &members); err != nil {
			return nil, err
		}
	}
	for _, p := range fuzzy.Pairs() {
		if v := *f.field(p); v != "" {
			raw, _ := json.Marshal(v)
			members[p.ID()] = raw
		}
	}
	if len(members) == 0 && f.other != "" {
		return []byte(f.other), nil
	}
	return json.Marshal(members)
}

// set 修改一組配對；寫入明確的值就蓋掉先前保留的非字串原文。
func (f *Fuzzy) set(p fuzzy.Pair, value string) {
	*f.field(p) = value
	f.other = ""
	if f.extra == "" {
		return
	}
	var members map[string]json.RawMessage
	if json.Unmarshal([]byte(f.extra), &members) != nil {
		return
	}
	delete(members, p.ID())
	f.extra = ""
	if len(members) > 0 {
		if b, err := json.Marshal(members); err == nil {
			f.extra = string(b)
		}
	}
}

// hasMember：這組配對在檔案裡有本版讀不懂的值（保留在 extra），不能當成缺漏套用預設。
func (f Fuzzy) hasMember(p fuzzy.Pair) bool {
	if f.extra == "" {
		return false
	}
	var members map[string]json.RawMessage
	if json.Unmarshal([]byte(f.extra), &members) != nil {
		return false
	}
	_, ok := members[p.ID()]
	return ok
}

// hasUnknown：fuzzy 欄位含本版不認得、存檔時原樣保留的內容。
func (f Fuzzy) hasUnknown() bool { return f.extra != "" || f.other != "" }

// DefaultFuzzy 是沒有設定時各組模糊音的模式。
const DefaultFuzzy = "select"

// FuzzyConfig 轉成核心使用的設定。整個 fuzzy 欄位型別不對時全部關閉。
func (s Settings) FuzzyConfig() fuzzy.Config {
	var c fuzzy.Config
	if s.Fuzzy.other != "" {
		return c
	}
	for _, p := range fuzzy.Pairs() {
		value := *s.Fuzzy.field(p)
		if value == "" && !s.Fuzzy.hasMember(p) {
			value = DefaultFuzzy
		}
		if m, ok := fuzzy.ParseMode(value); ok {
			c = c.With(p, m)
		}
	}
	return c
}

func Default() Settings {
	s := Settings{Selection: Neural, Punctuation: false, DocumentContext: true, ChineseCompletion: true, CandidateCursor: defaultCandidateCursor(runtime.GOOS), CandidateLayout: "vertical", CandidateSize: SizeStandard, CandidateRows: RowsDefault, EmojiShortcut: "equals", EmojiEqualsFirst: true, EscClear: true, SpaceSelects: true, KeyboardLayout: LayoutStandard, SelectionKeys: SelectDigits, CtrlPunctuation: true, ZhuyinErrorHint: true, PersonalLearning: true, ModeSwitchHint: true,
		ToggleKey: defaultToggleKey(runtime.GOOS), ShiftTapMS: DefaultShiftTapMS, ModeMemory: defaultModeMemory(runtime.GOOS), StartMode: StartZhuyin}
	s.LeftShift = s.TogglesLeft() // 舊欄位跟著切換鍵：Windows 預設左右 Shift 時是 true（#206）
	return s
}

// 選字鍵（#112）。值就是依序對應第 1–10 項的鍵（每頁不到 10 個時用前面幾個）；不開放自訂。
const (
	SelectDigits = "1234567890"
	SelectQwer   = "1234qweras"
	SelectHome   = "asdfghjkl;"
	SelectUpper  = "qwerasdfzx"
	SelectLower  = "asdfzxcvbn"
)

// 中英切換鍵（#117）。
const (
	ToggleRight = "right"
	ToggleBoth  = "both"
	ToggleLeft  = "left"
	ToggleNone  = "none"
)

// macOS 預設沿用系統的輸入來源切換，避免誤觸 Shift 後留在英文模式；想用 Shift 的使用者可在設定開啟。
// Windows 比照系統內建注音的習慣，左右 Shift 單按都切換（#206；舊用戶的 right 由 AdoptBothShift 換一次）。
// Linux 的 Fcitx5 預設把左 Shift 當暫時切換輸入法，維持右 Shift。
func defaultToggleKey(goos string) string {
	switch goos {
	case "darwin":
		return ToggleNone
	case "windows":
		return ToggleBoth
	}
	return ToggleRight
}

// 單按 Shift 切換中英的時限（#319）：選單的選項與預設，單位毫秒。#117 起固定 300；按得慢的人要長一點，
// 常誤切的人要短一點。RIME 固定 500 毫秒。
var ShiftTapChoices = []int{200, 300, 400, 500, 600}

const DefaultShiftTapMS = 300

// DoubleBackspaceChoices 是「連按兩次 Backspace」可選的間隔（毫秒），另外可以關閉。
var DoubleBackspaceChoices = []int{100, 130, 150, 170, 200}

// doubleBackspaceDescription：Windows 的外殼在沒有組字時不把 Backspace 交給引擎，多按的仍會刪到前面的字。
func doubleBackspaceDescription(goos string) string {
	if goos == "windows" {
		return "打錯時連按兩下就清掉整個碼，多按會刪到前面的字；速成不適用。"
	}
	return "打錯時連按兩下就清掉整個碼；速成不適用，按 Esc 一樣能清除。"
}

func (s Settings) doubleBackspace() string {
	if s.DoubleBackspaceMS == 0 {
		return "off"
	}
	return strconv.Itoa(s.DoubleBackspaceMS)
}

// ShiftTapMillis 是引擎回報給外殼的單按時限（毫秒）；值不在選單裡（零值的 Settings）時是預設的 300。
func (s Settings) ShiftTapMillis() int {
	if slices.Contains(ShiftTapChoices, s.ShiftTapMS) {
		return s.ShiftTapMS
	}
	return DefaultShiftTapMS
}

// 切換視窗後的中英模式（#115）。
const (
	ModeNative = "native"
	ModeShared = "shared"
)

// 開始時的中英模式（#160）；值與引擎快照的 mode 相同。
const (
	StartZhuyin  = "zhuyin"
	StartEnglish = "english"
)

// StartsEnglish 回報開始時是否為英文模式：設定檔的 start_mode，但沒有 Shift 能切回注音時一律是注音（#184）。
func (s Settings) StartsEnglish() bool { return s.startsEnglish(runtime.GOOS) }

func (s Settings) startsEnglish(goos string) bool {
	return s.StartMode == StartEnglish && !s.startModeLocked(goos)
}

// EffectiveStartMode 是實際使用的開始模式（zhuyin／english），引擎回報給外殼與設定程式的就是它。
func (s Settings) EffectiveStartMode() string {
	if s.StartsEnglish() {
		return StartEnglish
	}
	return StartZhuyin
}

// startModeLocked：中英切換鍵設為不用 Shift、這個平台又沒有其他切回注音的方法時，開始時的模式固定是注音（#184）。
// 不然開始時英文就再也打不出注音：macOS 的 Caps Lock 短按切換的是系統輸入來源、按住只是暫時的大寫英文，
// Fcitx5 沒有切換中英的選單項目。Windows 一律可以按 Ctrl＋空白鍵或點工作列的中／英，不受限制。
// 設定檔的值不動，改回用 Shift 切換就照原本的選擇。
func (s Settings) startModeLocked(goos string) bool {
	return s.ToggleKey == ToggleNone && goos != "windows"
}

// defaultModeMemory：照各平台使用者的習慣：macOS 系統的輸入方式預設全域共用；
// Windows 的注音輸入法每個程式各自記住、Linux 的框架沒有一致的習慣，維持平台原本的做法。
func defaultModeMemory(goos string) string {
	if goos == "darwin" {
		return ModeShared
	}
	return ModeNative
}

// TogglesLeft／TogglesRight 回報單按左／右 Shift 是否切換中英。
func (s Settings) TogglesLeft() bool  { return s.ToggleKey == ToggleBoth || s.ToggleKey == ToggleLeft }
func (s Settings) TogglesRight() bool { return s.ToggleKey == ToggleBoth || s.ToggleKey == ToggleRight }

func (s *Settings) setToggleKey(v string) {
	s.ToggleKey = v
	s.LeftShift = s.TogglesLeft()
}

// defaultCandidateCursor 只由宿主決定；核心不讀取作業系統。
func defaultCandidateCursor(goos string) string {
	if goos == "darwin" {
		return "before"
	}
	return "after"
}

// UnmarshalJSON 逐欄位解讀：讀不懂的欄位退回預設，原文放進 extra 等存檔時寫回。
func (s *Settings) UnmarshalJSON(b []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(b, &members); err != nil {
		return err
	}
	*s = Default()
	kept := map[string]json.RawMessage{}
	_, hasToggle := members["toggle_key"]
	take := func(key string) (json.RawMessage, bool) {
		raw, ok := members[key]
		delete(members, key)
		return raw, ok
	}
	if raw, ok := take("selection"); ok {
		var v string
		if json.Unmarshal(raw, &v) == nil && (v == Neural || v == Statistical) {
			s.Selection = v
		} else {
			kept["selection"] = raw
		}
	}
	boolean := func(key string, dst *bool) {
		if raw, ok := take(key); ok && json.Unmarshal(raw, dst) != nil {
			kept[key] = raw
		}
	}
	for _, field := range []struct {
		key string
		dst *bool
	}{{"punctuation", &s.Punctuation}, {"document_context", &s.DocumentContext}, {"mixed_input", &s.MixedInput}, {"english_autocomplete", &s.EnglishAutocomplete}, {"left_shift", &s.LeftShift}, {"esc_clear", &s.EscClear}, {"space_selects", &s.SpaceSelects}, {"advance_after_select", &s.AdvanceAfterSelect}, {"chinese_completion", &s.ChineseCompletion}, {"auto_candidates", &s.AutoCandidates}, {"right_accepts_rewrite", &s.RightAcceptsRewrite}, {"emoji_equals_first", &s.EmojiEqualsFirst}, {"output_simplified", &s.OutputSimplified}, {"simplified_hotkey", &s.SimplifiedHotkey}, {"ctrl_punctuation", &s.CtrlPunctuation}, {"shift_symbol_halfwidth", &s.ShiftSymbolHalfwidth}, {"all_symbols_halfwidth", &s.AllSymbolsHalfwidth}, {"cjk_latin_space", &s.CJKLatinSpace}, {"cjk_digit_space", &s.CJKDigitSpace}, {"zhuyin_error_hint", &s.ZhuyinErrorHint}, {"personal_learning", &s.PersonalLearning}, {"caps_lock_english", &s.CapsLockEnglish}, {"caps_lock_off_on_zhuyin", &s.CapsLockOffOnZhuyin}, {"mode_switch_hint", &s.ModeSwitchHint}, {"toneless", &s.Toneless}} {
		boolean(field.key, field.dst)
	}
	if product.Zigen {
		boolean("dayi_address", &s.DayiAddress)
		boolean("guess_auto_commit", &s.GuessAutoCommit)
		if raw, ok := take("double_backspace_ms"); ok {
			var ms int
			if json.Unmarshal(raw, &ms) == nil && (ms == 0 || slices.Contains(DoubleBackspaceChoices, ms)) {
				s.DoubleBackspaceMS = ms
			} else {
				kept["double_backspace_ms"] = raw
			}
		}
	} else {
		boolean("halfwidth_backslash", &s.HalfwidthBackslash)
		boolean("halfwidth_underscore", &s.HalfwidthUnderscore)
		boolean("halfwidth_double_quote", &s.HalfwidthDoubleQuote)
	}
	s.AllSymbolsHalfwidth = s.AllSymbolsHalfwidth && s.ShiftSymbolHalfwidth // #282：見欄位說明
	s.CJKDigitSpace = s.CJKDigitSpace && s.CJKLatinSpace                    // #365：見欄位說明
	for _, key := range retiredKeys {
		take(key) // 已拿掉的鍵：不論值為何都不保留，下次存檔就從檔案消失
	}
	if raw, ok := take("fuzzy"); ok {
		if err := json.Unmarshal(raw, &s.Fuzzy); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		key    string
		dst    *string
		values []string
	}{
		{"candidate_cursor", &s.CandidateCursor, []string{"before", "after"}},
		{"candidate_layout", &s.CandidateLayout, []string{"vertical", "grid", "horizontal"}},
		{"candidate_size", &s.CandidateSize, CandidateSizes},
		{"candidate_rows", &s.CandidateRows, CandidateRowChoices},
		{"emoji_shortcut", &s.EmojiShortcut, []string{"off", "equals"}},
		{"keyboard_layout", &s.KeyboardLayout, []string{LayoutStandard, LayoutETen, LayoutHsu, LayoutPinyin, LayoutXiaohe}},
		{"selection_keys", &s.SelectionKeys, []string{SelectDigits, SelectQwer, SelectHome, SelectUpper, SelectLower}},
		{"toggle_key", &s.ToggleKey, []string{ToggleRight, ToggleBoth, ToggleLeft, ToggleNone}},
		{"mode_memory", &s.ModeMemory, []string{ModeNative, ModeShared}},
		{"start_mode", &s.StartMode, []string{StartZhuyin, StartEnglish}},
	} {
		if raw, ok := take(field.key); ok {
			var value string
			if json.Unmarshal(raw, &value) == nil && slices.Contains(field.values, value) {
				*field.dst = value
			} else {
				kept[field.key] = raw
			}
		}
	}
	if raw, ok := take("shift_tap_ms"); ok { // #319：只認選單裡的整數毫秒
		var ms int
		if json.Unmarshal(raw, &ms) == nil && slices.Contains(ShiftTapChoices, ms) {
			s.ShiftTapMS = ms
		} else {
			kept["shift_tap_ms"] = raw
		}
	}
	// 舊檔只有 left_shift：推出切換鍵。新檔以 toggle_key 為準，left_shift 跟著它（舊版寫的 left_shift 不蓋過它）。
	if !hasToggle && s.LeftShift {
		s.ToggleKey = ToggleBoth
	}
	s.LeftShift = s.TogglesLeft()
	if raw, ok := take("schema"); ok {
		var n int
		if json.Unmarshal(raw, &n) != nil || n > SchemaVersion {
			s.readOnly = true // 比本版新，或本版讀不懂的格式標記：不覆寫
		}
	}
	if raw, ok := take("input_profile"); ok {
		s.loadProfiles(raw)
	}
	for key, raw := range members {
		kept[key] = raw
	}
	if len(kept) > 0 {
		extra, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		s.extra = string(extra)
	}
	return nil
}

// MarshalJSON 依固定順序寫出已知欄位，其後接保留的原文成員。
func (s Settings) MarshalJSON() ([]byte, error) {
	kept := map[string]json.RawMessage{}
	if s.extra != "" {
		if err := json.Unmarshal([]byte(s.extra), &kept); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	put := func(key string, raw []byte) {
		if buf.Len() > 1 {
			buf.WriteByte(',')
		}
		k, _ := json.Marshal(key)
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(raw)
	}
	typed := func(key string, value any) error {
		if raw, ok := kept[key]; ok { // 本版讀不懂的值：原文寫回，直到使用者明確改它
			delete(kept, key)
			put(key, raw)
			return nil
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		put(key, raw)
		return nil
	}
	put("schema", []byte(fmt.Sprint(SchemaVersion)))
	for _, field := range []struct {
		key   string
		value any
	}{{"selection", s.Selection}, {"punctuation", s.Punctuation}, {"document_context", s.DocumentContext}, {"mixed_input", s.MixedInput}, {"english_autocomplete", s.EnglishAutocomplete}, {"left_shift", s.LeftShift}, {"esc_clear", s.EscClear}, {"space_selects", s.SpaceSelects}, {"candidate_cursor", s.CandidateCursor}, {"advance_after_select", s.AdvanceAfterSelect}, {"chinese_completion", s.ChineseCompletion}, {"auto_candidates", s.AutoCandidates}, {"right_accepts_rewrite", s.RightAcceptsRewrite}, {"candidate_layout", s.CandidateLayout}, {"candidate_size", s.CandidateSize}, {"candidate_rows", s.CandidateRows}, {"emoji_shortcut", s.EmojiShortcut}, {"emoji_equals_first", s.EmojiEqualsFirst}, {"keyboard_layout", s.KeyboardLayout}, {"selection_keys", s.SelectionKeys}, {"toggle_key", s.ToggleKey}, {"shift_tap_ms", s.ShiftTapMillis()}, {"mode_memory", s.ModeMemory}, {"start_mode", s.StartMode}, {"output_simplified", s.OutputSimplified}, {"simplified_hotkey", s.SimplifiedHotkey}, {"ctrl_punctuation", s.CtrlPunctuation}, {"shift_symbol_halfwidth", s.ShiftSymbolHalfwidth}, {"all_symbols_halfwidth", s.AllSymbolsHalfwidth}, {"cjk_latin_space", s.CJKLatinSpace}, {"cjk_digit_space", s.CJKDigitSpace}, {"zhuyin_error_hint", s.ZhuyinErrorHint}, {"personal_learning", s.PersonalLearning}, {"caps_lock_english", s.CapsLockEnglish}, {"caps_lock_off_on_zhuyin", s.CapsLockOffOnZhuyin}, {"mode_switch_hint", s.ModeSwitchHint}, {"toneless", s.Toneless}} {
		if err := typed(field.key, field.value); err != nil {
			return nil, err
		}
	}
	if product.Zigen {
		if err := typed("dayi_address", s.DayiAddress); err != nil {
			return nil, err
		}
		if err := typed("double_backspace_ms", s.DoubleBackspaceMS); err != nil {
			return nil, err
		}
		if err := typed("guess_auto_commit", s.GuessAutoCommit); err != nil {
			return nil, err
		}
	} else {
		if err := typed("halfwidth_backslash", s.HalfwidthBackslash); err != nil {
			return nil, err
		}
		if err := typed("halfwidth_underscore", s.HalfwidthUnderscore); err != nil {
			return nil, err
		}
		if err := typed("halfwidth_double_quote", s.HalfwidthDoubleQuote); err != nil {
			return nil, err
		}
	}
	if s.profiles != "" {
		put("input_profile", []byte(s.profiles))
	}
	if s.Fuzzy != (Fuzzy{}) {
		raw, err := json.Marshal(s.Fuzzy)
		if err != nil {
			return nil, err
		}
		put("fuzzy", raw)
	}
	names := make([]string, 0, len(kept))
	for key := range kept {
		names = append(names, key)
	}
	sort.Strings(names)
	for _, key := range names {
		put(key, kept[key])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// forget 丟掉某個欄位保留的原文：使用者明確設定它之後，不再寫回舊值。
func (s *Settings) forget(key string) {
	if s.extra == "" {
		return
	}
	var kept map[string]json.RawMessage
	if json.Unmarshal([]byte(s.extra), &kept) != nil {
		return
	}
	delete(kept, key)
	s.extra = ""
	if len(kept) > 0 {
		if b, err := json.Marshal(kept); err == nil {
			s.extra = string(b)
		}
	}
}

// ReadOnly 回報檔案是否來自較新版本：是的話 Save 會拒絕。
func (s Settings) ReadOnly() bool { return s.readOnly }

// notes 說明讀取時的退回與保留，給人讀（settings --json 的 notes）。
func (s Settings) notes() []string {
	var out []string
	var kept map[string]json.RawMessage
	if s.extra != "" {
		_ = json.Unmarshal([]byte(s.extra), &kept)
	}
	for _, key := range []string{"selection", "punctuation", "document_context", "mixed_input", "english_autocomplete", "left_shift", "esc_clear", "space_selects", "candidate_cursor", "advance_after_select", "chinese_completion", "auto_candidates", "right_accepts_rewrite", "candidate_layout", "candidate_size", "candidate_rows", "emoji_shortcut", "emoji_equals_first", "keyboard_layout", "selection_keys", "toggle_key", "shift_tap_ms", "mode_memory", "start_mode", "output_simplified", "simplified_hotkey", "ctrl_punctuation", "shift_symbol_halfwidth", "all_symbols_halfwidth", "halfwidth_backslash", "halfwidth_underscore", "halfwidth_double_quote", "cjk_latin_space", "cjk_digit_space", "zhuyin_error_hint", "personal_learning", "caps_lock_english", "caps_lock_off_on_zhuyin", "mode_switch_hint", "toneless", "dayi_address", "double_backspace_ms", "guess_auto_commit"} {
		if raw, ok := kept[key]; ok {
			out = append(out, fmt.Sprintf("%s：本版不認得 %s，暫用預設值，存檔時保留原值", strings.ReplaceAll(key, "_", "-"), raw))
			delete(kept, key)
		}
	}
	if len(kept) > 0 {
		names := make([]string, 0, len(kept))
		for key := range kept {
			names = append(names, key)
		}
		sort.Strings(names)
		out = append(out, "含本版不認得的欄位："+strings.Join(names, "、")+"；存檔時原樣保留")
	}
	if s.Fuzzy.hasUnknown() {
		out = append(out, "fuzzy：含本版不認得的成員，存檔時原樣保留")
	}
	if s.readOnly {
		out = append(out, ErrReadOnly.Error())
	}
	return out
}

// Report 是讀取設定檔的完整結果：除了設定值，還有檔案狀態與讀取時的退回說明。
type Report struct {
	Path     string // 實際讀取的路徑；新舊檔都不存在時為指定的新路徑
	Settings Settings
	State    string   // StateOK、StateMissing、StateCorrupt、StateUnreadable
	Schema   int      // 檔案中的 schema；沒有時為 0
	ReadOnly bool     // 檔案來自較新版本：Save 會拒絕
	Notes    []string // 讀不懂而退回預設、或原樣保留的欄位
}

// readFile 區分真正缺檔與已存在但目標遺失的符號連結；後者不可啟用舊檔退回。
func readFile(path string) (b []byte, missing bool, err error) {
	b, err = os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		_, statErr := os.Lstat(path)
		if errors.Is(statErr, fs.ErrNotExist) {
			return nil, true, nil
		}
		if statErr != nil {
			return nil, false, statErr
		}
	}
	return b, false, err
}

// Read 讀取設定。Linux 標準新路徑不存在時才讀舊路徑；兩者都不存在回傳預設值。
// 個別欄位讀不懂只有那個欄位退回預設，不算錯誤。
// 只有檔案讀不到或根本不是 JSON 物件才回錯誤（同時回傳預設值與對應的 State）。
func Read(path string) (Report, error) {
	b, missing, err := readFile(path)
	if missing {
		if legacy := legacyPath(path); legacy != "" {
			old, oldMissing, oldErr := readFile(legacy)
			if !oldMissing {
				b, path, missing, err = old, legacy, false, oldErr
			}
		}
	}
	if missing {
		return Report{Path: path, Settings: freshSettings(), State: StateMissing}, nil
	}
	if err != nil {
		return Report{Path: path, Settings: Default(), State: StateUnreadable}, err
	}
	var s Settings
	if err = json.Unmarshal(b, &s); err != nil {
		return Report{Path: path, Settings: Default(), State: StateCorrupt}, fmt.Errorf("%s：%w：%v", path, ErrCorrupt, err)
	}
	r := Report{Path: path, Settings: s, State: StateOK, ReadOnly: s.readOnly, Notes: s.notes()}
	var head struct {
		Schema int `json:"schema"`
	}
	_ = json.Unmarshal(b, &head) // schema 不是整數時保持 0；ReadOnly 已另外標記
	r.Schema = head.Schema
	return r, nil
}

// Load 讀取設定；檔案不存在時回傳預設值。讀不懂的個別欄位已退回預設，不算錯誤；
// 檔案不是可解析的 JSON 物件時回傳預設值與錯誤，呼叫端應回退預設值並記錄。
func Load(path string) (Settings, error) {
	r, err := Read(path)
	return r.Settings, err
}

// KeepToggleKey 在設定檔沒有記下中英切換鍵時寫入 value，回報是否寫入（#167：升級前的平台預設和現在不同，
// 升級的人保留原本的行為）。已有 toggle_key、舊版的 left_shift=true（已推出 both）、來自較新版本或無法解析的檔案都不動；
// 寫過一次之後檔案就有 toggle_key，使用者之後自己改的值不會被蓋回去。
// 只加這一個欄位：其他欄位與未知欄位逐字保留，不把其餘的預設值寫成使用者的選擇；缺檔時只寫 schema 與 toggle_key。
func KeepToggleKey(path, value string) (bool, error) {
	if !slices.Contains([]string{ToggleRight, ToggleBoth, ToggleLeft, ToggleNone}, value) {
		return false, &SetError{Code: CodeInvalidValue, Msg: "不認得的切換鍵：" + value}
	}
	b, missing, err := readFile(path)
	if err != nil {
		return false, err
	}
	if missing && legacyPath(path) != "" {
		if _, oldMissing, _ := readFile(legacyPath(path)); !oldMissing {
			return false, nil // 讀的是舊路徑的設定：不在新路徑另寫一份把它蓋掉
		}
	}
	entry, _ := json.Marshal(value)
	var out []byte
	if missing {
		out = []byte(fmt.Sprintf("{\n  \"schema\": %d,\n  \"toggle_key\": %s\n}\n", SchemaVersion, entry))
	} else {
		var members map[string]json.RawMessage
		if err = json.Unmarshal(b, &members); err != nil || members == nil {
			return false, fmt.Errorf("%s：%w", path, ErrCorrupt)
		}
		var s Settings
		if err = json.Unmarshal(b, &s); err != nil {
			return false, fmt.Errorf("%s：%w：%v", path, ErrCorrupt, err)
		}
		// 舊版的 left_shift=true 已推出 both：看檔案裡的原值，不看由切換鍵推出的 s.LeftShift（平台預設是左右 Shift 時也是 true）。
		if _, ok := members["toggle_key"]; ok || s.readOnly || string(bytes.TrimSpace(members["left_shift"])) == "true" {
			return false, nil
		}
		body := bytes.TrimRight(b, " \t\r\n")
		if len(body) == 0 || body[len(body)-1] != '}' {
			return false, fmt.Errorf("%s：%w", path, ErrCorrupt)
		}
		sep := ","
		if len(members) == 0 {
			sep = ""
		}
		out = append(append([]byte{}, body[:len(body)-1]...), []byte(sep+"\n  \"toggle_key\": "+string(entry)+"\n}\n")...)
		// 逐字插入前一個成員之後：前面是空白或換行時照樣是合法 JSON，寫入前再核對一次。
		var check map[string]json.RawMessage
		if json.Unmarshal(out, &check) != nil || len(check) != len(members)+1 {
			return false, fmt.Errorf("%s：%w", path, ErrCorrupt)
		}
	}
	return true, writeAtomic(path, out)
}

// Save 先寫暫存檔再改名，中斷時保留原設定。讀到的未知欄位與讀不懂的值原樣寫回；
// 來自較新版本的檔案回傳 ErrReadOnly，不覆寫。
func Save(path string, s Settings) error {
	if s.readOnly {
		return ErrReadOnly
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(b, '\n'))
}

func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return robustio.Rename(f.Name(), path)
}

// Quarantine 把無法解析的設定檔改名保留（settings.json.corrupt-時間），回傳新路徑；
// 之後 Read 會視為檔案不存在，使用者可以從預設值重新設定而不遺失原檔。
func Quarantine(path string, now time.Time) (string, error) {
	dst := path + ".corrupt-" + now.UTC().Format("20060102T150405Z")
	return dst, robustio.Rename(path, dst)
}

// SetError 是 Set 的錯誤：Code 供機器判斷（CodeUnknownKey、CodeInvalidValue），Msg 給人讀。
type SetError struct {
	Code string
	Key  string
	Msg  string
}

func (e *SetError) Error() string { return e.Msg }

type spec struct {
	key, label, description, def string
	values                       []string
	value                        func(Settings) string
}

// valueLabels 是選項的顯示名稱（Item.ValueLabels）；設定程式沒有時用自己的對照表。
func (s Settings) valueLabels(key string) map[string]string {
	switch key {
	case "toggle-key":
		return map[string]string{ToggleRight: "右 Shift", ToggleBoth: "左右 Shift", ToggleLeft: "左 Shift", ToggleNone: "不用 Shift"}
	case "start-mode":
		return map[string]string{StartZhuyin: product.Mode, StartEnglish: "英文"}
	case "selection-keys":
		return map[string]string{SelectDigits: "1 2 3 4 5 6 7 8 9 0", SelectQwer: "1 2 3 4 q w e r a s", SelectHome: "a s d f g h j k l ;", SelectUpper: "q w e r a s d f z x", SelectLower: "a s d f z x c v b n"}
	case "mode-memory":
		return map[string]string{ModeNative: modeNativeLabel(runtime.GOOS, s.StartsEnglish()), ModeShared: "全部共用同一個模式"}
	case "keyboard-layout":
		return map[string]string{LayoutStandard: "標準", LayoutETen: "倚天 41 鍵", LayoutHsu: "許氏", LayoutPinyin: "漢語拼音", LayoutXiaohe: "小鶴雙拼"}
	case "shift-tap-ms": // #319
		out := map[string]string{}
		for _, ms := range ShiftTapChoices {
			out[strconv.Itoa(ms)] = strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64) + " 秒"
		}
		return out
	case "shift-symbol-halfwidth":
		return map[string]string{"off": "全形標點", "on": "Shift＋符號打半形", "all": "所有符號鍵打半形"}
	case "dayi-keys":
		return map[string]string{"punctuation": "標點", "address": "地址"}
	case "double-backspace":
		out := map[string]string{"off": "關閉"}
		for _, ms := range DoubleBackspaceChoices {
			out[strconv.Itoa(ms)] = strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64) + " 秒內"
		}
		return out
	case "cjk-latin-space": // #365
		return map[string]string{"off": "關閉", "on": "中英文之間", "all": "中英文與數字之間"}
	case "candidate-size": // #396
		return map[string]string{SizeStandard: "標準", SizeLarge: "大", SizeExtraLarge: "特大"}
	case "candidate-rows": // #474
		return map[string]string{RowsDefault: "兩排", "4": "四排", "6": "六排"}
	}
	return nil
}

// cjkSpace 是「自動加空格」（cjk-latin-space）的值：off、on（中英文之間，#273）或 all（中英文與數字之間，#365）。
func (s Settings) cjkSpace() string {
	switch {
	case s.CJKLatinSpace && s.CJKDigitSpace:
		return "all"
	case s.CJKLatinSpace:
		return "on"
	}
	return "off"
}

// symbolWidth 是「標點寬度」（shift-symbol-halfwidth）的值：off、on（Shift＋符號打半形，#258）或 all（所有符號鍵打半形，#282）。
func (s Settings) symbolWidth() string {
	switch {
	case s.ShiftSymbolHalfwidth && s.AllSymbolsHalfwidth:
		return "all"
	case s.ShiftSymbolHalfwidth:
		return "on"
	}
	return "off"
}

// 「所有符號鍵打半形」（#282）時 Ctrl＋標點固定開啟（全形標點只剩這條路），標準注音的聲調選填暫停（半形的 ' 不能再當切字鍵）。
// 設定檔裡的值不動，換回其他標點寬度就照舊。
const (
	allSymbolsOnReason       = "所有符號鍵打半形時固定開啟"
	allSymbolsTonelessReason = "所有符號鍵打半形時關閉"
)

// EffectiveCtrlPunctuation 是引擎實際用的「Ctrl＋標點打全形」：所有符號鍵打半形時一律開啟（#282）。
func (s Settings) EffectiveCtrlPunctuation() bool {
	return s.CtrlPunctuation || s.symbolWidth() == "all"
}

func (s Settings) pinyinFamily() bool {
	return s.KeyboardLayout == LayoutPinyin || s.KeyboardLayout == LayoutXiaohe
}

// 倚天的 ' 是 ㄘ，靠聲調明確分音（#467），跟拼音一樣不受「所有符號鍵打半形」影響。
func (s Settings) tonelessWithHalfwidth() bool {
	return s.KeyboardLayout == LayoutETen || s.pinyinFamily()
}

// EffectiveToneless 回報套用標點寬度後的聲調選填設定（#282）。
func (s Settings) EffectiveToneless() bool {
	return s.Toneless && (s.tonelessWithHalfwidth() || s.symbolWidth() != "all")
}

// disabledReason 回報某一項目前是否因其他設定而不起作用，以及給人讀的原因；空字串表示可用。
// 標準排列和倚天 41 鍵支援中英混打，其他排列保留已儲存的值。
func (s Settings) disabledReason(key string) string {
	return s.disabledReasonOn(runtime.GOOS, key)
}

func (s Settings) disabledReasonOn(goos, key string) string {
	if reason := s.styleConflictReason(key); reason != "" {
		return reason
	}
	switch key {
	case "mixed-input":
		switch s.KeyboardLayout {
		case LayoutHsu:
			return "許氏排列時關閉"
		case LayoutPinyin:
			return pinyinMixedReason // 字母都是拼音（#324）
		case LayoutXiaohe:
			return shuangpinMixedReason // 字母都是雙拼鍵
		}
		if s.EffectiveToneless() {
			return "不打聲調時關閉" // 聲調選填與混打二選一（#150）
		}
	case "ctrl-punctuation", "halfwidth-backslash", "halfwidth-underscore", "halfwidth-double-quote":
		if s.symbolWidth() == "all" {
			return allSymbolsOnReason
		}
	case "toneless":
		if s.symbolWidth() == "all" && !s.tonelessWithHalfwidth() {
			return allSymbolsTonelessReason
		}
		if s.KeyboardLayout == LayoutHsu { // 許氏一個鍵兼聲母、韻母與聲調。
			return "許氏排列時關閉"
		}
	case "space-selects":
		// 混打實際開著時，注音打完的空白一律是空白、↓ 選字（#78），這一項開或關都沒作用（#288）。
		// 混打本身停用（許氏、不打聲調、輸入習慣衝突）時引擎不混打，空白鍵選字照常。
		if s.MixedInput && s.disabledReasonOn(goos, "mixed-input") == "" {
			return mixedSpaceReason
		}
	case "start-mode":
		if s.startModeLocked(goos) {
			return startModeLockedReason
		}
	case "caps-lock-off-on-zhuyin":
		if goos == "darwin" && s.ToggleKey == ToggleNone {
			return shiftTapUnusedReason
		}
	case "shift-tap-ms":
		if s.ToggleKey == ToggleNone {
			return shiftTapUnusedReason
		}
	case "candidate-rows":
		// 候選窗的 Tab 設成「展開多排候選」時，展開的也照這個排數（#474）。
		if s.CandidateLayout != "grid" && s.ProfileRules().CandidateTab != "grid" {
			return candidateRowsReason
		}
	case "zhuyin-error-hint":
		// 聲調選填（#150）與中英混打（#78）有自己處理沒有字的注音的方式，這一項不作用（#300）。
		// 兩者本身停用（許氏、所有符號鍵打半形、輸入習慣衝突）時照常；聲調選填開著時混打也停用，原因寫聲調選填。
		if s.Toneless && s.disabledReasonOn(goos, "toneless") == "" && !s.pinyinFamily() {
			return "不打聲調時關閉" // 漢語拼音與小鶴雙拼不打聲調時照樣用它提示收不成音節的聲調（#324）
		}
		if s.MixedInput && s.disabledReasonOn(goos, "mixed-input") == "" {
			return zhuyinHintMixedReason
		}
	}
	return ""
}

// pinyinMixedReason：漢語拼音鍵盤（#324）的字母都是拼音，中英混打不作用；英文用 Shift 切換。
const pinyinMixedReason = "漢語拼音時關閉"

// shuangpinMixedReason：小鶴雙拼（#370）的字母都是拼音鍵，中英混打不作用；英文用 Shift 切換。
const shuangpinMixedReason = "小鶴雙拼時關閉"

// zhuyinHintMixedReason：中英混打開著時「打錯注音時提示」不作用（#300）。
const zhuyinHintMixedReason = "中英混打時關閉"

// mixedSpaceReason：中英混打開著時空白輸入空格、改按 ↓ 選字，空白鍵選字不起作用（#288）。
const mixedSpaceReason = "中英混打時關閉，按 ↓ 選字"

// startModeLockedReason：不用 Shift 切換時沒有鍵能從英文切回注音，所以固定從注音開始（#184）。
const startModeLockedReason = "不用 Shift 切換時固定從" + product.Mode + "開始"

// shiftTapUnusedReason：不用 Shift 切換時，單按 Shift 的時限沒有作用（#319）。
const shiftTapUnusedReason = "不用 Shift 切換時不作用"

// disabledBy 回報停用原因來自哪一項設定（Item.DisabledBy）：設定程式把各項分在不同頁面（#207），
// 原因那一項在別頁時，用它帶人過去改。新增停用原因時要一起加在這裡（TestDisabledItemsNameTheirCause）。
func disabledBy(reason string) string {
	if rule := styleConflictRule(reason); rule != "" {
		return rule // 輸入習慣的規則（#233）
	}
	switch reason {
	case "許氏排列時關閉", pinyinMixedReason, shuangpinMixedReason:
		return "keyboard-layout"
	case startModeLockedReason, shiftTapUnusedReason:
		return "toggle-key"
	case candidateRowsReason: // #474
		return "candidate-layout"
	case "不打聲調時關閉": // 中英混打（#150）
		return "toneless"
	case allSymbolsOnReason, allSymbolsTonelessReason: // #282
		return "shift-symbol-halfwidth"
	case mixedSpaceReason, zhuyinHintMixedReason: // #288、#300
		return "mixed-input"
	}
	return ""
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func specs() []spec { return specsOn(runtime.GOOS) }

// specsOn 是某個平台的設定項目：Caps Lock（#173）、切換中英的提示（#388）候選字大小（#396）與多排的排數（#474）只有部分平台有，說明也依平台不同。
func specsOn(goos string) []spec {
	out := []spec{
		{"selection", "選字方式", "決定候選字順序的方法。", Neural, []string{Neural, Statistical},
			func(s Settings) string { return s.Selection }},
		{"punctuation", "提交時補標點（Beta）", "送出時依句意自動補標點，可能漏補或補錯。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.Punctuation) }},
		{"document-context", "依前文選字", "參考你剛送出的文字來選字。", "on", []string{"on", "off"},
			func(s Settings) string { return onOff(s.DocumentContext) }},
		{"mixed-input", "中英混打（試用）", "不用切換，直接在注音中打英文；這時空白鍵輸入空白，選字改按 ↓。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.MixedInput) }},
		{"english-autocomplete", "英文模式自動補字", "英文模式打字時建議單字，按 Tab 補上；Enter 先送出單字，再按一次才換行。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.EnglishAutocomplete) }},
		{"toggle-key", "中英切換鍵", toggleKeyDescription, Default().ToggleKey, []string{ToggleRight, ToggleBoth, ToggleLeft, ToggleNone},
			func(s Settings) string { return s.ToggleKey }},
		{"start-mode", "開始時的中英模式", startModeDescription, StartZhuyin, []string{StartZhuyin, StartEnglish},
			func(s Settings) string { return s.StartMode }},
		{"mode-memory", "切換視窗後的中英模式", "換到別的程式或輸入框時，中英模式要不要跟著。", Default().ModeMemory, []string{ModeNative, ModeShared},
			func(s Settings) string { return s.ModeMemory }},
		{"esc-clear", "按 Esc 清除整段組字", "關閉時 Esc 只清除還沒打完的注音，已組好的字保留。", "on", []string{"on", "off"},
			func(s Settings) string { return onOff(s.EscClear) }},
		{"space-selects", "空白鍵選字", "關閉後，注音打完按空白會輸入空格，選字改按 ↓。", "on", []string{"on", "off"},
			func(s Settings) string { return onOff(s.SpaceSelects) }},
		{"candidate-cursor", "修改字詞的位置", "開候選窗時，修改游標前方還是後方的字詞。", Default().CandidateCursor, []string{"before", "after"}, func(s Settings) string { return s.CandidateCursor }},
		{"advance-after-select", "選字後游標移到下一個字", "選好字後游標跳到那個詞後面，可以接著改下一個字。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.AdvanceAfterSelect) }},
		{"chinese-completion", "顯示中文補全提示", "打「我現」時提示可補上「在」，關閉後仍能自動選字、按 ↓ 開啟候選窗。", "on", []string{"on", "off"},
			func(s Settings) string { return onOff(s.ChineseCompletion) }},
		{"auto-candidates", "組字時自動顯示候選", "按 Shift＋數字選字，按 Esc 收起後可打符號，數字鍵照常打聲調。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.AutoCandidates) }},
		{"right-accepts-rewrite", "→ 也接受改字建議", "句尾按 → 也接受會改字的建議（例如「在做 → 再做」），跟 Tab 一樣。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.RightAcceptsRewrite) }},
		{"candidate-layout", "選字排列", "候選字的排列方式。", "vertical", []string{"vertical", "grid", "horizontal"}, func(s Settings) string { return s.CandidateLayout }},
		{"output-simplified", "輸出簡體字", "送出時轉成簡體字；組字和候選仍顯示繁體。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.OutputSimplified) }},
		{"simplified-hotkey", "用快捷鍵切換簡體字", simplifiedHotkeyDescription(goos), "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.SimplifiedHotkey) }},
		{"emoji-shortcut", "Emoji 選單", product.Mode + "模式按 = 開 Emoji 選單，按 Tab 切換顏文字。", "equals", []string{"off", "equals"}, func(s Settings) string { return s.EmojiShortcut }},
		{"emoji-equals-first", "將 = 放在第一項", "關閉時第一項直接是表情；開或關都能連按兩下 = 打出等號。", "on", []string{"on", "off"}, func(s Settings) string { return onOff(s.EmojiEqualsFirst) }},
		{"keyboard-layout", "鍵盤排列", "注音鍵盤的排列方式。", LayoutStandard, []string{LayoutStandard, LayoutETen, LayoutHsu, LayoutPinyin, LayoutXiaohe},
			func(s Settings) string { return s.KeyboardLayout }},
		{"selection-keys", "選字鍵", "候選窗用哪些鍵依序選字；每頁不到 10 個時用前面幾個。", SelectDigits, []string{SelectDigits, SelectQwer, SelectHome, SelectUpper, SelectLower},
			func(s Settings) string { return s.SelectionKeys }},
		{"ctrl-punctuation", "Ctrl＋標點打全形", ctrlPunctuationDescription(goos), "on", []string{"on", "off"},
			func(s Settings) string { return onOff(s.CtrlPunctuation) }},
	}
	// Caps Lock 開著時直接打英文（#173）：只有 Windows、Linux。macOS 開 Caps Lock 一律切到英文大寫（#84），沒有這一項。
	if CapsLockEnglishSetting(goos) {
		out = append(out, spec{"caps-lock-english", "Caps Lock 開著時直接打英文",
			"Caps Lock 開著時暫時打英文，關掉回到" + product.Mode + "。",
			"off", []string{"on", "off"}, func(s Settings) string { return onOff(s.CapsLockEnglish) }})
	}
	out = append(out, spec{"caps-lock-off-on-zhuyin", "切回注音時關閉 Caps Lock", capsOffDescription(goos),
		"off", []string{"on", "off"}, func(s Settings) string { return onOff(s.CapsLockOffOnZhuyin) }})
	out = append(out, spec{"toneless", "不打聲調也能選字", tonelessDescription, "off", []string{"on", "off"},
		func(s Settings) string { return onOff(s.Toneless) }})
	// #258：放在已有項目之後，0c-update 列出的順序與舊版相同；設定程式另照頁面排在 Ctrl＋標點下面。
	// #282：擴成三選一，鍵名與 on／off 的意思不變，舊的命令與設定檔照舊。
	out = append(out, spec{"shift-symbol-halfwidth", "標點寬度", shiftSymbolHalfwidthDescription, "off", []string{"off", "on", "all"},
		func(s Settings) string { return s.symbolWidth() }})
	out = append(out,
		spec{"halfwidth-backslash", "反斜線鍵輸出 \\", "按反斜線鍵直接打半形反斜線。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.HalfwidthBackslash) }},
		spec{"halfwidth-underscore", "Shift＋- 輸出 _", "按 Shift＋減號鍵直接打半形底線。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.HalfwidthUnderscore) }},
		spec{"halfwidth-double-quote", "Shift＋' 輸出 \"", "按 Shift＋單引號鍵直接打半形雙引號。", "off", []string{"on", "off"},
			func(s Settings) string { return onOff(s.HalfwidthDoubleQuote) }})
	// #273：同上放在最後；設定程式排在「標點寬度」下面。
	// #365：擴成三選一（數字旁也補），鍵名與 on／off 的意思不變，舊的命令與設定檔照舊。
	out = append(out, spec{"cjk-latin-space", cjkSpaceLabel, cjkSpaceDescription, "off", []string{"off", "on", "all"},
		func(s Settings) string { return s.cjkSpace() }})
	// #300：同上放在最後；設定程式排在「不打聲調也能選字」上面。
	out = append(out, spec{"zhuyin-error-hint", "打錯注音時提示", zhuyinErrorHintDescription(goos), "on", []string{"on", "off"},
		func(s Settings) string { return onOff(s.ZhuyinErrorHint) }})
	// #319：同上放在最後；設定程式排在「中英切換鍵」下面。
	tapValues := make([]string, 0, len(ShiftTapChoices))
	for _, ms := range ShiftTapChoices {
		tapValues = append(tapValues, strconv.Itoa(ms))
	}
	out = append(out, spec{"shift-tap-ms", shiftTapLabel, shiftTapDescription, strconv.Itoa(DefaultShiftTapMS), tapValues,
		func(s Settings) string { return strconv.Itoa(s.ShiftTapMillis()) }})
	// #297：同上放在最後；設定程式排在「選字」頁的「打錯注音時提示」下面。
	out = append(out, spec{"personal-learning", "記住我選的字詞", personalLearningDescription, "on", []string{"on", "off"},
		func(s Settings) string { return onOff(s.PersonalLearning) }})
	// #388：只有 macOS（游標旁的「中」「英」是 macOS 外殼自己畫的）。同上放在最後；設定程式排在「中英切換」頁的輸入習慣規則之前。
	if ModeSwitchHintSetting(goos) {
		out = append(out, spec{"mode-switch-hint", "切換中英時在游標旁提示", modeSwitchHintDescription, "on", []string{"on", "off"},
			func(s Settings) string { return onOff(s.ModeSwitchHint) }})
	}
	// #396：只有 macOS、Windows（Linux 的候選窗由 Fcitx5／IBus 畫）。同上放在最後；設定程式排在「選字」頁的「選字排列」下面。
	if CandidateSizeSetting(goos) {
		out = append(out, spec{"candidate-size", "候選字大小", candidateSizeDescription, SizeStandard, CandidateSizes,
			func(s Settings) string { return s.CandidateSize }})
		if !product.Zigen { // #474：字根的行列、大易各有固定的格子與選字鍵
			out = append(out, spec{"candidate-rows", "多排的排數", candidateRowsDescription, RowsDefault, CandidateRowChoices,
				func(s Settings) string { return s.CandidateRows }})
		}
	}
	if product.Zigen {
		out = append(out, spec{"dayi-keys", "大易的 ' [ ] - \\ ` 鍵", "沒在打字時，單按這六個鍵打標點還是地址用字；符號選單按 = 再按 Shift＋Tab。", "punctuation", []string{"punctuation", "address"},
			func(s Settings) string {
				if s.DayiAddress {
					return "address"
				}
				return "punctuation"
			}})
		eraseValues := []string{"off"}
		for _, ms := range DoubleBackspaceChoices {
			eraseValues = append(eraseValues, strconv.Itoa(ms))
		}
		out = append(out, spec{"double-backspace", "連按兩次 Backspace 清除字根", doubleBackspaceDescription(goos), "off", eraseValues,
			func(s Settings) string { return s.doubleBackspace() }},
			spec{"guess-auto-commit", "打錯字根時自動送出猜測的字", "猜測列出後直接打下一個字就送出反白的字，碼打滿時不用先按空白；速成不適用。", "off", []string{"on", "off"},
				func(s Settings) string { return onOff(s.GuessAutoCommit) }})
	}
	for _, p := range fuzzy.Pairs() {
		out = append(out, spec{"fuzzy-" + p.ID(), "模糊音 " + p.Symbols(), "把近音的字也列進候選，原音排在前面。", DefaultFuzzy, []string{"off", "select", "auto"},
			func(s Settings) string { return s.FuzzyConfig().Mode(p).String() }})
	}
	for _, r := range ruleSpecs() {
		r := r
		out = append(out, spec{r.key, r.label, r.description, r.get(inputstyleDefaultRules()), r.values, func(s Settings) string { return r.get(s.ProfileRules()) }})
	}
	return out
}

// 各項的說明都只有一句（#362）：這個設定做什麼，加上開或關之前一定要知道的那一件事。例子、例外、跟其他設定的
// 關係與各平台差異寫在設定參考文件（官網 /guide/settings/，Item.HelpURL 連過去）；
// 多選一各選項的差別放 valueHints，設定程式只顯示選中那一個的。長度由 TestDescriptionsStayShort 把關。

// personalLearningDescription 是「記住我選的字詞」（#297）的說明。
const personalLearningDescription = "選過的字詞之後會排到前面；學習資料只存在這台電腦。"

// tonelessDescription 是「不打聲調也能選字」（#150）的說明：代價是選字比較容易錯。
const tonelessDescription = "聲調可打可不打，沒打的字依前後文決定；選字會比較容易錯。"

func capsOffDescription(goos string) string {
	switch goos {
	case "linux":
		return "限 X11，從英文切回注音時解除大寫鎖定，切換視窗時保留原狀。"
	case "darwin":
		return "用 Shift 從英文切回注音時解除大寫鎖定，需先設定中英切換鍵。"
	default:
		return "在靈犀從英文切回注音時解除大寫鎖定，切換視窗時保留原狀。"
	}
}

// modeSwitchHintDescription 是「切換中英時在游標旁提示」（#388）的說明。
const modeSwitchHintDescription = "單按 Shift 或開關 Caps Lock 時，在游標旁短暫顯示「中」或「英」。"

// candidateSizeDescription 是「候選字大小」（#396）的說明。
const candidateSizeDescription = "候選窗的字放大，選字鍵、附註和頁碼一起變大。"

// candidateRowsDescription 是「多排的排數」（#474）的說明。
const candidateRowsDescription = "一頁排幾排；四排以上時，選字鍵標在反白所在的兩排。"

// candidateRowsReason：候選不會排成多排時「多排的排數」沒有作用（#474）。
const candidateRowsReason = "選字排列不是多排時不作用"

// RowsDefault 是「多排的排數」（#474）的預設：照每頁候選數排，每排五個時是兩排。
const RowsDefault = "2"

// CandidateRowChoices 是「多排的排數」的選項。每兩排共用一組選字鍵，所以都是偶數。
var CandidateRowChoices = []string{RowsDefault, "4", "6"}

// 候選字大小（#396）的三級。級距參考小麥注音的字級選單（…16、18、24、32…）與舊版微軟新注音的「加大字體」「特大字體」：
// 標準是 0.2.16 以前寫死的 18 點，每級約大三分之一，特大到 32 點（macOS 內建注音的大字級，#396 回報者要的大小）。
const (
	SizeStandard   = "standard"
	SizeLarge      = "large"
	SizeExtraLarge = "extra-large"
)

// CandidateSizes 是「候選字大小」的選項，由小到大。
var CandidateSizes = []string{SizeStandard, SizeLarge, SizeExtraLarge}

// CandidateFontSize 是某一級的候選字字級：macOS 的點、Windows 96 DPI 時的像素（兩者在一倍的螢幕上都是一個邏輯像素）。
// 外殼以它對標準 18 的比例放大整個候選窗；不認得的值當成標準。
func CandidateFontSize(size string) int {
	switch size {
	case SizeLarge:
		return 24
	case SizeExtraLarge:
		return 32
	}
	return 18
}

// CandidateSizeSetting 回報這個平台有沒有「候選字大小」（#396）：macOS、Windows 有；Linux 的候選窗由 Fcitx5／IBus 畫，
// 字型在它們自己的設定（Fcitx5 的主題、IBus 的 ibus-setup），不列這一項，設定檔裡的值也不用。
func CandidateSizeSetting(goos string) bool { return goos == "darwin" || goos == "windows" }

// ModeSwitchHintSetting 回報這個平台有沒有「切換中英時在游標旁提示」（#388）：只有 macOS。Fcitx5 的提示由 Fcitx 的
// 「顯示輸入法資訊」決定，IBus、Windows 沒有游標旁的提示；這些平台不列這一項，設定檔裡的值也不用。
func ModeSwitchHintSetting(goos string) bool { return goos == "darwin" }

// CapsLockEnglishSetting 回報這個平台有沒有「Caps Lock 開著時直接打英文」（#173）：Windows、Linux 有；
// macOS 開 Caps Lock 一律切到英文大寫（#84、#67），沒有這一項，設定檔裡的值也不用。
func CapsLockEnglishSetting(goos string) bool { return goos != "darwin" }

// SimplifiedHotkeyLabel 是切換「輸出簡體字」的快捷鍵（#192），設定說明與 0c-update 的文字用它；四個外殼各自比對同一組鍵。
// 負責人在 Ctrl＋Shift＋F1～F12 裡選定 F11（#192）：兩個相鄰修飾鍵；撞到的只有冷門功能（Word 解除功能變數鎖定、
// JetBrains 的書籤清單、Konsole 切換分割），瀏覽器、VS Code、Windows、GNOME 都沒有用。Mac 一樣用 ⌃⇧F11：
// 單按 F11 是顯示桌面，加了 ⌃⇧ 就不是；F 鍵預設是媒體鍵的鍵盤要加按 fn。
func SimplifiedHotkeyLabel(goos string) string {
	if goos == "darwin" {
		return "⌃⇧F11"
	}
	return "Ctrl＋Shift＋F11"
}

// simplifiedHotkeyDescription：快捷鍵是哪一個、開啟後這個鍵不再交給應用程式（#192）。
func simplifiedHotkeyDescription(goos string) string {
	app := "應用程式"
	if goos == "darwin" {
		app = " App"
	}
	return "按 " + SimplifiedHotkeyLabel(goos) + " 切換簡體／繁體；開啟後這個鍵不再交給" + app + "。"
}

// 「中英切換鍵」（#117）。各平台不用 Shift 時怎麼切換寫在 valueHints；時限可調（#319），這裡不寫秒數。
const toggleKeyDescription = "單按哪個 Shift 切換" + product.Mode + "和英文。"

// 「單按 Shift 的時限」（#319）的名稱與說明。
const (
	shiftTapLabel       = "單按 Shift 的時限"
	shiftTapDescription = "多快放開 Shift 才算單按；常切不過去就調長，常誤切就調短。"
)

// 「自動加空格」（#273、#365）；兩個選項各補哪裡在 valueHints，細節與限制在設定參考文件。
const (
	cjkSpaceLabel       = "自動加空格"
	cjkSpaceDescription = "送出時在中文與英文、數字之間補半形空格，只看同一次送出的字。"
)

// zhuyinErrorHintDescription 是「打錯注音時提示」（#300）的說明：Windows、macOS 發提示音，Linux 的 Fcitx5、IBus
// 沒有統一的提示音，改在組字區標示注音。
func zhuyinErrorHintDescription(goos string) string {
	hint := "發出提示音"
	if goos == "linux" {
		hint = "把注音標示出來"
	}
	return "注音拼不出字時不收聲調，留著讓你改，並" + hint + "。"
}

// 「標點寬度」（#258、#282）；三個選項各打什麼在 valueHints。
const shiftSymbolHalfwidthDescription = product.Mode + "模式的符號鍵打全形標點還是半形符號。"

// ctrlKeyLabel：說明裡的 Ctrl 鍵。Mac 是 Control 鍵，寫 ⌃。
func ctrlKeyLabel(goos string) string {
	if goos == "darwin" {
		return "⌃"
	}
	return "Ctrl＋"
}

// ctrlPunctuationDescription：舉兩個鍵，並說明會占用程式的快速鍵（#168）。Mac 的程式快速鍵多用 ⌘，寫不再交給 App。
func ctrlPunctuationDescription(goos string) string {
	ctrl := ctrlKeyLabel(goos)
	d := product.Mode + "模式按 " + ctrl + ", 打「，」、" + ctrl + ". 打「。」；"
	if goos == "darwin" {
		return d + "這幾個鍵不再交給 App。"
	}
	return d + "會占用程式的這幾個快速鍵。"
}

// startModeDescription：沒有記住的模式時從哪一個開始（#160）。什麼時候算「還沒切換過」依平台與
// 「切換視窗後的中英模式」而不同，寫在設定參考文件。
const startModeDescription = "還沒切換過中英時，從" + product.Mode + "還是英文開始。"

// HelpBase 是官網的設定說明頁（#362）；每一項的錨點就是設定的鍵名（0c/website#27），定了不能改。
const HelpBase = "https://0c.biggo.com/guide/settings/"

// HelpURL 是某一項在設定說明頁的網址。
func HelpURL(key string) string { return HelpBase + "#" + key }

// valueHints 是多選一各選項的一句提示（Item.ValueHints，#362）：設定程式在說明下面只顯示目前選中那個選項的，
// 沒有提示的選項不顯示。只寫選項名稱看不出來的事。
func (s Settings) valueHints(goos, key string) map[string]string {
	ctrl := ctrlKeyLabel(goos)
	switch key {
	case "keyboard-layout":
		return map[string]string{
			LayoutStandard: "大千式，最常見的注音鍵盤。",
			LayoutETen:     "= 是 ㄦ、' 是 ㄘ，頓號改按 \\，符號表按 = 開 Emoji。",
			LayoutHsu:      "只用字母鍵，聲調是 d f j s，一聲按空白；這時沒有中英混打。",
			LayoutPinyin:   "ni3hao3 是「你好」，1–4 是四聲、5 是輕聲，ü 打 v；這時沒有中英混打。",
			LayoutXiaohe:   "每兩鍵一個音節，nihc 是「你好」；這時沒有中英混打。",
		}
	case "dayi-keys":
		return map[string]string{
			"punctuation": "和新版大易一樣，例如單按 ' 打逗號。",
			"address":     "和鍵盤上印的一樣，例如單按 ' 打「號」。",
		}
	case "shift-symbol-halfwidth":
		if product.Zigen { // 標點的分配同漢語拼音鍵盤（zc_root_options），碼表的字根鍵除外
			return map[string]string{
				"on":  "Shift＋, 打 <、Shift＋. 打 >、Shift＋' 打雙引號。",
				"all": "字根以外的符號鍵都打鍵盤上印的字，" + ctrl + "標點固定開啟。",
			}
		}
		on := "Shift＋, 打半形逗號、Shift＋9 打 (；要全形改按 " + ctrl + "符號，或在符號上按 ↓。"
		if s.pinyinFamily() {
			on = "Shift＋, 打 <、Shift＋. 打 >、Shift＋' 打雙引號。"
		}
		all := "符號鍵都打鍵盤上印的字；這時 " + ctrl + "標點固定開啟，不能不打聲調選字。"
		if s.tonelessWithHalfwidth() {
			all = "符號鍵都打鍵盤上印的字，" + ctrl + "標點固定開啟，仍可不打聲調選字。"
		}
		return map[string]string{"on": on, "all": all}
	case "cjk-latin-space": // #365
		return map[string]string{
			"on":  "「用Python寫」送出「用 Python 寫」，數字旁不補。",
			"all": "「第2版」送出「第 2 版」；沒在組字時打的數字不補。",
		}
	case "selection":
		return map[string]string{Neural: "依前文重新排序候選，需要載入模型。", Statistical: "只看詞頻和你的個人詞庫，不載入模型。"}
	case "toggle-key":
		none := "改用系統切換輸入法的快捷鍵打英文。"
		switch goos {
		case "windows":
			none = "改按 Ctrl＋空白鍵，或點工作列的「中／英」切換。"
		case "darwin":
			none = "用系統的輸入來源切換中英，這是 Mac 的預設。"
		}
		return map[string]string{ToggleNone: none}
	case "candidate-cursor":
		return map[string]string{"before": "橫排文字時是游標左邊的字詞。", "after": "橫排文字時是游標右邊的字詞；游標在句尾時改前方的詞。"}
	case "candidate-layout":
		return map[string]string{"grid": "每排五個；選字鍵分在鍵盤幾排時每排四個。"}
	case "selection-keys":
		letters := "數字鍵仍然可以照位置選字。"
		return map[string]string{SelectQwer: letters, SelectHome: letters, SelectUpper: letters, SelectLower: letters}
	case "style-shift-space":
		return map[string]string{"fullwidth": "英文、數字和空白也一起切成全形。", "space": "打出半形空白，不選字。", "single": "開候選窗，只列單一個字。"}
	case "style-tab":
		return map[string]string{"0c": "補上提示的字詞。", "cycle": "直接換成下一個候選字詞，Shift＋Tab 換回上一個。", "segment": "換一種斷詞方式。"}
	case "style-up":
		return map[string]string{"cycle": "不開候選窗，直接換成下一個候選字詞。"}
	case "style-punctuation":
		if product.Zigen { // 大易的 ` 直接送出標點或地址
			return map[string]string{
				"cangjie":   "倉頡、速成按 Shift＋' 打半形 \"，Shift＋, . 打《》；其他同靈犀。",
				"0c":        "Shift＋' 打分號，Shift＋, . 打逗號和句號。",
				"microsoft": "先按 ` 再按符號鍵打全形標點，大易除外；只參考常用規則，不是完整重現。",
				"standard":  "參考小麥的標點規則，不是完整重現。",
				"chewing":   "參考新酷音的標點規則，不是完整重現。",
			}
		}
		return map[string]string{
			"microsoft": "先按 ` 再按符號鍵打全形標點；只參考常用規則，不是完整重現。",
			"standard":  "參考小麥注音的標點規則，不是完整重現。",
			"chewing":   "參考新酷音的標點規則，不是完整重現。",
		}
	case "style-shift-letter":
		return map[string]string{"inline": "打出大寫字母，留在組字裡。", "commit": "先送出正在打的字，再打大寫字母。", "lower": "打出小寫字母；要大寫請切到英文模式。"}
	case "style-shift-delete":
		return map[string]string{"tone": "只刪掉聲調，注音留著重打。"}
	case "style-candidate-navigation":
		return map[string]string{"horizontal": "左右選字、上下翻頁，不管候選窗是直排還是橫排。"}
	}
	if strings.HasPrefix(key, "fuzzy-") {
		return map[string]string{"select": "只在候選裡多列近音字，不會自動改字。", "auto": "實驗功能：前後文明顯是近音時，直接幫你改字。"}
	}
	return nil
}

// modeNativeLabel：native 照平台原本的做法，意思依平台而不同；macOS／Linux 回到開始時的模式（#160）。
func modeNativeLabel(goos string, english bool) string {
	if goos == "windows" {
		return "每個程式各自記住"
	}
	if english {
		return "每次回到英文"
	}
	return "每次回到" + product.Mode
}

// retiredKeys 是已拿掉的設定檔欄位：讀檔時忽略，存檔時不寫回。
var retiredKeys = []string{"preview_0_2"}

// PreviewRetiredKey 是 0.2.0 開發期間的內部開關（#128）。0.2.0 起功能正式開放：set preview-0-2 on 仍然成功
// 但不改任何東西（保留舊版呼叫相容性），off 回 CodeInvalidValue，說明已不能關閉。
const PreviewRetiredKey = "preview-0-2"

// PreviewRetiredNote 是 set preview-0-2 on 時給人讀的提示。
const PreviewRetiredNote = "preview-0-2 已不需要設定：0.2.0 的我的詞彙、加詞按鍵、我的片語與本機 API 已正式開放"

// hiddenSpecs 是可以用 Set 修改、但不列進 Items 與 Keys 的項目；設定程式看不到。
func hiddenSpecs() []spec {
	return []spec{
		// 舊鍵：0.1.0-dev.63 以前的設定程式與腳本用它；改成 toggle-key。
		{"left-shift", "左 Shift 切換中英", "舊設定，改用 toggle-key", onOff(Default().TogglesLeft()), []string{"on", "off"},
			func(s Settings) string { return onOff(s.TogglesLeft()) }},
		{PreviewRetiredKey, "0.2.0 預覽", "已正式開放，不再需要設定", "on", []string{"on"},
			func(Settings) string { return "on" }},
	}
}

func lookup(key string) (spec, bool) {
	for _, sp := range append(specs(), hiddenSpecs()...) {
		if sp.key == key {
			return sp, true
		}
	}
	return spec{}, false
}

// Keys 列出可用 Set 修改的項目與允許值，供命令列說明使用。
func Keys() map[string]string {
	keys := map[string]string{}
	for _, sp := range offeredSpecs(runtime.GOOS) {
		keys[sp.key] = strings.Join(sp.values, "|")
	}
	return keys
}

// Item 描述一個可修改的設定及其目前的值，是 settings --json 契約的一項。
type Item struct {
	Locked       bool     `json:"locked"`
	LockedReason string   `json:"locked_reason,omitempty"`
	Key          string   `json:"key"`
	Type         string   `json:"type"` // 目前都是 choice：從 Values 擇一
	Values       []string `json:"values"`
	Default      string   `json:"default"`
	Value        string   `json:"value"` // 設定檔中的值（讀不懂的值顯示為預設值）
	Label        string   `json:"label"`
	Description  string   `json:"description"`
	// Disabled：這一項目前因其他設定而不起作用（例如許氏排列時的中英混打），介面顯示為不能改，
	// 旁邊顯示 DisabledReason。Value 仍是設定檔中的值，條件解除後照舊生效。舊版介面忽略這兩個欄位。
	Disabled       bool   `json:"disabled,omitempty"`
	DisabledReason string `json:"disabled_reason,omitempty"`
	// DisabledBy：造成停用的那一項的 key（例如許氏時的中英混打是 keyboard-layout）；舊版介面忽略。
	DisabledBy string `json:"disabled_by,omitempty"`
	// Effective：停用期間實際使用、與 Value 不同的值（不用 Shift 時的開始模式固定為注音，#184）；
	// 介面照它顯示選項，0c-update 拿它跟引擎載入的值比較。沒有時就是 Value。舊版介面忽略。
	Effective string `json:"effective,omitempty"`
	// ValueLabels 是選項的顯示名稱（例如 native 在 Windows 是「每個程式各自記住」）；舊版介面忽略，照自己的對照表。
	ValueLabels map[string]string `json:"value_labels,omitempty"`
	// ValueHints 是各選項的一句提示（#362，{值: 提示}）：介面在說明下面只顯示目前選中那個值的，沒有提示的值不顯示。
	// 沒有任何提示的項目不帶這個欄位；舊版介面忽略。
	ValueHints map[string]string `json:"value_hints,omitempty"`
	// HelpURL 是這一項在官網設定說明頁的網址（#362，HelpBase 加 # 與鍵名）；介面在說明後面放「說明」連結，
	// 用系統瀏覽器開。舊版介面忽略。
	HelpURL string `json:"help_url,omitempty"`
	// Keywords 是搜尋用的關鍵字（#363）：使用者會打、但名稱、說明與選項裡沒有的詞（「簡中」「熱鍵」「捲舌」）。
	// 設定程式的搜尋連同名稱、說明、選項名稱與提示一起比對；不顯示在設定頁上。沒有的項目不帶這個欄位；舊版介面忽略。
	Keywords []string `json:"keywords,omitempty"`
}

// Items 依固定順序列出所有可修改的設定。
func (s Settings) Items() []Item { return s.itemsOn(runtime.GOOS) }

// itemsOn 是某個平台的 Items（測試看別的平台用）。
func (s Settings) itemsOn(goos string) []Item {
	list := offeredSpecs(goos)
	out := make([]Item, 0, len(list))
	for _, sp := range list {
		reason := s.disabledReasonOn(goos, sp.key)
		value, effective := sp.value(s), ""
		if sp.key == "start-mode" && reason != "" && value != StartZhuyin {
			effective = StartZhuyin
		}
		// #282、#145：Ctrl＋標點和個別符號鍵固定開啟，標準注音暫停聲調選填。設定程式把停用的開關畫成關閉，固定開啟的要帶 effective 才畫成開，
		// 設定檔本來就是 on 時也要帶。
		if reason == allSymbolsOnReason {
			effective = "on"
		}
		if reason == allSymbolsTonelessReason {
			effective = "off"
		}
		// 倚天單按 = 是 ㄦ，沿用相同偏好，只改入口與操作說明（#467）。
		if !product.Zigen && s.KeyboardLayout == LayoutETen {
			switch sp.key {
			case "emoji-shortcut":
				sp.description = "按反引號（`）開符號表，再按 = 開 Emoji 選單，Tab 切換顏文字。"
			case "emoji-equals-first":
				sp.description = "關閉時第一項直接是表情，在符號表連按兩下 = 仍可打出等號。"
			}
		}
		out = append(out, Item{Key: sp.key, Type: "choice", Values: sp.values, Default: sp.def, Value: value, Label: sp.label, Description: sp.description,
			Disabled: reason != "", DisabledReason: reason, DisabledBy: disabledBy(reason), Effective: effective, ValueLabels: s.valueLabels(sp.key),
			ValueHints: s.valueHints(goos, sp.key), HelpURL: itemHelp(sp.key), Keywords: keywords(sp.key)})
	}
	for i := range out {
		if sp, ok := lookupRule(out[i].Key); ok {
			out[i].ValueLabels = sp.labels
		}
		if out[i].Key == "candidate-layout" {
			out[i].ValueLabels = map[string]string{"vertical": "直排", "grid": "多排", "horizontal": "橫排"}
		}
		if product.Zigen {
			s.zigenValues(&out[i])
		}
		if s.profileLocked(out[i].Key) {
			out[i].Locked = true
			out[i].LockedReason = "此項由選用的輸入習慣固定；請先複製成自訂"
		}
	}
	return out
}

// Value 回傳某個設定目前的值（命令列的寫法）。
func (s Settings) Value(key string) (string, bool) {
	sp, ok := lookup(key)
	if !ok {
		return "", false
	}
	return sp.value(s), true
}

// Set 依命令列的鍵與值修改設定；錯誤為 *SetError。明確設定某個欄位會丟掉先前為它保留的原文。
func (s *Settings) Set(key, value string) error {
	if !offered(key) {
		return unknownKey(key)
	}
	return s.assign(key, value)
}

// assign 是 Set 去掉「這個產品有沒有這一項」的檢查：輸入習慣的快照兩套輸入法格式相同，字根版也要讀寫得了全部的欄位。
func (s *Settings) assign(key, value string) error {
	next := *s
	if err := next.set(key, value); err != nil {
		return err
	}
	if err := next.validateProfileCombination(); err != nil {
		return err
	}
	*s = next
	return nil
}

func unknownKey(key string) error {
	names := make([]string, 0, len(specs()))
	for _, sp := range offeredSpecs(runtime.GOOS) {
		names = append(names, sp.key)
	}
	sort.Strings(names)
	return &SetError{Code: CodeUnknownKey, Key: key, Msg: fmt.Sprintf("未知的設定 %q；可用：%s", key, strings.Join(names, "、"))}
}

func (s *Settings) set(key, value string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	if s.profileLocked(key) {
		return &SetError{Code: "locked_by_profile", Key: key, Msg: "此項由選用的輸入習慣固定；請先複製成自訂"}
	}
	sp, ok := lookup(key)
	if !ok {
		return unknownKey(key)
	}
	valid := false
	for _, v := range sp.values {
		valid = valid || v == value
	}
	if !valid && key == PreviewRetiredKey {
		return &SetError{Code: CodeInvalidValue, Key: key, Msg: "0.2.0 的我的詞彙、加詞按鍵、我的片語與本機 API 已正式開放，preview-0-2 不能再關閉；" +
			"不想讓 AI 助手連線，在設定程式關閉「讓 AI 幫你加詞」或執行 " + product.ID + "-update api disable（預設就是關閉）"}
	}
	if !valid {
		return &SetError{Code: CodeInvalidValue, Key: key, Msg: fmt.Sprintf("%s 只接受 %s", key, strings.Join(sp.values, " 或 "))}
	}
	if rule, ok := lookupRule(key); ok {
		return s.setRule(rule, value)
	}
	switch key {
	case "selection":
		s.Selection = value
		s.forget("selection")
	case "punctuation":
		s.Punctuation = value == "on"
		s.forget("punctuation")
	case "document-context":
		s.DocumentContext = value == "on"
		s.forget("document_context")
	case "english-autocomplete":
		s.EnglishAutocomplete = value == "on"
		s.forget("english_autocomplete")
	case "left-shift": // 舊鍵：左 Shift 開關，右 Shift 維持原狀
		right := s.TogglesRight()
		switch {
		case value == "on" && right:
			s.setToggleKey(ToggleBoth)
		case value == "on":
			s.setToggleKey(ToggleLeft)
		case right:
			s.setToggleKey(ToggleRight)
		default:
			s.setToggleKey(ToggleNone)
		}
		s.forget("left_shift")
		s.forget("toggle_key")
	case "toggle-key":
		s.setToggleKey(value)
		s.forget("toggle_key")
		s.forget("left_shift")
	case "shift-tap-ms":
		s.ShiftTapMS, _ = strconv.Atoi(value) // 已核對過是選單裡的值
		s.forget("shift_tap_ms")
	case "mode-memory":
		s.ModeMemory = value
		s.forget("mode_memory")
	case "start-mode":
		s.StartMode = value
		s.forget("start_mode")
	case "esc-clear":
		s.EscClear = value == "on"
		s.forget("esc_clear")
	case "space-selects":
		s.SpaceSelects = value == "on"
		s.forget("space_selects")
	case "advance-after-select":
		s.AdvanceAfterSelect = value == "on"
		s.forget("advance_after_select")
	case "chinese-completion":
		s.ChineseCompletion = value == "on"
		s.forget("chinese_completion")
	case "auto-candidates":
		s.AutoCandidates = value == "on"
		s.forget("auto_candidates")
	case "right-accepts-rewrite":
		s.RightAcceptsRewrite = value == "on"
		s.forget("right_accepts_rewrite")
	case "output-simplified":
		s.OutputSimplified = value == "on"
		s.forget("output_simplified")
	case "simplified-hotkey":
		s.SimplifiedHotkey = value == "on"
		s.forget("simplified_hotkey")
	case "ctrl-punctuation":
		s.CtrlPunctuation = value == "on"
		s.forget("ctrl_punctuation")
	case "shift-symbol-halfwidth":
		// off：全形標點；on：Shift＋符號打半形（#258）；all：所有符號鍵打半形（#282）。
		s.ShiftSymbolHalfwidth = value != "off"
		s.AllSymbolsHalfwidth = value == "all"
		s.forget("shift_symbol_halfwidth")
		s.forget("all_symbols_halfwidth")
	case "halfwidth-backslash":
		s.HalfwidthBackslash = value == "on"
		s.forget("halfwidth_backslash")
	case "halfwidth-underscore":
		s.HalfwidthUnderscore = value == "on"
		s.forget("halfwidth_underscore")
	case "halfwidth-double-quote":
		s.HalfwidthDoubleQuote = value == "on"
		s.forget("halfwidth_double_quote")
	case "dayi-keys":
		s.DayiAddress = value == "address"
		s.forget("dayi_address")
	case "double-backspace":
		s.DoubleBackspaceMS, _ = strconv.Atoi(value) // off 是 0，其他已核對過是選單裡的值
		s.forget("double_backspace_ms")
	case "guess-auto-commit":
		s.GuessAutoCommit = value == "on"
		s.forget("guess_auto_commit")
	case "cjk-latin-space":
		// off：不補；on：中英文之間（#273）；all：中英文與數字之間（#365）。
		s.CJKLatinSpace = value != "off"
		s.CJKDigitSpace = value == "all"
		s.forget("cjk_latin_space")
		s.forget("cjk_digit_space")
	case "zhuyin-error-hint":
		s.ZhuyinErrorHint = value == "on"
		s.forget("zhuyin_error_hint")
	case "personal-learning":
		s.PersonalLearning = value == "on"
		s.forget("personal_learning")
	case "caps-lock-english":
		s.CapsLockEnglish = value == "on"
		s.forget("caps_lock_english")
	case "caps-lock-off-on-zhuyin":
		s.CapsLockOffOnZhuyin = value == "on"
		s.forget("caps_lock_off_on_zhuyin")
	case "mode-switch-hint":
		s.ModeSwitchHint = value == "on"
		s.forget("mode_switch_hint")
	case "toneless":
		s.Toneless = value == "on"
		s.forget("toneless")
	case "mixed-input":
		s.MixedInput = value == "on"
		s.forget("mixed_input")
	case "candidate-cursor":
		s.CandidateCursor = value
		s.forget("candidate_cursor")
	case "candidate-layout":
		s.CandidateLayout = value
		s.forget("candidate_layout")
	case "candidate-size":
		s.CandidateSize = value
		s.forget("candidate_size")
	case "candidate-rows":
		s.CandidateRows = value
		s.forget("candidate_rows")
	case "emoji-shortcut":
		s.EmojiShortcut = value
		s.forget("emoji_shortcut")
	case "emoji-equals-first":
		s.EmojiEqualsFirst = value == "on"
		s.forget("emoji_equals_first")
	case "keyboard-layout":
		next := *s
		next.KeyboardLayout = value
		if available, reason := next.profileAvailability(s.ActiveProfile()); !available {
			return profileError(reason)
		}
		s.KeyboardLayout = value
		s.forget("keyboard_layout")
	case "selection-keys":
		s.SelectionKeys = value
		s.forget("selection_keys")
	case PreviewRetiredKey: // 已正式開放：不改任何東西
		return nil
	default:
		p, _ := fuzzy.ParsePair(strings.TrimPrefix(key, "fuzzy-"))
		if value == DefaultFuzzy {
			value = "" // 回到預設：不在設定檔留下欄位；off 要明確寫入
		}
		s.Fuzzy.set(p, value)
	}
	s.syncProfile()
	return nil
}
