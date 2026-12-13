// Package neural 是本機神經推論 worker（原生的 0c-neural，見 native.go）的有界宿主。任何錯誤停用 worker，保留統計引擎。
package neural

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

var ErrUnavailable = errors.New("neural worker unavailable")
var ErrTimeout = errors.New("neural deadline exceeded")

// StartupError 是 worker 沒有回報就緒的原因，給狀態摘要與設定程式顯示（#80）。Reason 是固定代碼，不含輸出內容。
type StartupError struct {
	Reason, what string
	err          error // 啟動行程本身的錯誤（例如 worker 執行檔不存在）；只給紀錄，不含 worker 的輸出
}

func (e *StartupError) Error() string {
	if e.err != nil {
		return e.what + " startup failed: " + e.Reason + ": " + e.err.Error()
	}
	return e.what + " startup failed: " + e.Reason
}

func (e *StartupError) Unwrap() error { return e.err }

const (
	// ReasonMissingRuntime 是以前 Python worker 缺系統 DLL 的代碼；原生 worker 靜態連結執行階段，不再回報，
	// 留著給讀舊狀態的設定程式。
	ReasonMissingRuntime = "missing_runtime"
	ReasonTimeout        = "timeout" // 沒有在時限內回報就緒
	ReasonFailed         = "failed"  // 其他原因：結束、回應不符
	// ReasonRuntimeMissing：找不到 worker 執行檔（安裝不完整）。health 的狀態直接報 runtime_missing，不當成模型故障。
	ReasonRuntimeMissing = "runtime_missing"
)

// startupStderr 只收集 worker 回報就緒前的 stderr：此時還沒送出任何輸入文字，內容只會是載入錯誤；
// 就緒後的輸出一律丟棄。只留前 8 KiB，不寫入紀錄。
type startupStderr struct {
	mu   sync.Mutex
	buf  []byte
	done bool
}

func (s *startupStderr) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done {
		s.buf = append(s.buf, p[:min(len(p), 8192-len(s.buf))]...)
	}
	return len(p), nil
}

// finish 停止收集並回傳已收集的內容。
func (s *startupStderr) finish() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = true
	text := string(s.buf)
	s.buf = nil
	return text
}

// awaitExit 等 worker 結束、stderr 讀完再判斷原因；有子行程握著管線時不無限等待。
func awaitExit(done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// startupError 依 exchange 的錯誤分類。stderr 是 worker 啟動失敗時寫的一行原因（qsel_strerror），只附在錯誤訊息裡。
func startupError(what string, err error, stderr string) *StartupError {
	if errors.Is(err, ErrTimeout) {
		return &StartupError{Reason: ReasonTimeout, what: what}
	}
	e := &StartupError{Reason: ReasonFailed, what: what}
	if stderr != "" {
		e.err = errors.New(firstLine(stderr))
	}
	return e
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' || r == '\r' || i >= 200 {
			return s[:i]
		}
	}
	return s
}

// launchError 分類啟動 worker 行程本身（exec）的錯誤：執行檔不存在是 runtime_missing；其他錯誤照原樣回傳，
// 歸為 failed。只用在 cmd.Start：manifest、model.qsel、vocab.json 讀不到同樣是 fs.ErrNotExist，那是模型檔的問題。
func launchError(what string, err error) error {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return &StartupError{Reason: ReasonRuntimeMissing, what: what, err: err}
	}
	return err
}

// startupReason 回傳 StartupError 的代碼；其他錯誤（含模型檔讀不到）歸為 failed。
func startupReason(err error) string {
	var startup *StartupError
	if errors.As(err, &startup) {
		return startup.Reason
	}
	return ReasonFailed
}

// RuntimeMissingRetry 是找不到 worker 執行檔時重試的間隔：補裝後不必重啟引擎，下一次重試就會載入。
const RuntimeMissingRetry = 10 * time.Minute

