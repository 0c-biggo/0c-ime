package datapack

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceFilesRequireCompilationForCompactTools(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "toy")
	p, err := Open(dir)
	if err != nil || p.Lex == nil || p.LM == nil || p.English == nil || p.DocumentContextWeight != nil {
		t.Fatalf("載入 TSV：%+v %v", p, err)
	}
	lex, sys, err := OpenCompact(dir)
	if err == nil || !strings.Contains(err.Error(), "0c-compile") || lex != nil || sys != nil {
		t.Fatalf("需要編譯後資料包的工具應收到明確錯誤：%v", err)
	}
}
