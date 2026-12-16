package main

import (
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/installs"
)

func offlineEngine(base string) (string, string) {
	return offlineEngineIn(installs.Default(), base)
}

// 官網版優先。解除安裝後即使留下舊的 engine.json，系統套件仍須用自己的引擎和字典。
func offlineEngineIn(l installs.Layout, base string) (string, string) {
	if in, ok := l.Personal(); ok {
		if exe, data, ok := enginedir.Resolve(base); ok {
			return exe, data
		}
		return in.Server, in.Data
	}
	if in, ok := l.System(); ok {
		return in.Server, in.Data
	}
	// 未安裝的開發環境仍可查看資料包狀態，不執行殘留的引擎。
	if _, data, ok := enginedir.Resolve(base); ok {
		return "", data
	}
	return "", filepath.Join(base, "data")
}
