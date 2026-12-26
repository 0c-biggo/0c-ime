// Package tables 讀進使用者自己的碼表（.cin、liu-uni.tab），轉成引擎用的 tables/<kind>.bin（#463）。
// 檔案格式、限制與命令見 docs/zigen-tables.md。
package tables

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/binfmt"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/atomicfile"
	"github.com/0c-biggo/0c-ime/internal/robustio"
)

// 引擎種類（internal/product）。只有靈米收 liu-uni.tab。
const (
	KindLingmi = "lingmi"
	KindTable  = "table"
)

const (
	MaxSource  = 32 << 20 // 原始檔的位元組上限
	maxCode    = 10       // 碼長，引擎一次最多收這麼多鍵
	maxText    = 32       // 一項的字數；更長的項目略過
	maxEntries = 400_000

	defaultSelectionKeys = "1234567890"
	lingmiSelectionKeys  = "0123456789" // 嘸蝦米從 0 起算：空白送第一個字，1 是第二個字。不看碼表寫的

	magic   = "ZCTABLE\x00"
	version = 1
)

// 碼表的來源。
const (
	SourceFile      = "file"
	SourceURL       = "url"
	SourceInstalled = "installed"
)

// 碼表檔的狀態。
const (
	StateNone   = "none"
	StateReady  = "ready"
	StateBroken = "broken"
)

// Error 是直接給使用者看的說明；原因只供程式判斷，不顯示。
type Error struct {
	Message string
	Cause   error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Cause }

func errorf(format string, args ...any) error { return &Error{Message: fmt.Sprintf(format, args...)} }

// unreadable：內容不是認得的碼表。
func unreadable(kind string) error {
	if kind == KindLingmi {
		return errorf("讀不懂這個檔案，請選 .cin 或 liu-uni.tab。")
	}
	return errorf("讀不懂這個檔案，請選 .cin。")
}

// Table 是讀進來的碼表。同一個碼的各項照碼表的順序，沒有重複。
type Table struct {
	Title         string
	Names         map[string]string // 鍵（小寫）→ 字根名稱
	SelectionKeys string
	entries       []entry
}

type entry struct{ code, text string }

// meta 是 .bin 開頭的 JSON；引擎只讀 keys、names、selection_keys、longest。
type meta struct {
	Kind          string            `json:"kind"`
	Title         string            `json:"title"`
	Keys          string            `json:"keys"`
	Names         map[string]string `json:"names"`
	SelectionKeys string            `json:"selection_keys"`
	Longest       int               `json:"longest"`
	Codes         int               `json:"codes"`
	Entries       int               `json:"entries"`
	Chars         int               `json:"chars"`
	Source        string            `json:"source,omitempty"`
	File          string            `json:"file,omitempty"`
	ImportedAt    string            `json:"imported_at,omitempty"`
	Behavior
}

// Parse 讀進一份碼表；從內容判斷格式，不看副檔名。
func Parse(kind string, data []byte) (*Table, error) {
	for _, m := range []string{"PK\x03\x04", "7z\xbc\xaf\x27\x1c", "Rar!\x1a\x07", "\x1f\x8b"} {
		if bytes.HasPrefix(data, []byte(m)) {
			return nil, errorf("這是壓縮檔。請先解壓縮，再選裡面的碼表檔。")
		}
	}
	if kind != KindLingmi {
		return parseCIN(kind, data)
	}
	t := parseTab(data)
	if t == nil {
		var err error
		if t, err = parseCIN(kind, data); err != nil {
			return nil, err
		}
	}
	t.SelectionKeys = lingmiSelectionKeys
	return t, nil
}

// builder 收集各格式讀到的項目：去掉重複、略過太長的項目、擋下超過限制的碼表。
type builder struct {
	kind    string
	seen    map[entry]bool
	entries []entry
	bad     int // 讀不懂的行（或項目）數
	longest int // 最長的碼，包含超過上限的
}

func newBuilder(kind string) *builder { return &builder{kind: kind, seen: map[entry]bool{}} }

