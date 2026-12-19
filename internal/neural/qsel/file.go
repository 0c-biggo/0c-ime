package qsel

import (
	"os"
	"path/filepath"
)

// ConvertFile 轉 model.onnx，原子地寫出 out（先寫同目錄的暫存檔再改名），檔案權限 0644。
func ConvertFile(model, out string) (Info, error) { return ConvertFileCompact(model, out, false) }

// ConvertFileCompact 同 ConvertFile；compact 為真時轉成精簡檔（v3，見 compact.go）。
func ConvertFileCompact(model, out string, compact bool) (Info, error) {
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
	info, err := ConvertCompact(b, f, compact)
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
