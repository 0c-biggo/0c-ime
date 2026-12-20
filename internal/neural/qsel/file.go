package qsel

import (
	"os"
	"path/filepath"
)

// ConvertFile 轉 model.onnx，原子地寫出 out（先寫同目錄的暫存檔再改名），檔案權限 0644。
func ConvertFile(model, out string) (Info, error) { return ConvertFileCompact(model, out, nil) }

// ConvertFileCompact 在 compact 為 nil 時依模型種類決定，true 指定 v3，false 指定 v2。
func ConvertFileCompact(model, out string, compact *bool) (Info, error) {
	b, done, err := readModel(model)
	if err != nil {
		return Info{}, err
	}
	defer done()
	f, err := os.CreateTemp(filepath.Dir(out), ".qsel-*")
	if err != nil {
		return Info{}, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	info, err := convert(b, f, compact)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, out)
	}
	return info, err
}
