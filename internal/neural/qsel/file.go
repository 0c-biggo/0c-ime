package qsel

import (
	"os"
	"path/filepath"
)

// DefaultCompact：轉檔預設產精簡檔（v3，見 compact.go）。要產原本的 fp32 檔（v2）：0c-qsel -fp32，或 ConvertFileCompact(…, false)。
// 讀端兩種檔都收。預設值只在這一處。
const DefaultCompact = true

// ConvertFile 轉 model.onnx，原子地寫出 out（先寫同目錄的暫存檔再改名），檔案權限 0644；格式依 DefaultCompact。
func ConvertFile(model, out string) (Info, error) { return ConvertFileCompact(model, out, DefaultCompact) }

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
