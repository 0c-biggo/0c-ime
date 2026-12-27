package zigen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/tables"
)

// DownloadsDayi 依實際資料包判斷。舊版內附碼表，不能從檔案缺失推斷要下載。
func DownloadsDayi(data string) bool {
	if data == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(data, Dir, "manifest.json"))
	var m Manifest
	if err != nil || json.Unmarshal(b, &m) != nil || m.Format != 1 || m.DayiDownload != DayiSHA256 {
		return false
	}
	_, bundled := m.Files["dayi.bin"]
	return !bundled
}

// PreserveDayi 在換掉舊安裝或切換引擎之前執行。只沿用與下載版完全相同的碼表，
// 不移動原檔（舊版回復仍要用），也不把個人目錄中的檔案列為安裝器管理的檔案。
// 無法保留時仍可在設定重新下載，不阻擋整個輸入法更新。
func PreserveDayi(base, previousData, newData string) {
	if err := preserveDayi(base, previousData, newData); err != nil {
		fmt.Fprintf(os.Stderr, "%v。若使用大易，請在靈犀字根設定重新下載碼表。\n", err)
	}
}

func preserveDayi(base, previousData, newData string) error {
	if !DownloadsDayi(newData) {
		return nil
	}
	if b, err := tables.ReadSource(tables.Path(base, "dayi")); err == nil && englishpack.Sum(b) == DayiSHA256 {
		return nil
	}
	// 核心更新與完整安裝可能指向不同的資料包。
	_, active, _ := enginedir.Resolve(base)
	for _, data := range []string{active, previousData} {
		if data == "" {
			continue
		}
		b, err := tables.ReadSource(filepath.Join(data, Dir, "dayi.bin"))
		if err != nil || englishpack.Sum(b) != DayiSHA256 {
			continue
		}
		// 安裝工具可能以提升的權限執行，不能跟著子目錄連結寫到別處。
		dir := filepath.Dir(tables.Path(base, "dayi"))
		if info, err := os.Lstat(dir); !os.IsNotExist(err) && (err != nil || !info.IsDir()) {
			return fmt.Errorf("無法保留大易碼表，請檢查目錄 %s", dir)
		}
		if err := tables.Save(base, "dayi", b); err != nil {
			return fmt.Errorf("無法保留大易碼表：%w", err)
		}
		return nil
	}
	return nil
}
