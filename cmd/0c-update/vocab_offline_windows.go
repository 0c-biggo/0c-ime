package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 與常駐服務一樣，優先使用核心更新指標，否則讀取完整安裝的收據。
func offlineEngine(base string) (string, string) {
	if exe, data, ok := enginedir.Resolve(base); ok {
		return exe, data
	}
	data := installedDataDir(base)
	if data == "" {
		return "", ""
	}
	return filepath.Join(filepath.Dir(data), enginedir.Executable()), data
}

func installedDataDir(base string) string {
	b, err := os.ReadFile(filepath.Join(base, "install-receipt.json"))
	var r struct {
		Directory string `json:"directory"`
	}
	if err != nil || json.Unmarshal(b, &r) != nil || !strings.HasPrefix(r.Directory, "versions/") || !update.SafeName(r.Directory) {
		return ""
	}
	return filepath.Join(base, filepath.FromSlash(r.Directory), "data")
}
