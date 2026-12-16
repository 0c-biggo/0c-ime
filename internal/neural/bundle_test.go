package neural

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
)

// 布局：root/data（字典）、root/neural（worker、內附模型）、root/libexec（系統安裝的 0c-server 與 worker）、home（個人目錄）。
type findLayout struct{ root, data, neural, libexec, user string }

func newFindLayout(t *testing.T) findLayout {
	t.Helper()
	root := t.TempDir()
	l := findLayout{root: root, data: filepath.Join(root, "data"), neural: filepath.Join(root, "neural"),
		libexec: filepath.Join(root, "libexec"), user: filepath.Join(root, "home")}
	os.MkdirAll(l.data, 0o755)
	return l
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
}

const testDictionary = "91620d9640525e694afe417bd03e500a666441f72b59bc92c1913c83c17a3b9b"

func (l findLayout) find() bundle.Bundled {
	return bundle.Find(bundle.Options{DataDir: l.data, UserDir: l.user, DictionarySHA256: testDictionary, ExecutableDir: l.libexec})
}

// 官網安裝包：worker、模型都在 <data>/../neural；結果與 bundle.FindBundled 相同，不看個人目錄。
func TestFindBundledLayout(t *testing.T) {
	l := newFindLayout(t)
	for _, p := range []string{bundle.WorkerName(), "select/manifest.json", "punct/manifest.json"} {
		touch(t, filepath.Join(l.neural, p))
	}
	touch(t, filepath.Join(l.libexec, bundle.WorkerName()))
	touch(t, filepath.Join(l.user, "models", testDictionary, "select", "manifest.json"))
	for _, b := range []bundle.Bundled{l.find(), bundle.FindBundled(l.data)} {
		if !b.HasSelect || !b.HasPunct || b.Worker != filepath.Join(l.neural, bundle.WorkerName()) || b.WorkerSource != bundle.SourceBundled ||
			b.SelectSource != bundle.SourceBundled || b.PunctSource != bundle.SourceBundled ||
			b.SelectPackage != filepath.Join(l.neural, "select") || b.PunctPackage != filepath.Join(l.neural, "punct") {
			t.Fatalf("bundled layout: %+v", b)
		}
	}
}

// 系統安裝（Debian）：worker 在 libexec（與 0c-server 同目錄）；模型放在個人目錄（#180），依字典雜湊分開。
func TestFindSystemWorkerAndUserModels(t *testing.T) {
	l := newFindLayout(t)
	touch(t, filepath.Join(l.libexec, bundle.WorkerName()))
	user := filepath.Join(l.user, "models", testDictionary)
	touch(t, filepath.Join(user, "select", "manifest.json"))
	b := l.find()
	if !b.HasSelect || b.Worker != filepath.Join(l.libexec, bundle.WorkerName()) || b.WorkerSource != bundle.SourceSystem || b.SelectSource != bundle.SourceUser ||
		b.SelectPackage != filepath.Join(user, "select") {
		t.Fatalf("system install with user model: %+v", b)
	}
	if b.HasPunct || b.PunctSource != "" || b.RuntimeMissing(true) {
		t.Fatalf("punct model is not installed: %+v", b)
	}
	// 只找安裝包內附時（官網安裝包的規則），個人目錄與 libexec 都不算。
	if fb := bundle.FindBundled(l.data); fb.HasSelect || fb.SelectSource != "" || fb.WorkerSource != "" {
		t.Fatalf("bundle.FindBundled must ignore user models: %+v", fb)
	}
	// 換了字典（雜湊不同）：舊配對不會被找到。
	other := bundle.Find(bundle.Options{DataDir: l.data, UserDir: l.user, DictionarySHA256: strings.Repeat("0", 64), ExecutableDir: l.libexec})
	if other.HasSelect || other.SelectSource != "" {
		t.Fatalf("model paired with another dictionary was used: %+v", other)
	}
	// 安裝包內建優先於個人目錄（發行版另外裝的模型套件）。
	touch(t, filepath.Join(l.neural, "select", "manifest.json"))
	if b := l.find(); b.SelectSource != bundle.SourceBundled || b.SelectPackage != filepath.Join(l.neural, "select") {
		t.Fatalf("bundled model must win over user model: %+v", b)
	}
}

// 有模型、worker 執行檔卻不在（安裝不完整）：照樣以預設路徑啟動，失敗是 runtime_missing，10 分鐘重試。
func TestFindRuntimeMissing(t *testing.T) {
	l := newFindLayout(t)
	touch(t, filepath.Join(l.user, "models", testDictionary, "select", "manifest.json"))
	b := l.find()
	if !b.HasSelect || b.WorkerSource != "" || b.Worker != filepath.Join(l.neural, bundle.WorkerName()) || !b.RuntimeMissing(false) || b.RuntimeMissing(true) {
		t.Fatalf("missing worker: %+v", b)
	}
	touch(t, filepath.Join(l.libexec, bundle.WorkerName()))
	if b := l.find(); b.WorkerSource != bundle.SourceSystem || b.RuntimeMissing(false) {
		t.Fatalf("installed worker: %+v", b)
	}
}
