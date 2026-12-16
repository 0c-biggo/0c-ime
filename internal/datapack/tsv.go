package datapack

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
)

// CompileTSV 將測試用的 lexicon.tsv 與 lm.tsv 編成 C 引擎可直接讀取的格式 1。
// out 是呼叫端準備的獨立輸出目錄，不修改來源。
func CompileTSV(src, out string) error {
	lex, model, err := loadTSV(src)
	if err != nil {
		return err
	}
	var words []lexicon.Entry
	lex.All(func(e lexicon.Entry) { words = append(words, e) })
	dict, err := lexicon.Build(words)
	if err != nil {
		return err
	}
	compact, err := lm.BuildCompact(model.Entries())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0700); err != nil {
		return err
	}
	files := map[string]any{}
	for name, raw := range map[string][]byte{"lexicon.bin": dict.Encode(), "lm.bin": compact.Encode()} {
		files[name] = map[string]any{"sha256": fmt.Sprintf("%x", sha256.Sum256(raw)), "size": len(raw)}
		if err := os.WriteFile(filepath.Join(out, name), raw, 0600); err != nil {
			return err
		}
	}
	manifest, err := json.Marshal(map[string]any{"format": 1, "files": files})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "manifest.json"), manifest, 0600)
}
