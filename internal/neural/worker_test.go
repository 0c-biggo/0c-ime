package neural

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
)

func TestContractsAndContextPolicy(t *testing.T) {
	for _, c := range []struct {
		schema, policy string
		ok             bool
	}{
		{"zuin-sequence-runtime-v1", "confirmed_left_64", true},
		{"zuin-encoder-runtime-v1", "empty", false}, // 以前的 encoder worker，原生推論不跑
		{"zuin-sequence-runtime-v1", "empty", false},
		{"other", "empty", false},
	} {
		m := Manifest{Schema: c.schema, ContextPolicy: c.policy}
		if validContract(m) != c.ok || (c.ok && contextRunes(m) != rerank.MaxContextRunes) {
			t.Fatalf("%+v", c)
		}
	}
	r := request()
	r.Context = "今天天氣很好"
	sequence := childWorker(t, "context", testManifest(t, nil))
	opt := sequence.Options()
	if scores, err := sequence.Score(r); err != nil || scores[0] != 6 || opt.ContextRunes != rerank.MaxContextRunes || opt.Weight != 1 || opt.Margin != 2 || opt.HintGap != 1.5 {
		t.Fatalf("sequence context: %v %v %+v", scores, err, opt)
	}
}

// 「游標前一個字是阿拉伯數字」（#337）：序列模型收到的是固定的前文 "1"，沒有 digit_before 欄位；
// 不收前文的套件什麼都收不到，也不宣告 DigitContext。
func TestDigitBeforeBecomesFixedContext(t *testing.T) {
	r := request()
	r.DigitBefore = true
	sequence := childWorker(t, "context", testManifest(t, nil))
	if !sequence.Options().DigitContext {
		t.Fatal("序列模型應宣告 DigitContext")
	}
	if scores, err := sequence.Score(r); err != nil || scores[0] != 1 || scores[1] != 1 {
		t.Fatalf("sequence: %v %v", scores, err)
	}
	r.Context = "有前文"
	if _, err := sequence.Score(r); err == nil {
		t.Fatal("有前文又帶旗標的請求不合契約")
	}
}

// v2 套件（#281）要帶合法的 tone_policy 才載入；v1 不能帶。桌面的請求沒有 tone_known，打了聲調的段落照常評分。
func TestSequenceV2TonePolicy(t *testing.T) {
	zero, one := 0, 1
	mask := func(id *int) *rerank.TonePolicy {
		return &rerank.TonePolicy{Schema: rerank.ToneMaskSchema, UnknownToneID: id}
	}
	for _, c := range []struct {
		name   string
		schema string
		policy *rerank.TonePolicy
		ok     bool
	}{
		{"v1", rerank.SequenceSchemaV1, nil, true},
		{"v1 with policy", rerank.SequenceSchemaV1, mask(&zero), false},
		{"v2", rerank.SequenceSchemaV2, mask(&zero), true},
		{"v2 without policy", rerank.SequenceSchemaV2, nil, false},
		{"v2 policy without id", rerank.SequenceSchemaV2, mask(nil), false},
		{"v2 policy id 1", rerank.SequenceSchemaV2, mask(&one), false},
		{"v2 other policy", rerank.SequenceSchemaV2, &rerank.TonePolicy{Schema: "other", UnknownToneID: &zero}, false},
	} {
		m := Manifest{Schema: c.schema, ContextPolicy: "confirmed_left_64", TonePolicy: c.policy}
		if validContract(m) != c.ok {
			t.Errorf("%s: validContract = %v", c.name, !c.ok)
		}
	}
	var m Manifest
	raw := `{"schema":"zuin-sequence-runtime-v2","context_policy":"confirmed_left_64","tone_policy":{"schema":"zuin-tone-mask-v1","unknown_tone_id":0}}`
	if err := json.Unmarshal([]byte(raw), &m); err != nil || !validContract(m) || contextRunes(m) != rerank.MaxContextRunes {
		t.Fatalf("v2 manifest: %v %+v", err, m)
	}
}