// retryCooldown 是啟動失敗後到下一次重試的冷卻。
func retryCooldown(reason string, normal time.Duration) time.Duration {
	if reason == ReasonRuntimeMissing {
		return RuntimeMissingRetry
	}
	return normal
}

// Config：Worker 是 0c-neural 執行檔；Package 是選字模型套件（manifest.json、vocab.json、model.qsel）。
type Config struct {
	Worker, Package, DictionarySHA256 string
	Threads                           int
	Timeout                           time.Duration
}
type Manifest struct {
	AllowPartial     bool              `json:"allow_partial"`
	Schema           string            `json:"schema"`
	ContextPolicy    string            `json:"context_policy"`
	DictionarySHA256 string            `json:"dictionary_sha256"`
	Weight           float64           `json:"weight"`
	Margin           float64           `json:"margin"`
	HintGap          float64           `json:"hint_gap"`
	TextWeight       float64           `json:"text_weight"`
	TextMargin       float64           `json:"text_margin"`
	NeutralExpand    float64           `json:"neutral_expand_penalty"`
	NeutralTolerant  []string          `json:"neutral_tolerant_last"`
	Files            map[string]string `json:"files"`
	// TonePolicy 只在 v2 套件出現（zuin-tone-mask-v1），loadManifest 依 rerank.ValidTonePolicy 核對。
	// 桌面目前不依它開未知聲調，見 desktopUnknownTones。
	TonePolicy *rerank.TonePolicy `json:"tone_policy,omitempty"`

	bases map[zhuyin.Syllable]bool // vocab.json 的音節基底，loadManifest 核對雜湊後讀出
	chars map[rune]bool            // vocab.json 的字表，同上；含表外字的候選在本機拿掉，不讓整批被拒

	vocab  vocab      // prepare 用的 id（vocab.json）
	policy seqPolicy  // prepare 依套件宣告的設定
	header qselHeader // 核對過的 model.qsel 檔頭
}

// desktopUnknownTones：桌面還沒評估過未知聲調，v2 套件照常載入（打了聲調的段落照樣神經選字；tone0-only 與 PF512
// 只差未知聲調那一列，打聲調的分數相同），但不開 rerank.Options.UnknownTones，沒打聲調的段落照統計引擎。
// 手機外殼自己用 rerank.UnknownTonesDeclared 決定。桌面評估過要開時，改成 rerank.UnknownTonesDeclared(m.Schema, m.TonePolicy)。
func (m Manifest) desktopUnknownTones() bool { return false }

// options 是套件宣告的融合設定；Worker 與 Supervisor 共用。有前文的權重照 manifest（出貨套件為 2.0）；沒前文用桌面的
// rerank.DesktopContextlessWeight（#337），截到 manifest 的 weight；Bases 讓字表外的讀音在本機就照統計引擎；Chars 讓含字表外字元的候選在本機拿掉。
func (m Manifest) options(scorer rerank.Scorer) rerank.Options {
	return rerank.Options{Scorer: scorer, Weight: m.Weight, Margin: m.Margin, AllowPartial: m.AllowPartial,
		ContextRunes: contextRunes(m), HintGap: m.HintGap, TextWeight: m.TextWeight, TextMargin: m.TextMargin,
		NeutralExpand: m.NeutralExpand, NeutralBases: neutralBases(m),
		UnknownTones: m.desktopUnknownTones(), Bases: m.bases, Chars: m.chars,
		ContextlessWeight: min(m.Weight, rerank.DesktopContextlessWeight), ShortContextlessWeight: min(m.Weight, rerank.DesktopShortContextlessWeight),
		ShortContextlessSyllables: rerank.DesktopShortContextlessSyllables, DigitContext: contextRunes(m) > 0}
}

