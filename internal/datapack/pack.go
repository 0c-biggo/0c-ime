// Package datapack 負責驗證和讀取字典、語言模型及資料包參數，供編譯器和離線工具共用。
package datapack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
)

type Pack struct {
	Lex                   lexicon.Source
	LM                    lm.System
	English               *english.Dictionary
	EnglishPack           string
	DocumentContextWeight *float64
}

// OpenCompact 給需要依詞面查詢或走訪所有詞條的工具使用。
func OpenCompact(dir string) (*lexicon.Compact, lm.System, error) {
	pack, err := Open(dir)
	if err != nil {
		return nil, nil, err
	}
	lex, ok := pack.Lex.(*lexicon.Compact)
	if !ok {
		return nil, nil, fmt.Errorf("%s：需要 0c-compile 編譯的資料包", dir)
	}
	return lex, pack.LM, nil
}

// Open 載入資料目錄。有 manifest.json 時視為 0c-compile 產生的資料包（驗證雜湊）；
// 否則讀取來源格式的 lexicon.tsv 與 lm.tsv（玩具詞庫、測試）。
func Open(dir string) (*Pack, error) {
	pack, err := openChinese(dir)
	if err != nil {
		return nil, err
	}
	pack.English = english.Prototype()
	path := filepath.Join(dir, "english")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return pack, nil
	} else if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("英文資料包必須是一般目錄")
	}
	// Old full-package rollback removes optional English files individually and
	// can leave an empty directory. A partial pack still fails verification.
	if entries, err := os.ReadDir(path); err == nil && len(entries) == 0 {
		return pack, nil
	}
	d, m, err := englishpack.LoadWithTransform(path, unseal)
	if err != nil {
		return nil, fmt.Errorf("english：%w", err)
	}
	pack.English = d
	pack.EnglishPack = m.Sources[0].Version
	return pack, nil
}

func openChinese(dir string) (*Pack, error) {
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
		return openPack(dir)
	}
	lex, sys, err := loadTSV(dir)
	if err != nil {
		return nil, err
	}
	return &Pack{Lex: lex, LM: sys}, nil
}

func loadTSV(dir string) (*lexicon.Mem, *lm.Mem, error) {
	lf, err := os.Open(filepath.Join(dir, "lexicon.tsv"))
	if err != nil {
		return nil, nil, err
	}
	defer lf.Close()
	lex, err := lexicon.Load(lf)
	if err != nil {
		return nil, nil, fmt.Errorf("lexicon.tsv：%w", err)
	}
	mf, err := os.Open(filepath.Join(dir, "lm.tsv"))
	if err != nil {
		return nil, nil, err
	}
	defer mf.Close()
	sys, err := lm.Load(mf)
	if err != nil {
		return nil, nil, fmt.Errorf("lm.tsv：%w", err)
	}
	return lex, sys, nil
}

func openPack(dir string) (*Pack, error) {
	mb, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m struct {
		Format int `json:"format"`
		Files  map[string]struct {
			SHA256 string `json:"sha256"`
		} `json:"files"`
		Runtime *runtimeConfig `json:"runtime,omitempty"`
	}
	if err := json.Unmarshal(mb, &m); err != nil {
		return nil, fmt.Errorf("manifest.json：%w", err)
	}
	if m.Format != 1 && m.Format != 2 {
		return nil, fmt.Errorf("資料包格式 %d 不受支援", m.Format)
	}
	if (m.Format == 2) != (m.Runtime != nil) {
		return nil, fmt.Errorf("執行參數須使用格式 2；格式 1 維持原預設")
	}
	if err := m.Runtime.validate(); err != nil {
		return nil, fmt.Errorf("manifest runtime：%w", err)
	}
	read := func(name string) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if b, err = unseal(b); err != nil {
			return nil, fmt.Errorf("%s：%w", name, err)
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != m.Files[name].SHA256 {
			return nil, fmt.Errorf("%s 與 manifest 的雜湊不符", name)
		}
		return b, nil
	}
	lb, err := read("lexicon.bin")
	if err != nil {
		return nil, err
	}
	lex, err := lexicon.Decode(lb)
	if err != nil {
		return nil, fmt.Errorf("lexicon.bin：%w", err)
	}
	mbin, err := read("lm.bin")
	if err != nil {
		return nil, err
	}
	sys, err := lm.DecodeCompact(mbin)
	if err != nil {
		return nil, fmt.Errorf("lm.bin：%w", err)
	}
	pack := &Pack{Lex: lex, LM: sys}
	if m.Runtime != nil {
		pack.DocumentContextWeight = m.Runtime.DocumentContextWeight
	}
	return pack, nil
}

// runtimeConfig 只包含已校準且能明確版本化的執行參數。
// 舊資料包不含此欄位，維持原本預設；零是明確停用前文，不能當作缺省。
type runtimeConfig struct {
	Version               int      `json:"version"`
	DocumentContextWeight *float64 `json:"document_context_weight"`
}

func (c *runtimeConfig) validate() error {
	if c == nil {
		return nil
	}
	if c.Version != 1 || c.DocumentContextWeight == nil {
		return fmt.Errorf("不支援的版本或缺少前文權重")
	}
	w := *c.DocumentContextWeight
	if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 || w > 1 {
		return fmt.Errorf("前文權重須介於 0 與 1")
	}
	return nil
}
