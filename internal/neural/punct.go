package neural

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/0c-biggo/0c-ime/core/punct"
)

// PunctSchema 是提交時補標點模型套件的契約。
const PunctSchema = "zuin-punct-runtime-v1"

// PunctConfig：Worker 是 0c-neural 執行檔；Timeout 是單次提交可等待的上限；逾時照原文提交並停掉 worker。
type PunctConfig struct {
	Worker, Package string
	Threads         int
	Timeout         time.Duration
}

// punctManifest 是補標點套件宣告的規則。
type punctManifest struct {
	Schema    string            `json:"schema"`
	Labels    []string          `json:"labels"`
	Threshold float64           `json:"threshold"`
	Window    int               `json:"window"`
	Stride    int               `json:"stride"`
	Input     string            `json:"input"`
	Files     map[string]string `json:"files"`

	chars  map[rune]int64
	header qselHeader
}

// PunctWorker 是有界的補標點評分器。worker 的啟動一律在背景進行，
// 啟動完成前與失效後的提交照原文送出；失效後冷卻 3 秒再重啟，每小時至多 30 次。
type PunctWorker struct {
	mu        sync.Mutex
	cfg       PunctConfig
	manifest  punctManifest
	proc      *nativeProc // nil：尚未就緒或已失效
	starting  bool
	closed    bool
	stats     Stats
	restarts  []time.Time
	stoppedAt time.Time
	reason    string // 最近一次啟動失敗的原因代碼；成功啟動後清空
	command   func() *exec.Cmd
	Log       func(string, ...any)
}

func OpenPunct(c PunctConfig) (*PunctWorker, error) {
	return openPunct(c, func() *exec.Cmd {
		return nativeCommand(c.Worker, filepath.Join(c.Package, ModelFile), c.Threads, 0)
	})
}

// openPunct 同步核對套件，worker 在背景啟動；引擎不必等 worker 載入模型才開始服務。
func openPunct(c PunctConfig, command func() *exec.Cmd) (*PunctWorker, error) {
	if c.Timeout <= 0 || c.Timeout > 500*time.Millisecond {
		return nil, errors.New("punct timeout must be in (0,500ms]")
	}
	if c.Threads < 1 || c.Threads > MaxThreads {
		return nil, errors.New("invalid punct threads")
	}
	b, err := os.ReadFile(filepath.Join(c.Package, "manifest.json"))
	if err != nil {
		return nil, err
	}
	m := punctManifest{Input: "echo"} // 沒有 input 欄位的舊套件是回聲輸入
	if err = json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	// 原生推論只跑雙向 encoder（[BOS][任務] 原文，窗口最多 128 字）。
	if m.Schema != PunctSchema || !slices.Equal(m.Labels, PunctLabels) || m.Input != "bidirectional" ||
		!(m.Threshold > 0 && m.Threshold < 1) || m.Window < 8 || m.Window > 128 || m.Stride <= 0 || m.Stride > m.Window ||
		len(m.Files["model.onnx"]) != 64 {
		return nil, errors.New("punct manifest contract mismatch")
	}
	vocab, err := os.ReadFile(filepath.Join(c.Package, "vocab.json"))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(vocab); hex.EncodeToString(sum[:]) != m.Files["vocab.json"] {
		return nil, errors.New("punct package hash mismatch")
	}
	v, err := parseVocab(vocab)
	if err != nil {
		return nil, err
	}
	m.chars = v.chars
	if m.header, err = checkQsel(filepath.Join(c.Package, ModelFile), kindPunct, m.Files["model.onnx"]); err != nil {
		return nil, err
	}
	w := &PunctWorker{cfg: c, manifest: m, command: command}
	w.mu.Lock()
	w.startLocked(false)
	w.mu.Unlock()
	return w, nil
}

