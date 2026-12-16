//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

// 每次呼叫都驗證 C 寫給 worker 的完整張量與回傳給引擎的結果。
// 模型回覆取自已核對過的 Go 對照，含 NaN 和長度錯誤的二進位測資。
type neuralTrace struct {
	Name                 string
	Args                 []string
	Vocab, Replies, Want []byte
}

func neuralCases(t *testing.T, file string, count int) []neuralTrace {
	t.Helper()
	var tests map[string][]neuralTrace
	if err := loadRecorded(file, &tests); err != nil {
		t.Fatal(err)
	}
	cases := tests[t.Name()]
	if len(cases) != count {
		t.Fatalf("讀到 %d 組推論測資，預期 %d 組", len(cases), count)
	}
	return cases
}

func checkNeuralCases(t *testing.T, count int) {
	t.Helper()
	for _, c := range neuralCases(t, "neural", count) {
		t.Run(c.Name, func(t *testing.T) {
			neuraltest.Check(t, c.Vocab, c.Replies, c.Want, c.Args...)
		})
	}
}

func TestPortSequence(t *testing.T) { checkNeuralCases(t, 17) }

func TestPortPunctuation(t *testing.T) {
	checkNeuralCases(t, 19)
	raw := []byte(`{"characters":["天","好","今天","我","天","𠀀"]}`)
	for _, arg := range [][]string{{"7", "1", ".5"}, {"129", "1", ".5"}, {"8", "9", ".5"}, {"8", "0", ".5"}, {"8", "5", "nan"}} {
		neuraltest.Check(t, raw, nil, []byte("今天"), "punct", arg[0], arg[1], arg[2], "今天")
	}
	for _, bad := range []string{`{}`, `{"characters":[]}`, `{"characters":[true]}`, `{"characters":["好"],"bases":1}`, `{`} {
		neuraltest.Check(t, []byte(bad), nil, []byte("今天"), "punct", "8", "4", ".5", "今天")
	}
	// Windows 的 UTF-16 命令列無法傳遞無效的 UTF-8。直接從 stdin 送原始位元組。
	badUTF8 := []byte("你我\xff")
	neuraltest.Check(t, raw, badUTF8, badUTF8, "punct-bytes", "8", "4", ".5", fmt.Sprint(len(badUTF8)))
	// 固定案例，保留模型輸入與提交文字，不經 Go 的補標點規則。
	var scores, want bytes.Buffer
	scores.WriteByte(1)
	binary.Write(&want, binary.LittleEndian, uint32(4))
	binary.Write(&want, binary.LittleEndian, []int64{1, 7, 8, 9})
	rows := make([]float32, 28)
	rows[15], rows[22] = .9, .9
	binary.Write(&scores, binary.LittleEndian, rows)
	want.WriteString("天，好")
	neuraltest.Check(t, raw, scores.Bytes(), want.Bytes(), "punct", "8", "4", ".5", "天好")
}

// 文字模式只有一個投影位置，兩個候選共用同一個 OUT。此例不依賴 prepareSeq。
func TestPortSequenceGolden(t *testing.T) {
	vocab := []byte(`{"characters":["他","嗎","媽"]}`)
	policy := `{"text_weight":2}`
	req := `{"mode":"text","context":"他","reading":["ㄇㄚ"],"candidates":[
        {"text":"嗎","log_score":-1,"segments":[{"Start":0,"End":1,"Word":"嗎"}]},
        {"text":"媽","log_score":-2,"segments":[{"Start":0,"End":1,"Word":"媽"}]}]}`
	var input, want bytes.Buffer
	binary.Write(&input, binary.LittleEndian, []float32{-4, -2})
	binary.Write(&want, binary.LittleEndian, []int64{
		4, 1, 2, 1,
		1, 8, 2, 3,
		0, 0, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
		0, 1, 2, 3,
		3, 0, 0, 3, 4,
	})
	want.Write([]byte{1, 0, 0, 0, 1, 1, 0, 0, 1, 1, 1, 0, 1, 1, 1, 1})
	binary.Write(&want, binary.LittleEndian, []float64{-4, -2})
	want.WriteByte(1)
	neuraltest.Check(t, vocab, input.Bytes(), want.Bytes(), "seq", policy, req)
}

// 真實模型的浮點運算隨平台而異，採用 qsel_parity.py 的誤差範圍。
// 仍逐一核對分數順序與最終首選。固定回覆的 seq 另做逐位元組比對。
func checkWorkerScores(t *testing.T, got, want []byte) {
	t.Helper()
	n := len(want) - 1
	if n < 8 || n%8 != 0 || len(got) != len(want) {
		t.Fatalf("worker reply length %d, want %d", len(got), len(want))
	}
	if got[n] != want[n] {
		t.Fatalf("winner %d, want %d", got[n], want[n])
	}
	score := func(b []byte, i int) float64 {
		return math.Float64frombits(binary.LittleEndian.Uint64(b[i*8:]))
	}
	for i := range n / 8 {
		x, y := score(got, i), score(want, i)
		if !(math.Abs(x-y) <= max(1e-4, 1e-6*math.Abs(y))) {
			t.Fatalf("score[%d] %g, want %g", i, x, y)
		}
		for j := range i {
			if cmp.Compare(x, score(got, j)) != cmp.Compare(y, score(want, j)) {
				t.Fatalf("scores[%d,%d] changed order", j, i)
			}
		}
	}
}

// 以同一份字表重播固定張量，再讓 C 宿主實際啟動指定的 worker。
// 用套件清單選擇測資，模型資料段和來源雜湊由 worker 握手再核對。
func checkNeuralPackage(t *testing.T, dir, digest string, count int) {
	t.Helper()
	worker := os.Getenv("ZUIN_TEST_NEURAL_WORKER")
	if worker == "" || dir == "" {
		t.Skip("未指定推論程序與套件")
	}
	if manifestDigest(t, dir) != digest {
		t.Skip("模型非 0.2.19 套件，其他版本可用 make test-native 對照")
	}
	vocab := dataRead(t, dir, "vocab.json")
	t.Setenv("ZC_TEST_THREADS", fmt.Sprint(min(8, runtime.NumCPU())))
	for i, c := range neuralCases(t, "neural_0219", count) {
		for j, arg := range c.Args {
			switch arg {
			case "$WORKER":
				c.Args[j] = worker
			case "$PUNCT":
				c.Args[j] = dir
			case "$PUNCT/model.qsel", "$SELECT/model.qsel":
				c.Args[j] = filepath.Join(dir, bundle.ModelFile)
			}
		}
		t.Run(fmt.Sprintf("%d-%s", i, c.Args[0]), func(t *testing.T) {
			if c.Args[0] == "worker" && c.Args[3] == "seq" {
				checkWorkerScores(t, neuraltest.Run(t, vocab, c.Replies, c.Args...), c.Want)
				return
			}
			raw := vocab
			if c.Args[0] == "package-punct" {
				raw = nil
			}
			neuraltest.Check(t, raw, c.Replies, c.Want, c.Args...)
		})
	}
}

func TestPortSequencePackage(t *testing.T) {
	checkNeuralPackage(t, os.Getenv("ZUIN_TEST_NEURAL_PACKAGE"), readPackage0219(t).Selection, 6)
}

func TestPortPunctuationPackage(t *testing.T) {
	checkNeuralPackage(t, os.Getenv("ZUIN_TEST_PUNCT_PACKAGE"), readPackage0219(t).Punctuation, 9)
}