func request() rerank.Request {
	return rerank.Request{Revision: 7, Reading: zhuyin.ParseReading("ㄐㄧㄚˇ ㄧˇ"), Candidates: []decode.Hypothesis{
		{Text: "甲乙", LogScore: -2, Segments: []decode.Seg{{Word: "甲乙", Start: 0, End: 2}}},
		{Text: "甲已", LogScore: -3, Segments: []decode.Seg{{Word: "甲已", Start: 0, End: 2}}},
	}}
}
func TestWorkerDeadlineIdentityAndCrash(t *testing.T) {
	m := testManifest(t, nil)
	for _, mode := range []string{"success", "timeout", "wrong_id", "crash", "oversize", "wrong_count", "nan"} {
		t.Run(mode, func(t *testing.T) {
			w := childWorker(t, mode, m)
			start := time.Now()
			scores, err := w.Score(request())
			if mode == "success" {
				if err != nil || len(scores) != 2 || scores[1] != 20 {
					t.Fatalf("%v %v", scores, err)
				}
				return
			}
			if err == nil {
				t.Fatal("invalid worker accepted")
			}
			if mode == "timeout" && !errors.Is(err, ErrTimeout) {
				t.Fatalf("expected timeout: %v", err)
			}
			if time.Since(start) > 500*time.Millisecond {
				t.Fatal("unbounded worker wait")
			}
			if mode == "timeout" {
				if w.Dead() {
					t.Fatal("a timeout must not kill the worker")
				}
				return // 見 TestLateReplies
			}
			if _, err = w.Score(request()); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("late worker reused: %v", err)
			}
		})
	}
}