// startLocked 需持有 w.mu：在背景啟動 worker，完成後才接手請求。
func (w *PunctWorker) startLocked(restart bool) {
	if w.starting || w.closed {
		return
	}
	w.starting = true
	go func() {
		p, err := launchNative(w.command(), "punct worker", w.manifest.header)
		if err == nil && p.classes != len(PunctLabels) {
			p.kill()
			err = errors.New("punct worker: model classes do not match the labels")
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.starting = false
		if err != nil {
			w.stoppedAt = time.Now()
			w.reason = startupReason(err)
			if w.Log != nil {
				w.Log("補標點 worker 啟動失敗，照原文提交：%v", err)
			}
			return
		}
		if w.closed {
			p.kill()
			return
		}
		w.proc = p
		w.reason = ""
		if restart && w.Log != nil {
			w.Log("補標點 worker 已重啟（一小時內第 %d 次）", len(w.restarts))
		}
	}()
}

// stopLocked 需持有 w.mu：停掉目前的 worker，冷卻後才可重啟。
func (w *PunctWorker) stopLocked() {
	if w.proc != nil {
		w.proc.kill()
		w.proc = nil
	}
	w.stoppedAt = time.Now()
}

// reviveLocked 需持有 w.mu：冷卻與每小時上限內在背景重啟；本次請求一律照原文提交。
func (w *PunctWorker) reviveLocked() {
	now := time.Now()
	if w.starting || now.Sub(w.stoppedAt) < retryCooldown(w.reason, 3*time.Second) {
		return
	}
	kept := w.restarts[:0]
	for _, t := range w.restarts {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	w.restarts = kept
	if len(w.restarts) >= 30 {
		return
	}
	w.restarts = append(w.restarts, now)
	w.startLocked(true)
}

func (w *PunctWorker) Punctuate(raw string) ([]punct.Edit, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stats.Calls++
	if w.proc == nil {
		w.reviveLocked()
		w.stats.Unavailable++
		return nil, ErrUnavailable
	}
	started := time.Now()
	defer func() { w.stats.TotalUS += time.Since(started).Microseconds() }()
	text := []rune(raw)
	if len(text) == 0 || len(text) > punctMaxText {
		w.stats.Errors++
		return nil, errPunctText
	}
	allowed := eligibleBoundaries(text)
	if !slices.Contains(allowed[:len(text)-1], true) {
		w.stats.Scored++
		return nil, nil
	}
	probs, err := w.probabilities(text, started.Add(w.cfg.Timeout))
	if err != nil {
		if errors.Is(err, ErrTimeout) {
			w.stats.Timeouts++
		} else {
			w.stats.Errors++
		}
		if w.proc.dead {
			w.stopLocked()
		}
		return nil, err
	}
	w.stats.Scored++
	return punctEdits(text, allowed, probs, w.manifest.Threshold), nil
}

// probabilities 需持有 w.mu：逐窗送給 worker，每個位置取離窗口邊緣最遠那一窗的機率；全部窗口共用 deadline。
func (w *PunctWorker) probabilities(text []rune, deadline time.Time) ([][]float32, error) {
	n, W := len(text), w.manifest.Window
	C := len(PunctLabels)
	out, best := make([][]float32, n), slices.Repeat([]int{-1}, n)
	for _, s := range punctWindows(n, W, w.manifest.Stride) {
		end := min(s+W, n)
		ids := make([]byte, 4+8*(end-s+2))
		binary.LittleEndian.PutUint32(ids, uint32(end-s+2))
		binary.LittleEndian.PutUint64(ids[4:], tokenBOS)
		binary.LittleEndian.PutUint64(ids[12:], tokenTask)
		for i, r := range text[s:end] {
			id, ok := w.manifest.chars[r]
			if !ok {
				id = tokenUNK
			}
			binary.LittleEndian.PutUint64(ids[20+8*i:], uint64(id))
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, ErrTimeout // 前一窗已經回來，worker 沒有在算的請求
		}
		b, err := w.proc.call(opPunct, ids, left)
		if err != nil {
			return nil, err
		}
		L := end - s + 2
		if len(b) != 8+4*L*C || int(binary.LittleEndian.Uint32(b)) != L || int(binary.LittleEndian.Uint32(b[4:])) != C {
			w.proc.kill()
			return nil, errors.New("punct worker protocol error")
		}
		m := end - s
		for j := range m {
			margin := 0
			if n > W {
				margin = min(j, m-1-j)
			}
			if margin > best[s+j] {
				row := make([]float32, C)
				for k := range row {
					v := math.Float32frombits(binary.LittleEndian.Uint32(b[8+4*((j+2)*C+k):]))
					if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
						w.proc.kill()
						return nil, errors.New("punct worker returned a non-finite probability")
					}
					row[k] = v
				}
				best[s+j], out[s+j] = margin, row
			}
		}
	}
	return out, nil
}

func (w *PunctWorker) Stats() Stats { w.mu.Lock(); defer w.mu.Unlock(); return w.stats }

// SetLog 設定紀錄函式；背景啟動可能同時讀取，須經由鎖設定。
func (w *PunctWorker) SetLog(f func(string, ...any)) { w.mu.Lock(); w.Log = f; w.mu.Unlock() }

// State 回報當下模型可用性；不把已建立但尚未就緒的 worker 視為啟用。
func (w *PunctWorker) State() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return "closed"
	}
	if w.proc != nil {
		select {
		case <-w.proc.done:
			return "fallback"
		default:
			return "ready"
		}
	}
	if w.starting {
		return "loading"
	}
	if w.reason == ReasonRuntimeMissing {
		return "runtime_missing"
	}
	return "fallback"
}

// Reason 回傳最近一次啟動失敗的原因代碼（StartupError.Reason）；沒有失敗或已恢復時為空字串。
func (w *PunctWorker) Reason() string { w.mu.Lock(); defer w.mu.Unlock(); return w.reason }

// waitReady 供測試等待背景啟動完成。
func (w *PunctWorker) waitReady(timeout time.Duration) bool {
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		w.mu.Lock()
		ready := w.proc != nil
		w.mu.Unlock()
		if ready {
			return true
		}
	}
	return false
}

func (w *PunctWorker) Close() {
	w.mu.Lock()
	w.closed = true
	p := w.proc
	w.proc = nil
	w.mu.Unlock()
	if p != nil {
		p.kill()
		awaitExit(p.done)
	}
}
