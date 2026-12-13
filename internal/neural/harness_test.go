package neural

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
)

// 測試用的假 worker：同一個測試執行檔以 ZUIN_TEST_NATIVE_CHILD 啟動，照 worker.c 的二進位協定回覆。

var testVocabDictionary = hexOf("dictionary")

func hexOf(s string) string { d := sha256.Sum256([]byte(s)); return hex.EncodeToString(d[:]) }

var testBases = []string{"ㄐㄧㄚ", "ㄧ", "ㄉㄜ", "ㄇㄚ"}
var testChars = []string{"甲", "乙", "已", "假", "今", "天", "氣", "很", "好", "有", "前", "文", "1", "的", "得", "嗎", "麻"}

// writePackage 寫一個假的模型套件：vocab.json、只有一點資料的 model.qsel（檔頭雜湊正確）、manifest.json。
// manifest 的欄位以 fields 覆蓋。
func writePackage(t *testing.T, kind uint32, fields map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	vocab, _ := json.Marshal(map[string]any{"bases": testBases, "characters": testChars, "dictionary_sha256": testVocabDictionary})
	write(t, filepath.Join(dir, "vocab.json"), vocab)
	src := hexOf("model.onnx " + strconv.Itoa(int(kind)))
	write(t, filepath.Join(dir, ModelFile), qsel.Stub(int(kind), src, []byte("weights of kind "+strconv.Itoa(int(kind)))))
	m := map[string]any{"files": map[string]string{"model.onnx": src, "vocab.json": hexOf(string(vocab))}}
	if kind == kindSelect {
		maps.Copy(m, map[string]any{"schema": "zuin-sequence-runtime-v1", "context_policy": "confirmed_left_64",
			"dictionary_sha256": testVocabDictionary, "weight": 1.0, "margin": 2.0, "hint_gap": 1.5})
	} else {
		maps.Copy(m, map[string]any{"schema": PunctSchema, "labels": PunctLabels, "threshold": 0.63, "window": 128, "stride": 64,
			"input": "bidirectional"})
	}
	maps.Copy(m, fields)
	b, _ := json.Marshal(m)
	write(t, filepath.Join(dir, "manifest.json"), b)
	return dir
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// selectConfig 是假選字套件的設定。
func selectConfig(t *testing.T, fields map[string]any) Config {
	return Config{Worker: "0c-neural", Package: writePackage(t, kindSelect, fields), DictionarySHA256: testVocabDictionary,
		Threads: 1, Timeout: 50 * time.Millisecond}
}

func testManifest(t *testing.T, fields map[string]any) Manifest {
	t.Helper()
	m, err := loadManifest(selectConfig(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// nativeChild 是以 mode 回覆的假 worker；ready 照 h 回報。
func nativeChild(mode string, h qselHeader, classes int) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestNativeProcess$")
	cmd.Env = append(os.Environ(), "ZUIN_TEST_NATIVE_CHILD="+mode, "ZUIN_TEST_NATIVE_KIND="+strconv.Itoa(int(h.kind)),
		"ZUIN_TEST_NATIVE_DATA="+h.dataSHA, "ZUIN_TEST_NATIVE_SRC="+h.srcSHA, "ZUIN_TEST_NATIVE_CLASSES="+strconv.Itoa(classes))
	return cmd
}

func childWorker(t *testing.T, mode string, m Manifest) *Worker {
	t.Helper()
	w, err := start(nativeChild(mode, m.header, 0), m, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}

func TestNativeProcess(t *testing.T) {
	mode := os.Getenv("ZUIN_TEST_NATIVE_CHILD")
	if mode == "" {
		return
	}
	switch mode {
	case "silent_exit":
		os.Exit(1)
	case "failed_open":
		os.Stderr.WriteString("0c-neural: open: not a qsel model this runtime knows\n")
		os.Exit(1)
	case "slow_ready":
		time.Sleep(time.Hour)
	}
	le := binary.LittleEndian
	out := bufio.NewWriter(os.Stdout)
	frame := func(parts ...[]byte) {
		n := 0
		for _, p := range parts {
			n += len(p)
		}
		binary.Write(out, le, uint32(n))
		for _, p := range parts {
			out.Write(p)
		}
		out.Flush()
	}
	ready := make([]byte, 88)
	copy(ready, "0CNEURAL")
	kind, _ := strconv.Atoi(os.Getenv("ZUIN_TEST_NATIVE_KIND"))
	classes, _ := strconv.Atoi(os.Getenv("ZUIN_TEST_NATIVE_CLASSES"))
	le.PutUint32(ready[8:], nativeProtocol)
	le.PutUint32(ready[12:], uint32(kind))
	le.PutUint32(ready[16:], uint32(classes))
	d, _ := hex.DecodeString(os.Getenv("ZUIN_TEST_NATIVE_DATA"))
	s, _ := hex.DecodeString(os.Getenv("ZUIN_TEST_NATIVE_SRC"))
	copy(ready[24:], d)
	copy(ready[56:], s)
	if mode == "bad_ready" {
		ready[60] ^= 1
	}
	frame(ready)
	in := bufio.NewReader(os.Stdin)
	for {
		var n uint32
		if binary.Read(in, le, &n) != nil {
			os.Exit(0)
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(in, b); err != nil {
			os.Exit(0)
		}
		seq, op, body := le.Uint32(b), b[4], b[5:]
		switch mode {
		case "timeout":
			time.Sleep(time.Second)
		case "slow_all": // 每個請求都要 500 ms
			time.Sleep(500 * time.Millisecond)
		case "slow_first": // 只有第一個請求慢（CPU 一時被占滿），之後正常
			if seq == 1 {
				time.Sleep(150 * time.Millisecond)
			}
		case "crash":
			os.Exit(3)
		case "wrong_id":
			seq++
		case "oversize":
			binary.Write(out, le, uint32(replyLimit+1))
			out.Flush()
			continue
		}
		head := make([]byte, 5)
		le.PutUint32(head, seq)
		if mode == "einput" {
			head[4] = statusInput
			frame(head)
			continue
		}
		if op == opPunct {
			L := int(le.Uint32(body))
			res := make([]byte, 8+4*L*classes)
			le.PutUint32(res, uint32(L))
			le.PutUint32(res[4:], uint32(classes))
			for i := range L {
				p := make([]float32, classes)
				p[0] = 1
				if id := int64(le.Uint64(body[4+8*i:])); id >= charOffset && (id-charOffset)%2 == 1 { // 字表裡第奇數個字之後補「，」
					p[0], p[1] = 0.1, 0.9
				}
				for k, v := range p {
					le.PutUint32(res[8+4*(i*classes+k):], math.Float32bits(v))
				}
			}
			frame(head, res)
			continue
		}
		L, R := int(le.Uint64(body)), int(le.Uint64(body[16:]))
		if mode == "wrong_count" {
			R++
		}
		res := make([]byte, 4+4*R)
		le.PutUint32(res, uint32(R))
		for row := range R {
			v := float32(row % 2 * 20) // 第二個候選高分
			if mode == "context" {     // 回報收到的前文字數（[BOS] 與 [SEP] 之間）；第二個候選是前文是否為固定的 "1"
				ids := body[32:]
				ctx := 0
				for i := 1; i < L && le.Uint64(ids[8*i:]) != tokenSEP; i++ {
					ctx++
				}
				v = float32(ctx)
				if row%2 == 1 {
					v = 0
					if ctx == 1 && int64(le.Uint64(ids[8:])) == charOffset+12 { // testChars[12] == "1"
						v = 1
					}
				}
			}
			if mode == "nan" {
				v = float32(math.NaN())
			}
			le.PutUint32(res[4+4*row:], math.Float32bits(v))
		}
		frame(head, res)
	}
}