// DigitContext 是 rerank.Request.DigitBefore 送給序列模型時的前文（#337）：固定的 "1"，不是使用者打的數字。
// 選字模型只認得文字前文。阿拉伯數字之後的量詞片段（模型 4a80caf1）：試算時送真正的數字 26.9% → 12.8%、
// 固定的 "1" 13.4%；照外殼順序經 0c-server 重播，量詞字錯誤率 24.9% → 13.3%。
const DigitContext = "1"

// supports 是送出前的檢查（rerank.Options.Supports）：桌面不送 tone_known，字表外的基底與字不送。不建 NeutralBases，每次請求都走。
func (m Manifest) supports(r rerank.Request) bool {
	return rerank.Options{UnknownTones: m.desktopUnknownTones(), Bases: m.bases, Chars: m.chars}.Supports(r)
}

// neutralBases 只在套件宣告 neutral_expand_penalty 時啟用候選擴充；清單為一聲（無聲調符號）的基底。
func neutralBases(m Manifest) map[zhuyin.Syllable]bool {
	if m.NeutralExpand <= 0 {
		return nil
	}
	out := map[zhuyin.Syllable]bool{}
	for _, y := range m.NeutralTolerant {
		out[zhuyin.Syllable(y).Base()] = true
	}
	return out
}