// add 收一項；碼或字不合格式時只記數。
func (b *builder) add(code, text string) {
	code, ok := foldCode(code)
	if !ok || !printable(text) {
		b.bad++
		return
	}
	if utf8.RuneCountInString(text) > maxText { // 碼表裡夾的說明或整段文章：只略過這一項，其他照常匯入
		return
	}
	b.longest = max(b.longest, len(code))
	e := entry{code, text}
	if b.seen[e] {
		return
	}
	b.seen[e] = true
	b.entries = append(b.entries, e)
}

// minEntries：比這還少就當成不是碼表（或只剩開頭一小段的檔案）。
const minEntries = 5

func (b *builder) finish() ([]entry, error) {
	switch n := len(b.entries); {
	case n < minEntries || b.bad > n:
		return nil, unreadable(b.kind)
	case b.longest > maxCode:
		return nil, errorf("這個碼表的碼最長 %d 鍵，目前最多 %d 鍵。", b.longest, maxCode)
	case n > maxEntries:
		return nil, errorf("這個碼表有 %d 項，目前最多 %d 項。", n, maxEntries)
	}
	return b.entries, nil
}

// foldCode 檢查碼只有可見的 ASCII，大寫折成小寫。
func foldCode(code string) (string, bool) {
	if code == "" {
		return "", false
	}
	for i := range len(code) {
		if code[i] <= ' ' || code[i] > '~' {
			return "", false
		}
	}
	return strings.ToLower(code), true
}

// printable：有內容、是正確的 UTF-8，而且沒有控制字元與轉碼失敗的字。
func printable(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == utf8.RuneError })
}

// keyList 檢查一串按鍵：看得見的 ASCII，大寫折成小寫後各出現一次。
func keyList(s string) (string, bool) {
	keys, ok := foldCode(s)
	for i := range len(keys) {
		ok = ok && strings.IndexByte(keys, keys[i]) == i
	}
	return keys, ok
}

// selectionKeys 是碼表指定的選字鍵；不能用時回預設的數字鍵。
func selectionKeys(s string) string {
	if keys, ok := keyList(s); ok && len(keys) <= 10 {
		return keys
	}
	return defaultSelectionKeys
}

// Encode 把碼表寫成引擎用的格式。file 只留檔名，不記路徑與網址。
func (t *Table) Encode(kind, source, file string, now time.Time) ([]byte, error) {
	m := meta{Kind: kind, Title: t.Title, Names: t.Names, SelectionKeys: t.SelectionKeys, Source: source, File: file, ImportedAt: now.Format(time.RFC3339)}
	if m.Title == "" {
		m.Title = strings.TrimSuffix(file, filepath.Ext(file))
	}
	return m.encode(t.entries)
}

// encode 由碼表的內容補上 keys、longest 等欄位。Names 只留用到的鍵。
func (m meta) encode(entries []entry) ([]byte, error) {
	var used [128]bool
	rank, chars := map[string]int{}, map[string]bool{}
	list := make([]lexicon.Entry, 0, len(entries))
	for _, e := range entries {
		rank[e.code]++
		if e.text == emptySlot && m.quick(e.code) {
			continue
		}
		reading := make([]zhuyin.Syllable, len(e.code))
		for k := range reading {
			used[e.code[k]] = used[e.code[k]] || m.root(e.code, k)
			reading[k] = zhuyin.Syllable(e.code[k : k+1])
		}
		list = append(list, lexicon.Entry{Surface: e.text, Reading: reading, PRW: 1 / float64(rank[e.code])})
		m.Longest = max(m.Longest, len(e.code))
		if utf8.RuneCountInString(e.text) == 1 {
			chars[e.text] = true
		}
	}
	m.Entries, m.Codes, m.Chars = len(list), len(rank), len(chars)
	names := m.Names
	m.Names = map[string]string{}
	for c, ok := range used {
		if ok {
			key := string(rune(c))
			m.Keys += key
			if name := names[key]; name != "" {
				m.Names[key] = name
			}
		}
	}
	lex, err := lexicon.Build(list)
	if err != nil {
		return nil, err
	}
	var head bytes.Buffer
	enc := json.NewEncoder(&head)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	w := binfmt.NewWriter(magic, version)
	w.Bytes8(bytes.TrimSuffix(head.Bytes(), []byte("\n")))
	w.Bytes8(lex.Encode())
	return w.Finish(), nil
}

