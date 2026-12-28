package zigen

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/tables"
)

// Dir 是資料包裡放字根詞庫的子目錄。它有自己的清單，主字典的 manifest.json 不變，神經模型不必重新配對。
const Dir = "zigen"

// Files 是隨資料包安裝的字根資料。
var Files = []string{"quick.bin", "cangjie.bin", "array.bin"}

// DayiSHA256 是可下載的大易四碼與符號表編成 dayi.bin 後的 SHA-256。
// 更新工具和引擎都依資料包的這個值驗證個人目錄中的檔案。
const DayiSHA256 = "fb28d3eb4d4c0d88490c7e2bf4c826e27b377c55194696ec69116e08801abf2c"

const maxCode = 5 // 倉頡一個字最多的碼數

// Manifest 是子包的清單。DayiDownload 只在大易可另行下載時寫入。
type Manifest struct {
	DayiDownload string                      `json:"dayi_download_sha256,omitempty"`
	Format       int                         `json:"format"`
	Dictionary   string                      `json:"dictionary_sha256"` // 編譯時用的主字典 lexicon.bin，換字典要重編
	Sources      []englishpack.Source        `json:"sources"`
	Files        map[string]englishpack.File `json:"files"`
}

// sourceTable 是 source.json 的一項。License 是附進 NOTICE.txt 的聲明檔。
type sourceTable struct {
	Source  englishpack.Source `json:"source"`
	Files   map[string]string  `json:"files"` // 檔名 → SHA-256
	License string             `json:"license"`
}

// readSources 讀 data/zigen，核對每個檔案的雜湊。
func readSources(dir string) ([]sourceTable, map[string][]byte, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "source.json"))
	if err != nil {
		return nil, nil, err
	}
	var list []sourceTable
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, nil, fmt.Errorf("source.json：%w", err)
	}
	required := []string{"cangjie3.tsv", "cangjie5.tsv", "array30.tsv"}
	files := map[string][]byte{}
	for _, t := range list {
		for name, sum := range t.Files {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return nil, nil, err
			}
			if englishpack.Sum(b) != sum {
				return nil, nil, fmt.Errorf("%s 與 source.json 的雜湊不符", name)
			}
			files[name] = b
		}
	}
	for _, name := range required {
		if files[name] == nil {
			return nil, nil, fmt.Errorf("source.json 沒有列出 %s", name)
		}
	}
	return list, files, nil
}

// ReadTable 讀碼表：每行是碼、Tab、這個碼的所有字，依碼排序。回傳每個字的碼，短的在前。
func ReadTable(raw []byte) (map[rune][]string, error) {
	codes := map[rune][]string{}
	last := ""
	s := bufio.NewScanner(bytes.NewReader(raw))
	for n := 1; s.Scan(); n++ {
		line := s.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		code, chars, _ := strings.Cut(line, "\t")
		if code <= last || len(code) > maxCode || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz") != "" || chars == "" {
			return nil, fmt.Errorf("碼表第 %d 行格式不符或沒有依碼排序：%q", n, line)
		}
		last = code
		for _, r := range chars {
			if !slices.Contains(codes[r], code) {
				codes[r] = append(codes[r], code)
			}
		}
	}
	if len(codes) == 0 {
		return nil, fmt.Errorf("碼表沒有內容")
	}
	return byLength(codes), s.Err()
}

func byLength(codes map[rune][]string) map[rune][]string {
	for _, list := range codes {
		slices.SortStableFunc(list, func(a, b string) int { return len(a) - len(b) })
	}
	return codes
}

// QuickCodes 由倉頡碼產生速成碼：取第一碼與最後一碼，一碼的字不變。z 開頭的是符號，不收。
func QuickCodes(codes map[rune][]string) map[rune][]string {
	out := map[rune][]string{}
	for r, list := range codes {
		for _, c := range list {
			if c[0] == 'z' {
				continue
			}
			if len(c) > 2 {
				c = c[:1] + c[len(c)-1:]
			}
			if !slices.Contains(out[r], c) {
				out[r] = append(out[r], c)
			}
		}
	}
	for _, list := range out {
		slices.Sort(list)
	}
	return byLength(out)
}

// Compile 用主字典的詞庫（lexicon.bin 的內容）與詞機率編出子包，寫到 out。source 是 data/zigen。
func Compile(source, out string, dictionary []byte, uni func(string) float64) (*Manifest, error) {
	// 引擎優先讀內附檔，不能讓前次建置的檔案混進來。
	if _, err := os.Lstat(filepath.Join(out, "dayi.bin")); !os.IsNotExist(err) {
		return nil, fmt.Errorf("請使用不含 dayi.bin 的輸出目錄：%s", out)
	}
	sources, files, err := readSources(source)
	if err != nil {
		return nil, err
	}
	codes, err := ReadTable(files["cangjie3.tsv"])
	if err != nil {
		return nil, err
	}
	fifth, err := ReadTable(files["cangjie5.tsv"])
	if err != nil {
		return nil, err
	}
	lex, err := lexicon.Decode(dictionary)
	if err != nil {
		return nil, err
	}
	var words []lexicon.Entry
	lex.All(func(e lexicon.Entry) { words = append(words, e) })
	quick, err := lexicon.Build(Entries(words, QuickCodes(codes)))
	if err != nil {
		return nil, err
	}
	cangjie, err := lexicon.Build(Chars(words, codes, fifth, uni))
	if err != nil {
		return nil, err
	}
	packed := map[string][]byte{"quick.bin": quick.Encode(), "cangjie.bin": cangjie.Encode()}
	array, err := Array(files["array30.tsv"])
	if err != nil {
		return nil, err
	}
	if packed["array.bin"], err = array.Encode(); err != nil {
		return nil, err
	}
	m := &Manifest{Format: 1, Dictionary: englishpack.Sum(dictionary), DayiDownload: DayiSHA256}
	notice := "靈犀字根的碼表使用下列來源。\n"
	for _, t := range sources {
		s := t.Source
		m.Sources = append(m.Sources, s)
		notice += fmt.Sprintf("\n== %s ==\n授權：%s\n版本：%s\n網址：%s\n姓名標示：%s\n\n%s\n",
			s.Name, s.License, s.Version, s.URL, s.Attribution, strings.TrimSpace(string(files[t.License])))
	}
	packed["NOTICE.txt"] = []byte(notice)
	return m, m.write(out, packed)
}

// Write 把詞庫寫成只有 files 的子包，供測試與玩具資料使用。
func Write(out string, lexicons map[string]*lexicon.Compact, builtin ...*tables.Builtin) error {
	files := map[string][]byte{}
	for name, lex := range lexicons {
		files[name] = lex.Encode()
	}
	for _, t := range builtin {
		b, err := t.Encode()
		if err != nil {
			return err
		}
		files[t.Kind+".bin"] = b
	}
	return (&Manifest{Format: 1}).write(out, files)
}

func (m *Manifest) write(out string, files map[string][]byte) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	m.Files = map[string]englishpack.File{}
	for name, b := range files {
		m.Files[name] = englishpack.File{SHA256: englishpack.Sum(b), Size: int64(len(b))}
		if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "manifest.json"), append(raw, '\n'), 0o644)
}
