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
	"time"

	"github.com/0c-biggo/0c-ime/core/punct"
)

// PunctSchema 是提交時補標點模型套件的契約。
const PunctSchema = "zuin-punct-runtime-v1"

// PunctConfig 設定測試程序和單次提交的時限。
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

// PunctWorker 供自備套件的即時對照使用。啟動和評分同步執行，失敗直接回報測試。
// 背景啟動、健康狀態和重啟策略由 internal/nativecheck 的 TestPortWorker 驗證。
type PunctWorker struct {
	cfg      PunctConfig
	manifest punctManifest
	proc     *nativeProc
	stats    Stats
}

func OpenPunct(c PunctConfig) (*PunctWorker, error) {
	return openPunct(c, func() *exec.Cmd {
		return nativeCommand(c.Worker, filepath.Join(c.Package, ModelFile), c.Threads, 0)
	})
}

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
	proc, err := launchNative(command(), "punct worker", m.header)
	if err != nil {
		return nil, err
	}
	w := &PunctWorker{cfg: c, manifest: m, proc: proc}
	if proc.classes != len(PunctLabels) {
		w.Close()
		return nil, errors.New("punct worker: model classes do not match the labels")
	}
	return w, nil
}

func (w *PunctWorker) Punctuate(raw string) ([]punct.Edit, error) {
	w.stats.Calls++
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
		return nil, err
	}
	w.stats.Scored++
	return punctEdits(text, allowed, probs, w.manifest.Threshold), nil
}

// probabilities 逐窗送給 worker，每個位置取離窗口邊緣最遠那一窗的機率。全部窗口共用時限。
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

func (w *PunctWorker) Close() {
	w.proc.kill()
	awaitExit(w.proc.done)
}
