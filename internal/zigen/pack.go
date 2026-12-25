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
)

// Dir 是資料包裡放字根詞庫的子目錄。它有自己的清單，主字典的 manifest.json 不變，神經模型不必重新配對。
const Dir = "zigen"

const maxCode = 5 // 倉頡一個字最多的碼數

// Manifest 是子包的清單。引擎只讀 files。
type Manifest struct {
	Format     int                         `json:"format"`
	Dictionary string                      `json:"dictionary_sha256"` // 編譯時用的主字典 lexicon.bin，換字典要重編
	Sources    []englishpack.Source        `json:"sources"`
	Files      map[string]englishpack.File `json:"files"`
}

type sourceFile struct {
	Source        englishpack.Source `json:"source"`
	TableSHA256   string             `json:"table_sha256"`
	LicenseSHA256 string             `json:"license_sha256"`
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
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(source, name)) }
	raw, err := read("source.json")
	if err != nil {
		return nil, err
	}
	var src sourceFile
	if err = json.Unmarshal(raw, &src); err != nil {
		return nil, fmt.Errorf("source.json：%w", err)
	}
	table, err := read("cangjie3.tsv")
	if err != nil {
		return nil, err
	}
	license, err := read("LICENSE.txt")
	if err != nil {
		return nil, err
	}
	if englishpack.Sum(table) != src.TableSHA256 || englishpack.Sum(license) != src.LicenseSHA256 {
		return nil, fmt.Errorf("碼表或 LICENSE.txt 與 source.json 的雜湊不符")
	}
	codes, err := ReadTable(table)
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
	cangjie, err := lexicon.Build(Chars(words, codes, uni))
	if err != nil {
		return nil, err
	}
	s := src.Source
	notice := fmt.Sprintf("靈犀字根的碼表使用下列來源。\n\n== %s ==\n授權：%s\n版本：%s\n網址：%s\n姓名標示：%s\n\n%s\n",
		s.Name, s.License, s.Version, s.URL, s.Attribution, strings.TrimSpace(string(license)))
	m := &Manifest{Format: 1, Dictionary: englishpack.Sum(dictionary), Sources: []englishpack.Source{s}}
	return m, m.write(out, map[string][]byte{"quick.bin": quick.Encode(), "cangjie.bin": cangjie.Encode(), "NOTICE.txt": []byte(notice)})
}

// Write 把詞庫寫成只有 files 的子包，供測試與玩具資料使用。
func Write(out string, lexicons map[string]*lexicon.Compact) error {
	files := map[string][]byte{}
	for name, lex := range lexicons {
		files[name] = lex.Encode()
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