type Stats struct {
	Calls       int   `json:"calls"`
	Scored      int   `json:"scored"`
	Timeouts    int   `json:"timeouts"`
	Errors      int   `json:"errors"`
	Unavailable int   `json:"unavailable"`
	TotalUS     int64 `json:"total_us"`
}
type Worker struct {
	mu       sync.Mutex
	proc     *nativeProc
	done     chan struct{}
	manifest Manifest
	timeout  time.Duration
	stats    Stats
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// 套件契約：序列模型只收外殼確認過的自身提交文字（最多 64 字）。
// v2 是同一個序列模型協定再加逐音節未知聲調（tone_policy），同時收 v1 與 v2。
var contracts = map[string]string{
	rerank.SequenceSchemaV1: "confirmed_left_64",
	rerank.SequenceSchemaV2: "confirmed_left_64",
}

func validContract(m Manifest) bool {
	return m.Schema != "" && contracts[m.Schema] == m.ContextPolicy && rerank.ValidTonePolicy(m.Schema, m.TonePolicy)
}

func contextRunes(m Manifest) int {
	if m.ContextPolicy == "confirmed_left_64" {
		return rerank.MaxContextRunes
	}
	return 0
}

func Open(c Config) (*Worker, error) {
	m, err := loadManifest(c)
	if err != nil {
		return nil, err
	}
	return start(nativeCommand(c.Worker, filepath.Join(c.Package, ModelFile), c.Threads, selectPrefixRows), m, c.Timeout)
}

// loadManifest 核對設定、套件契約、字典配對、字表與模型（model.qsel）；不啟動 worker。
func loadManifest(c Config) (Manifest, error) {
	var m Manifest
	if c.Timeout <= 0 || c.Timeout > 100*time.Millisecond {
		return m, errors.New("neural timeout must be in (0,100ms]")
	}
	if c.Threads < 1 || c.Threads > MaxThreads {
		return m, errors.New("invalid neural threads")
	}
	b, err := os.ReadFile(filepath.Join(c.Package, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if !validContract(m) || len(m.DictionarySHA256) != 64 || m.DictionarySHA256 != c.DictionarySHA256 || !(m.Weight > 0) || math.IsInf(m.Weight, 0) || !(m.Margin >= 0) || math.IsInf(m.Margin, 0) || !(m.HintGap >= 0) || math.IsInf(m.HintGap, 0) ||
		!(m.TextWeight >= 0) || math.IsInf(m.TextWeight, 0) || !(m.TextMargin >= 0) || math.IsInf(m.TextMargin, 0) ||
		!(m.NeutralExpand >= 0) || math.IsInf(m.NeutralExpand, 0) || m.NeutralExpand > 0 && len(m.NeutralTolerant) == 0 {
		return m, errors.New("neural manifest contract mismatch")
	}
	vocab, err := os.ReadFile(filepath.Join(c.Package, "vocab.json"))
	if err != nil {
		return m, err
	}
	if sum := sha256.Sum256(vocab); hex.EncodeToString(sum[:]) != m.Files["vocab.json"] || len(m.Files["model.onnx"]) != 64 {
		return m, errors.New("neural package hash mismatch")
	}
	var v struct {
		Dictionary string `json:"dictionary_sha256"`
	}
	if err = json.Unmarshal(vocab, &v); err != nil || v.Dictionary != c.DictionarySHA256 {
		return m, errors.New("neural vocabulary dictionary mismatch")
	}
	if m.vocab, err = parseVocab(vocab); err != nil {
		return m, err
	}
	if m.bases, err = rerank.ParseBases(vocab); err != nil {
		return m, err
	}
	if m.chars, err = rerank.ParseChars(vocab); err != nil {
		return m, err
	}
	m.policy = newSeqPolicy(m)
	if m.header, err = checkQsel(filepath.Join(c.Package, ModelFile), kindSelect, m.Files["model.onnx"]); err != nil {
		return m, err
	}
	return m, nil
}

func start(cmd *exec.Cmd, m Manifest, timeout time.Duration) (*Worker, error) {
	p, err := launchNative(cmd, "neural worker", m.header)
	if err != nil {
		return nil, err
	}
	return &Worker{proc: p, done: p.done, manifest: m, timeout: timeout}, nil
}

func (w *Worker) stop()  { w.proc.kill() }
func (w *Worker) Close() { w.mu.Lock(); w.stop(); w.mu.Unlock(); <-w.done }

func (w *Worker) Options() rerank.Options { return w.manifest.options(w) }

func (w *Worker) Stats() Stats { w.mu.Lock(); defer w.mu.Unlock(); return w.stats }
func (w *Worker) Dead() bool   { w.mu.Lock(); defer w.mu.Unlock(); return w.proc.dead }
func (w *Worker) Score(r rerank.Request) ([]float64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stats.Calls++
	if w.proc.dead {
		w.stats.Unavailable++
		return nil, ErrUnavailable
	}
	if !w.manifest.supports(r) || r.AllowPartial != w.manifest.AllowPartial || (r.Mode == rerank.ModeText && (w.manifest.TextWeight <= 0 || contextRunes(w.manifest) == 0)) {
		return nil, errors.New("unsupported neural request")
	}
	if contextRunes(w.manifest) == 0 {
		r.Context, r.DigitBefore = "", false // 未宣告前文的套件永遠收不到文件文字
	}
	if r.DigitBefore {
		r.Context, r.DigitBefore = DigitContext, false // 模型的協定沒有旗標，換成固定的前文
	}
	started := time.Now()
	defer func() { w.stats.TotalUS += time.Since(started).Microseconds() }()
	in, err := prepareSeq(w.manifest.vocab, w.manifest.policy, r)
	if err != nil {
		return nil, errNativeInput // 模型不收的請求照統計引擎，worker 照常服務
	}
	b, err := w.proc.call(opScore, in.pack(), w.timeout)
	if errors.Is(err, errNativeInput) {
		return nil, err
	}
	if err != nil {
		if errors.Is(err, ErrTimeout) {
			w.stats.Timeouts++
		} else {
			w.stats.Errors++
		}
		return nil, err
	}
	if len(b) < 4 || int(binary.LittleEndian.Uint32(b)) != in.R || len(b) != 4+4*in.R {
		w.stats.Errors++
		w.stop()
		return nil, errors.New("neural score count mismatch")
	}
	raw := make([]float32, in.R)
	for i := range raw {
		raw[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4+4*i:]))
	}
	scores, err := in.fold(raw)
	if err != nil {
		w.stats.Errors++
		w.stop()
		return nil, errors.New("invalid neural score")
	}
	w.stats.Scored++
	return scores, nil
}