// decode 讀回碼表檔，檢查的項目同引擎（internal/nativeipc/table.c）。
func decode(kind string, b []byte) (meta, error) {
	var m meta
	r := binfmt.NewReader(b, magic, version)
	head, body := r.View(1), r.View(1)
	if err := r.Done(); err != nil {
		return m, err
	}
	if err := json.Unmarshal(head, &m); err != nil {
		return m, err
	}
	lex, err := lexicon.Map(body, nil)
	if err != nil {
		return m, err
	}
	if keys, ok := keyList(m.Keys); m.Kind != kind || !ok || keys != m.Keys || m.Longest < 1 || m.Longest > maxCode || m.Longest != lex.LongestWord() || selectionKeys(m.SelectionKeys) != m.SelectionKeys {
		return m, errors.New("內容不合規格")
	}
	return m, nil
}

// Path 是一種輸入法的碼表檔；base 是使用者資料目錄。
func Path(base, kind string) string { return filepath.Join(base, "tables", kind+".bin") }

// Status 是一種輸入法目前的碼表。
type Status struct {
	Kind       string `json:"kind"`
	State      string `json:"state"`
	Title      string `json:"title,omitempty"`
	File       string `json:"file,omitempty"`
	Chars      int    `json:"chars,omitempty"`
	Source     string `json:"source,omitempty"`
	ImportedAt string `json:"imported_at,omitempty"`
	Detail     string `json:"detail,omitempty"` // broken 的原因
}

// Read 讀回碼表的狀態，並檢查整份內容：引擎讀不懂的這裡也要說讀不懂。
func Read(base, kind string) Status {
	s := Status{Kind: kind, State: StateBroken}
	b, err := os.ReadFile(Path(base, kind))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		s.State = StateNone
		return s
	case errors.Is(err, fs.ErrPermission):
		s.Detail = "沒有權限讀取碼表檔。"
		return s
	case err != nil:
		s.Detail = "讀不到碼表檔。"
		return s
	}
	m, err := decode(kind, b)
	if err != nil {
		s.Detail = "碼表檔已經損壞，請重新匯入。"
		return s
	}
	return Status{Kind: kind, State: StateReady, Title: m.Title, File: m.File, Chars: m.Chars, Source: m.Source, ImportedAt: m.ImportedAt}
}

// Save 寫入碼表檔；失敗時原有的碼表不動。Windows 上引擎可能正在讀，改名會重試（robustio）。
func Save(base, kind string, data []byte) error {
	path := Path(base, kind)
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = atomicfile.Write(path, data)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, syscall.ENOSPC), runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(112)): // ERROR_DISK_FULL
		return &Error{"磁碟空間不足，碼表沒有匯入。", err}
	}
	return &Error{"寫不進碼表檔，碼表沒有匯入。檔案可能正被使用，或這個資料夾不能寫入。", err}
}

// Delete 刪掉碼表檔；本來就沒有時不報錯。
func Delete(base, kind string) error {
	err := robustio.Retry(func() error { return os.Remove(Path(base, kind)) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &Error{"刪不掉碼表檔，請稍後再試。", err}
	}
	return nil
}

// tooLarge：檔案與下載共用。
func tooLarge() error {
	return errorf("這個檔案超過 %d MB，不像是碼表檔。", MaxSource>>20)
}

// ReadSource 讀使用者選的檔案。
func ReadSource(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err == nil {
		switch {
		case info.IsDir():
			return nil, errorf("這是資料夾，請選裡面的碼表檔。")
		case !info.Mode().IsRegular():
			return nil, errorf("這不是一般的檔案，請選碼表檔。")
		case info.Size() > MaxSource:
			return nil, tooLarge()
		}
		var b []byte
		if b, err = os.ReadFile(path); err == nil {
			if len(b) > MaxSource {
				return nil, tooLarge()
			}
			return b, nil
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, &Error{"找不到這個檔案。", err}
	case errors.Is(err, fs.ErrPermission):
		return nil, &Error{"沒有權限讀取這個檔案。", err}
	}
	return nil, &Error{"讀不到這個檔案。", err}
}