// 逾時只放棄那一次：晚到的回覆照序號丟掉，worker 繼續服務；放棄的請求太久沒回才殺掉。
func TestLateReplies(t *testing.T) {
	m := testManifest(t, nil)
	score := func(w *Worker) error {
		scores, err := w.Score(request())
		if err == nil && (len(scores) != 2 || scores[1] != 20) {
			t.Fatalf("scores %v", scores)
		}
		return err
	}

	// 晚到的回覆在下一次呼叫前就到了
	w := childWorker(t, "slow_first", m)
	if err := score(w); !errors.Is(err, ErrTimeout) || w.Dead() {
		t.Fatalf("first: %v dead=%v", err, w.Dead())
	}
	time.Sleep(200 * time.Millisecond)
	if err := score(w); err != nil {
		t.Fatalf("after the late reply: %v", err)
	}
	if s := w.Stats(); s.Timeouts != 1 || s.Scored != 1 || s.Errors != 0 {
		t.Fatalf("stats %+v", s)
	}

	// 下一次呼叫等回覆時，先收到前一個放棄的請求的回覆
	w, err := start(nativeChild("slow_first", m.header, 0), m, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err = score(w); !errors.Is(err, ErrTimeout) {
		t.Fatalf("first: %v", err)
	}
	if err = score(w); err != nil {
		t.Fatalf("queued behind the late request: %v", err)
	}

	// 卡住的 worker：最多兩個放棄的請求，之後不送；超過 hungAfter 殺掉
	defer func(d time.Duration) { hungAfter = d }(hungAfter)
	hungAfter = 300 * time.Millisecond
	w = childWorker(t, "timeout", m)
	for i := range 3 {
		started := time.Now()
		if err := score(w); !errors.Is(err, ErrTimeout) || w.Dead() {
			t.Fatalf("call %d: %v dead=%v", i, err, w.Dead())
		}
		if i == 2 && time.Since(started) > 20*time.Millisecond {
			t.Fatal("a third request was queued behind two abandoned ones")
		}
	}
	time.Sleep(350 * time.Millisecond)
	if err := score(w); !errors.Is(err, ErrTimeout) || !w.Dead() {
		t.Fatalf("hung worker: %v dead=%v", err, w.Dead())
	}
	if err := score(w); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("after kill: %v", err)
	}

	// 只是慢、沒有卡住：第一個放棄的請求回來之後，卡住與否改看第二個放棄的請求送出多久，不沿用第一個的時間。
	// 時間軸（ms）：A 送出 0、逾時 200；B 送出 200、逾時 400；A 算完 500、B 算完 1000。900 時 A 已回、B 才等 700。
	hungAfter = 800 * time.Millisecond
	w, err = start(nativeChild("slow_all", m.header, 0), m, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	t0 := time.Now()
	for i := range 2 {
		if err := score(w); !errors.Is(err, ErrTimeout) || w.Dead() {
			t.Fatalf("slow call %d: %v dead=%v", i, err, w.Dead())
		}
	}
	time.Sleep(900*time.Millisecond - time.Since(t0))
	if err := score(w); !errors.Is(err, ErrTimeout) || w.Dead() {
		t.Fatalf("a slow worker was taken for hung: %v dead=%v", err, w.Dead())
	}

	// 每次都來不及（跑不動的電腦）：連續 slowAfter 次逾時就停掉；中間有一次來得及就重新計算
	hungAfter = time.Hour
	w = childWorker(t, "slow_first", m)
	if err := score(w); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := score(w); err != nil || w.proc.missed != 0 {
		t.Fatalf("a reply in time resets the count: %v missed=%d", err, w.proc.missed)
	}
	w = childWorker(t, "timeout", m)
	for i := range slowAfter {
		if err := score(w); !errors.Is(err, ErrTimeout) || w.Dead() != (i == slowAfter-1) {
			t.Fatalf("call %d: %v dead=%v", i, err, w.Dead())
		}
	}
}

// worker 判定輸入不合法（QSEL_EINPUT）或本機 prepare 不收的請求照統計引擎，worker 照常服務。
func TestUnsupportedInputKeepsWorker(t *testing.T) {
	w := childWorker(t, "einput", testManifest(t, nil))
	if _, err := w.Score(request()); !errors.Is(err, errNativeInput) || w.Dead() {
		t.Fatalf("einput: %v dead=%v", err, w.Dead())
	}
	ok := childWorker(t, "success", testManifest(t, nil))
	r := request()
	r.Candidates[1].Segments[0].Word = "甲甲" // 分段與候選的字對不上：prepare 不收
	if _, err := ok.Score(r); err == nil || ok.Dead() || ok.Stats().Errors != 0 {
		t.Fatalf("misaligned segment: %v dead=%v %+v", err, ok.Dead(), ok.Stats())
	}
	if scores, err := ok.Score(request()); err != nil || len(scores) != 2 {
		t.Fatalf("worker unusable after a rejected request: %v %v", scores, err)
	}
}

// 真的 worker 與模型：ZUIN_TEST_NEURAL_WORKER（建好的 0c-neural）與 ZUIN_TEST_NEURAL_PACKAGE（有 model.qsel 的選字套件）。
func TestNativePackageIntegration(t *testing.T) {
	worker, packagePath := os.Getenv("ZUIN_TEST_NEURAL_WORKER"), os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
	if worker == "" || packagePath == "" {
		t.Skip("requires ZUIN_TEST_NEURAL_WORKER and ZUIN_TEST_NEURAL_PACKAGE")
	}
	b, err := os.ReadFile(packagePath + "/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err = json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Worker: worker, Package: packagePath, DictionarySHA256: m.DictionarySHA256, Threads: 2, Timeout: 100 * time.Millisecond}
	w, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r := request()
	r.AllowPartial = m.AllowPartial
	scores, err := w.Score(r)
	if err != nil || len(scores) != 2 {
		t.Fatalf("native worker: %v %v", scores, err)
	}
	t.Logf("scores %v", scores)
	wrong := cfg
	wrong.DictionarySHA256 = strings.Repeat("0", 64)
	if other, err := Open(wrong); err == nil {
		other.Close()
		t.Fatal("mismatched dictionary accepted")
	}
}

func TestTextModeNeedsDeclaredWeight(t *testing.T) {
	w := childWorker(t, "success", testManifest(t, nil))
	r := rerank.Request{Revision: 1, Mode: rerank.ModeText, Context: "前文", Reading: zhuyin.ParseReading("ㄐㄧㄚˇ"), Candidates: []decode.Hypothesis{
		{Text: "甲", LogScore: -2, Segments: []decode.Seg{{Word: "甲", Start: 0, End: 1}}},
		{Text: "假", LogScore: -3, Segments: []decode.Seg{{Word: "假", Start: 0, End: 1}}},
	}}
	if _, err := w.Score(r); err == nil || w.Dead() {
		t.Fatalf("undeclared text mode must be rejected locally: err=%v dead=%v", err, w.Dead())
	}
	if o := w.Options(); o.TextWeight != 0 {
		t.Fatalf("text weight leaked into options: %+v", o)
	}
	declared := childWorker(t, "success", testManifest(t, map[string]any{"text_weight": 2.0}))
	if scores, err := declared.Score(r); err != nil || len(scores) != 2 {
		t.Fatalf("declared text mode: %v %v", scores, err)
	}
}

// model.qsel 要是從 manifest 記的 model.onnx 轉出、資料段完整、種類相符；否則不啟動 worker。
func TestLoadManifestChecksModel(t *testing.T) {
	cfg := selectConfig(t, nil)
	if _, err := loadManifest(cfg); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.Package, ModelFile)
	good, _ := os.ReadFile(path)
	for name, edit := range map[string]func([]byte) []byte{
		"damaged":   func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		"source":    func(b []byte) []byte { b[80] ^= 1; return b },
		"kind":      func(b []byte) []byte { b[20] = kindPunct; return b },
		"truncated": func(b []byte) []byte { return b[:len(b)-1] },
		"magic":     func(b []byte) []byte { b[0] = 'X'; return b },
	} {
		write(t, path, edit(append([]byte(nil), good...)))
		if _, err := loadManifest(cfg); err == nil {
			t.Errorf("%s model.qsel accepted", name)
		}
	}
	os.Remove(path)
	if _, err := loadManifest(cfg); !errors.Is(err, fs.ErrNotExist) || startupReason(err) != ReasonFailed {
		t.Fatalf("missing model.qsel: %v", err)
	}
	write(t, path, good)
	other := selectConfig(t, nil)
	other.Package = cfg.Package
	other.DictionarySHA256 = strings.Repeat("0", 64)
	if _, err := loadManifest(other); err == nil {
		t.Fatal("mismatched dictionary accepted")
	}
}

func TestStartupFailureReason(t *testing.T) {
	m := testManifest(t, nil)
	for mode, want := range map[string]string{"silent_exit": ReasonFailed, "failed_open": ReasonFailed, "bad_ready": ReasonFailed} {
		_, err := start(nativeChild(mode, m.header, 0), m, 20*time.Millisecond)
		if got := startupReason(err); got != want {
			t.Fatalf("%s: reason %q (%v), want %q", mode, got, err, want)
		}
		if mode == "failed_open" && !strings.Contains(err.Error(), "not a qsel model") {
			t.Fatalf("worker's reason not kept: %v", err)
		}
	}
	if got := startupReason(errors.New("exec: 0c-neural.exe not found")); got != ReasonFailed {
		t.Fatalf("plain error reason %q", got)
	}
	// 找不到 worker 執行檔（安裝不完整）是缺少推論環境。
	_, err := start(exec.Command(filepath.Join(t.TempDir(), bundle.WorkerName())), m, 20*time.Millisecond)
	if got := startupReason(err); got != ReasonRuntimeMissing {
		t.Fatalf("missing worker: reason %q (%v)", got, err)
	}
	// 模型檔（manifest、model.qsel、vocab.json）讀不到也是 fs.ErrNotExist，但那是模型的問題：照舊 failed，
	// 3 秒冷卻重試，不報成缺推論環境（#181）。
	if _, err := Open(Config{Worker: "0c-neural", Package: t.TempDir(), Threads: 1, Timeout: 50 * time.Millisecond}); !errors.Is(err, fs.ErrNotExist) || startupReason(err) != ReasonFailed {
		t.Fatalf("missing manifest: reason %q (%v)", startupReason(err), err)
	}
	if got := startupReason(&fs.PathError{Op: "open", Path: "vocab.json", Err: fs.ErrNotExist}); got != ReasonFailed {
		t.Fatalf("missing vocab.json: reason %q", got)
	}
}

func TestStartupStderrStopsAfterReady(t *testing.T) {
	var s startupStderr
	s.Write([]byte(strings.Repeat("x", 10000)))
	if text := s.finish(); len(text) != 8192 {
		t.Fatalf("startup stderr not capped: %d", len(text))
	}
	// 就緒後的輸出可能含使用者文字，不能留下。
	if n, err := s.Write([]byte("使用者文字")); err != nil || n != len("使用者文字") || len(s.buf) != 0 {
		t.Fatalf("stderr kept after ready: %d %v %q", n, err, s.buf)
	}
}
