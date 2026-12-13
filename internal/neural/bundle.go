package neural

import (
	"os"
	"path/filepath"
	"runtime"
)

// 模型與 worker 的來源，health 的 selection_source／punctuation_source／neural_worker 回報這些值。
const (
	SourceBundled = "bundled" // 安裝包內附（官網安裝包；發行版另外裝的模型套件也放在這裡）
	SourceUser    = "user"    // 個人目錄（#180 下載後在本機配對）
	SourceSystem  = "system"  // 與 0c-server 同目錄（系統安裝的 libexec）
)

// WorkerName 是原生推論 worker 的執行檔名（platforms/neural/qsel 的 worker.c）。
func WorkerName() string {
	if runtime.GOOS == "windows" {
		return "0c-neural.exe"
	}
	return "0c-neural"
}

// Options 是找神經推論兩樣東西（worker 執行檔、模型）的位置。
//
//	<data>/../neural/0c-neural           worker（官網安裝包）；沒有時找 ExecutableDir（系統安裝放在 libexec，與 0c-server 同目錄）
//	<data>/../neural/select|punct/       安裝包內建的模型，與該字典配對出貨
//	<UserDir>/models/<字典 manifest SHA-256>/select|punct/   個人目錄的模型（#180）
//
// 模型依「安裝包內建 → 個人目錄」的順序取第一個；都沒有時由統計引擎選字。個人目錄以字典 manifest 的
// 雜湊分開：worker 啟動時本來就核對這個雜湊（DictionarySHA256），換了字典的舊配對不會被找到。
type Options struct {
	DataDir string
	// UserDir 是個人資料目錄（~/.local/share/zuin）；空字串或 DictionarySHA256 為空時不找個人目錄。
	UserDir          string
	DictionarySHA256 string
	// ExecutableDir 是 0c-server 所在的目錄；安裝包的 neural/ 裡沒有 worker 時在這裡找。空字串不找。
	ExecutableDir string
}

// Bundled 是找到的 worker 與模型。HasSelect／HasPunct 表示有模型可以啟動 worker。
//
// Worker 是要執行的 worker，WorkerSource 是它的來源；找不到時 Worker 仍是預設位置（<data>/../neural/0c-neural）、
// WorkerSource 為空。這時照樣啟動：執行檔不存在是 runtime_missing，每 10 分鐘重試，補裝後不必重啟引擎。
type Bundled struct {
	Worker, SelectPackage, PunctPackage     string
	WorkerSource, SelectSource, PunctSource string // 空字串：沒有找到
	HasSelect, HasPunct                     bool
}

// RuntimeMissing 回報找到模型、worker 執行檔卻不在（安裝不完整）。
func (b Bundled) RuntimeMissing(punct bool) bool {
	if b.WorkerSource != "" {
		return false
	}
	if punct {
		return b.PunctSource != ""
	}
	return b.SelectSource != ""
}

// FindBundled 只找安裝包內附的 worker 與模型（官網安裝包的布局）。
func FindBundled(dataDir string) Bundled { return Find(Options{DataDir: dataDir}) }

// Find 分開找 worker 與模型；見 Options。模型目錄要有 manifest.json。
func Find(o Options) Bundled {
	dir := filepath.Join(filepath.Dir(filepath.Clean(o.DataDir)), "neural")
	var b Bundled
	b.Worker = filepath.Join(dir, WorkerName())
	if regular(b.Worker) {
		b.WorkerSource = SourceBundled
	} else if o.ExecutableDir != "" {
		if w := filepath.Join(o.ExecutableDir, WorkerName()); regular(w) {
			b.Worker, b.WorkerSource = w, SourceSystem
		}
	}
	var user string
	if o.UserDir != "" && len(o.DictionarySHA256) == 64 {
		user = filepath.Join(o.UserDir, "models", o.DictionarySHA256)
	}
	find := func(name string) (string, string) {
		if bundled := filepath.Join(dir, name); regular(filepath.Join(bundled, "manifest.json")) {
			return bundled, SourceBundled
		}
		if user != "" {
			if p := filepath.Join(user, name); regular(filepath.Join(p, "manifest.json")) {
				return p, SourceUser
			}
		}
		return filepath.Join(dir, name), ""
	}
	b.SelectPackage, b.SelectSource = find("select")
	b.PunctPackage, b.PunctSource = find("punct")
	b.HasSelect, b.HasPunct = b.SelectSource != "", b.PunctSource != ""
	return b
}

func regular(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// MaxThreads 是 worker 接受的 threads 上限，與 worker.c 的檢查一致。
const MaxThreads = 8

// DefaultThreads 用滿 CPU 到上限為止：推論只在按鍵與提交時短暫執行，閒置時不占用。
func DefaultThreads() int {
	return max(1, min(MaxThreads, runtime.NumCPU()))
}
