// Package zigentest 提供跨平台安裝測試共用的舊版碼表。
package zigentest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/zigen"
)

const DownloadManifest = `{"format":1,"dayi_download_sha256":"` + zigen.DayiSHA256 + `"}`

// OldDayi 只使用本機的舊版資料，測試不連線。
func OldDayi(t testing.TB) []byte {
	t.Helper()
	read := func(file string) []byte {
		b, err := os.ReadFile(filepath.Join("..", "..", "data", "zigen", file))
		if os.IsNotExist(err) && file == "dayi4.tsv" {
			t.Skip("這份原始碼不含舊版大易碼表")
		}
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	table, err := zigen.Dayi(read("dayi4.tsv"), read("dayi-symbols.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := table.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}
