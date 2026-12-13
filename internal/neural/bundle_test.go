package neural

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func (l findLayout) find() Bundled {
	return Find(Options{DataDir: l.data, UserDir: l.user, DictionarySHA256: testDictionary, ExecutableDir: l.libexec})
}

// 官網安裝包：worker、模型都在 <data>/../neural；結果與 FindBundled 相同，不看個人目錄。
func TestFindBundledLayout(t *testing.T) {
	l := newFindLayout(t)
	for _, p := range []string{WorkerName(), "select/manifest.json", "punct/manifest.json"} {
		touch(t, filepath.Join(l.neural, p))
	}
	touch(t, filepath.Join(l.libexec, WorkerName()))
	touch(t, filepath.Join(l.user, "models", testDictionary, "select", "manifest.json"))
	for _, b := range []Bundled{l.find(), FindBundled(l.data)} {
		if !b.HasSelect || !b.HasPunct || b.Worker != filepath.Join(l.neural, WorkerName()) || b.WorkerSource != SourceBundled ||
			b.SelectSource != SourceBundled || b.PunctSource != SourceBundled ||
			b.SelectPackage != filepath.Join(l.neural, "select") || b.PunctPackage != filepath.Join(l.neural, "punct") {
			t.Fatalf("bundled layout: %+v", b)
		}
	}
}

// 系統安裝（Debian）：worker 在 libexec（與 0c-server 同目錄）；模型放在個人目錄（#180），依字典雜湊分開。
func TestFindSystemWorkerAndUserModels(t *testing.T) {
	l := newFindLayout(t)
	touch(t, filepath.Join(l.libexec, WorkerName()))
	user := filepath.Join(l.user, "models", testDictionary)
	touch(t, filepath.Join(user, "select", "manifest.json"))
	b := l.find()
	if !b.HasSelect || b.Worker != filepath.Join(l.libexec, WorkerName()) || b.WorkerSource != SourceSystem || b.SelectSource != SourceUser ||
		b.SelectPackage != filepath.Join(user, "select") {
		t.Fatalf("system install with user model: %+v", b)
	}
	if b.HasPunct || b.PunctSource != "" || b.RuntimeMissing(true) {
		t.Fatalf("punct model is not installed: %+v", b)
	}
	// 只找安裝包內附時（官網安裝包的規則），個人目錄與 libexec 都不算。
	if fb := FindBundled(l.data); fb.HasSelect || fb.SelectSource != "" || fb.WorkerSource != "" {
		t.Fatalf("FindBundled must ignore user models: %+v", fb)
	}
	// 換了字典（雜湊不同）：舊配對不會被找到。
	other := Find(Options{DataDir: l.data, UserDir: l.user, DictionarySHA256: strings.Repeat("0", 64), ExecutableDir: l.libexec})
	if other.HasSelect || other.SelectSource != "" {
		t.Fatalf("model paired with another dictionary was used: %+v", other)
	}
	// 安裝包內建優先於個人目錄（發行版另外裝的模型套件）。
	touch(t, filepath.Join(l.neural, "select", "manifest.json"))
	if b := l.find(); b.SelectSource != SourceBundled || b.SelectPackage != filepath.Join(l.neural, "select") {
		t.Fatalf("bundled model must win over user model: %+v", b)
	}
}

// 有模型、worker 執行檔卻不在（安裝不完整）：照樣以預設路徑啟動，失敗是 runtime_missing，10 分鐘重試。
func TestFindRuntimeMissing(t *testing.T) {
	l := newFindLayout(t)
	touch(t, filepath.Join(l.user, "models", testDictionary, "select", "manifest.json"))
	b := l.find()
	if !b.HasSelect || b.WorkerSource != "" || b.Worker != filepath.Join(l.neural, WorkerName()) || !b.RuntimeMissing(false) || b.RuntimeMissing(true) {
		t.Fatalf("missing worker: %+v", b)
	}
	touch(t, filepath.Join(l.libexec, WorkerName()))
	if b := l.find(); b.WorkerSource != SourceSystem || b.RuntimeMissing(false) {
		t.Fatalf("installed worker: %+v", b)
	}
}

// 找不到 worker 是持續的狀態：回報 runtime_missing，十分鐘才重試一次。
func TestSupervisorRuntimeMissingStateAndSlowRetry(t *testing.T) {
	load := func(Config) (Manifest, error) { return Manifest{}, nil }
	var attempts atomic.Int32
	s, err := openSupervisedAsync(Config{}, load, func(c Config) (*Worker, error) {
		attempts.Add(1)
		return nil, &StartupError{Reason: ReasonRuntimeMissing, what: "neural worker"}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for deadline := time.Now().Add(5 * time.Second); s.State() != "runtime_missing"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("state %q", s.State())
		}
	}
	s.mu.Lock()
	s.Cooldown = 0
	s.mu.Unlock()
	for i := 0; i < 3; i++ {
		if _, err := s.Score(request()); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("score: %v", err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	s.mu.Lock()
	n := attempts.Load()
	s.lastFailure = time.Now().Add(-RuntimeMissingRetry) // 十分鐘後
	s.mu.Unlock()
	if n != 1 {
		t.Fatalf("retried %d times within cooldown", n-1)
	}
	s.Score(request())
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		s.mu.Lock()
		n, starting := attempts.Load(), s.starting
		s.mu.Unlock()
		if n == 2 && !starting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no retry after cooldown: attempts=%d", n)
		}
	}
}

func TestPunctRuntimeMissingState(t *testing.T) {
	dir := writePackage(t, kindPunct, nil)
	missing := filepath.Join(t.TempDir(), WorkerName())
	w, err := openPunct(PunctConfig{Package: dir, Threads: 1, Timeout: 100 * time.Millisecond}, func() *exec.Cmd {
		return exec.Command(missing)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for deadline := time.Now().Add(5 * time.Second); w.State() != "runtime_missing"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("state %q reason %q", w.State(), w.Reason())
		}
	}
	w.mu.Lock()
	w.stoppedAt = time.Now().Add(-10 * time.Second) // 一般的 3 秒冷卻已過
	w.mu.Unlock()
	if _, err := w.Punctuate(punctText); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("punctuate: %v", err)
	}
	if w.State() != "runtime_missing" {
		t.Fatalf("retried before RuntimeMissingRetry: %s", w.State())
	}
}

// 找不到 worker（runtime_missing）之後補裝好：下一次重試（10 分鐘後）就用上，不必重啟引擎。
func TestSupervisorPicksUpWorkerInstalledLater(t *testing.T) {
	cfg := selectConfig(t, nil)
	cfg.Worker = filepath.Join(t.TempDir(), WorkerName())
	m, err := loadManifest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	installed := false
	open := func(c Config) (*Worker, error) {
		cmd := exec.Command(c.Worker)
		if installed {
			cmd = nativeChild("success", m.header, 0)
		}
		return start(cmd, m, 200*time.Millisecond)
	}
	s, err := openSupervisedAsync(cfg, func(Config) (Manifest, error) { return m, nil }, open)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for deadline := time.Now().Add(5 * time.Second); s.State() != "runtime_missing"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("state %q reason %q", s.State(), s.Reason())
		}
	}
	s.mu.Lock()
	installed = true
	s.lastFailure = time.Now().Add(-RuntimeMissingRetry) // 十分鐘後
	s.mu.Unlock()
	s.Score(request())
	for deadline := time.Now().Add(5 * time.Second); s.State() != "ready"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("state %q", s.State())
		}
	}
}
